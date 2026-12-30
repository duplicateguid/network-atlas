package enrich

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"time"

	"udit.ca/network-atlas/internal/model"
)

const (
	maxErrorRunes = 300

	interruptedText = "interrupted before it finished"
	noAnswerText    = "the model gave no valid answer"
)

// batch is one request on its way.
type batch struct {
	run     model.AIRun
	request model.EnrichRequest
	// devices are as they were when the request was built, in its order.
	devices []model.Device
	known   states
	// again means that the user asked again about the one device.
	again bool
}

// reply is the entry about one device in the answer to a request.
type reply struct {
	answer model.EnrichAnswer
	given  bool
	again  bool
	run    model.AIRun
	// hash is the evidence hash that the device had when it was sent.
	hash string
	own  spellings
}

// analysing lists the devices of the request that is out. It needs q.mu.
func (q *Queue) analysing() []string {
	if q.batch == nil {
		return nil
	}
	return q.batch.run.DeviceIDs
}

// load reads the devices and their enrichment states.
func (q *Queue) load(ctx context.Context) ([]model.Device, states, error) {
	devices, err := q.store.Devices(ctx)
	if err != nil {
		return nil, nil, err
	}
	stored, err := q.store.Enrichments(ctx)
	if err != nil {
		return nil, nil, err
	}
	known := make(states, len(stored))
	for _, state := range stored {
		known[state.DeviceID] = state
	}
	return devices, known, nil
}

// sync brings the stored statuses in line with the devices and returns both. It
// also releases devices that an ended process left marked as being analysed. It
// needs q.mu.
func (q *Queue) sync(ctx context.Context, enabled bool) ([]model.Device, states, error) {
	if err := q.recover(ctx); err != nil {
		return nil, nil, err
	}
	devices, known, err := q.load(ctx)
	if err != nil {
		return nil, nil, err
	}
	out := make(map[string]bool)
	for _, id := range q.analysing() {
		out[id] = true
	}
	for _, device := range devices {
		state := known[device.ID]
		status := statusBetweenRuns(device, state, enabled)
		if out[device.ID] || status == state.Status {
			continue
		}
		state.DeviceID, state.Status, state.UpdatedAt, state.Error = device.ID, status, time.Now(), ""
		known[device.ID] = state
		if err := q.saveState(ctx, state); err != nil {
			return nil, nil, err
		}
	}
	return devices, known, nil
}

// recover closes, once, the runs that an ended process left open. It needs q.mu
// and comes before the first request.
func (q *Queue) recover(ctx context.Context) error {
	if q.recovered {
		return nil
	}
	runs, err := q.store.AIRuns(ctx, time.Time{})
	if err != nil {
		return err
	}
	for _, run := range runs {
		if !run.FinishedAt.IsZero() {
			continue
		}
		run.FinishedAt, run.Error = time.Now(), interruptedText
		if err := q.store.SaveAIRun(ctx, run); err != nil {
			return err
		}
	}
	q.recovered = true
	return nil
}

// chooseDevices returns the devices of a request: those waiting, or the one with
// the ID if that is not empty.
func chooseDevices(devices []model.Device, known states, only string) ([]model.Device, error) {
	if only == "" {
		return nextDevices(devices, known, nil), nil
	}
	for _, device := range devices {
		if device.ID == only {
			return []model.Device{device}, nil
		}
	}
	return nil, model.ErrNotFound
}

// start sends a request with the waiting devices, if there are any, or with the
// one device named by only. It returns without waiting for the answer.
func (q *Queue) start(only string) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.stopped {
		return errStopped
	}
	settings, err := q.settings.Settings(q.life)
	if err != nil {
		return err
	}
	if !settings.AI.Enabled {
		return model.ErrDisabled
	}
	if q.batch != nil {
		return model.ErrBusy
	}
	devices, known, err := q.sync(q.life, true)
	if err != nil {
		return err
	}
	now := time.Now()
	today, err := q.store.AIRuns(q.life, startOfDay(now))
	if err != nil {
		return err
	}
	if callsSince(today, startOfDay(now)) >= settings.AI.DailyLimit {
		return model.ErrDailyLimit
	}
	next, err := chooseDevices(devices, known, only)
	if err != nil || len(next) == 0 {
		return err
	}
	next, request, err := fitRequest(next, devices, settings.AI.Send, q.redact)
	if err != nil {
		return err
	}
	out := &batch{
		run:     newRun(next, settings.AI, now),
		request: request,
		devices: next,
		known:   known,
	}
	if only != "" {
		out.askAgain(devices, settings.AI.Send, q.redact)
	}
	return q.send(out)
}

func newRun(devices []model.Device, settings model.AISettings, at time.Time) model.AIRun {
	run := model.AIRun{ID: rand.Text(), SentAt: at, CLI: settings.CLI, Model: settings.Model, Calls: 1}
	for _, device := range devices {
		run.DeviceIDs = append(run.DeviceIDs, device.ID)
	}
	return run
}

// send stores the run, so that it counts towards the daily limit whatever
// happens next, and hands the request to the Enricher. It needs q.mu.
func (q *Queue) send(out *batch) error {
	if err := q.store.SaveAIRun(q.life, out.run); err != nil {
		return err
	}
	q.batch = out
	for _, device := range out.devices {
		state := out.known[device.ID]
		state.Status, state.UpdatedAt, state.Error = model.EnrichmentAnalysing, out.run.SentAt, ""
		q.keepState(q.life, state)
	}
	q.publishStatus(q.life)
	q.sent.Go(func() {
		result, err := q.enricher.Enrich(q.life, out.request)
		q.finish(out, result, err)
	})
	return nil
}

// finish stores the outcome of a request, also while the queue is stopping.
func (q *Queue) finish(out *batch, result model.EnrichResult, failure error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	ctx := context.WithoutCancel(q.life)
	run := closeRun(out.run, result, failure)
	var own spellings
	if failure == nil {
		own = q.readSpellings(ctx)
	}
	answered := 0
	for index, device := range out.devices {
		state := out.known[device.ID]
		state.UpdatedAt = run.FinishedAt
		if failure != nil {
			state.Status, state.Error = model.EnrichmentFailed, run.Error
			q.keepState(ctx, state)
			continue
		}
		answer, given := result.Answers[out.request.Devices[index].Key]
		if out.isRejected(index, strings.TrimSpace(answer.Name)) {
			answer.Name = ""
		}
		got := reply{answer: answer, given: given, again: out.again, run: run, hash: device.EvidenceHash, own: own}
		if err := q.settleDevice(ctx, &state, got); err != nil {
			q.logf("storing the answer about device %s: %v", device.ID, err)
		}
		if state.Status != model.EnrichmentQueued {
			answered++
		}
		q.keepState(ctx, state)
	}
	if failure == nil && answered == 0 {
		run.Error = noAnswerText
	}
	if err := q.store.SaveAIRun(ctx, run); err != nil {
		q.logf("storing the run: %v", err)
	}
	q.batch = nil
	q.markWaiting(ctx)
}

// markWaiting updates the statuses and publishes the standing. It needs q.mu.
func (q *Queue) markWaiting(ctx context.Context) {
	settings, err := q.settings.Settings(ctx)
	if err == nil {
		_, _, err = q.sync(ctx, settings.AI.Enabled)
	}
	if err != nil {
		q.logf("marking waiting devices: %v", err)
	}
	q.publishStatus(ctx)
}

// closeRun completes a run with what the Enricher reported.
func closeRun(run model.AIRun, result model.EnrichResult, failure error) model.AIRun {
	run.FinishedAt = time.Now()
	run.Calls = max(result.Calls, 0)
	if result.CLI != "" {
		run.CLI = truncate(printable(result.CLI), maxNameRunes)
	}
	if result.Model != "" {
		run.Model = truncate(printable(result.Model), maxNameRunes)
	}
	if failure != nil {
		run.Error = truncate(printable(failure.Error()), maxErrorRunes)
		return run
	}
	// An answer took at least one call, whatever the Enricher says.
	run.Calls = max(run.Calls, 1)
	return run
}

// settleDevice stores the answer about one device and sets its state: answered
// under the hash that was sent, or queued when there is no valid answer or it
// could not be stored.
func (q *Queue) settleDevice(ctx context.Context, state *model.Enrichment, got reply) error {
	state.Status, state.Error = model.EnrichmentQueued, noAnswerText
	if !got.given {
		return nil
	}
	answer, err := checkAnswer(got.answer)
	if err != nil {
		state.Error = err.Error()
		return nil
	}
	// The device may have been edited or removed while the request was out.
	device, err := q.store.Device(ctx, state.DeviceID)
	if err != nil {
		return storeError(state, err)
	}
	details := model.Suggestion{CLI: got.run.CLI, Model: got.run.Model, EvidenceHash: got.hash}
	facts := suggestedFacts(device, answer, got.own, got.again, details, got.run.FinishedAt)
	if len(facts) > 0 {
		if err := q.store.AddSuggestions(ctx, device.ID, facts); err != nil {
			return storeError(state, err)
		}
	}
	if wasShown(device, facts, answer.Name) {
		state.ProposedNames = rememberName(state.ProposedNames, answer.Name)
	}
	state.EvidenceHash, state.Error = got.hash, ""
	state.Status = restingStatus(device, *state)
	if len(facts) > 0 {
		state.Status = model.EnrichmentSuggested
	}
	return nil
}

// storeError keeps a device queued whose answer could not be stored. That a
// device is gone is no error.
func storeError(state *model.Enrichment, err error) error {
	state.Error = "the answer could not be stored"
	if errors.Is(err, model.ErrNotFound) {
		return nil
	}
	return err
}

// keepState saves a state and only logs a failure, which sync puts right after
// the next scan.
func (q *Queue) keepState(ctx context.Context, state model.Enrichment) {
	if err := q.saveState(ctx, state); err != nil {
		q.logf("%v", err)
	}
}

// saveState saves the state of one device and publishes the device. States are
// saved one by one, because a device that was removed in the meantime would
// make the Store refuse all of them.
func (q *Queue) saveState(ctx context.Context, state model.Enrichment) error {
	err := q.store.SaveEnrichments(ctx, []model.Enrichment{state})
	if errors.Is(err, model.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("storing the state of device %s: %w", state.DeviceID, err)
	}
	device, err := q.store.Device(ctx, state.DeviceID)
	if err != nil {
		return nil // removed since, or not readable now: there is nothing to publish
	}
	q.events.Publish(model.Event{
		Type: model.EventDeviceChanged, At: time.Now(), DeviceID: device.ID, Device: &device,
	})
	return nil
}

// publishStatus publishes the status without the preview, which only the scans
// view shows. It needs q.mu.
func (q *Queue) publishStatus(ctx context.Context) {
	status, err := q.status(ctx, false)
	if err != nil {
		q.logf("reading the status: %v", err)
		return
	}
	q.events.Publish(model.Event{Type: model.EventAIStatus, At: time.Now(), AI: &status})
}
