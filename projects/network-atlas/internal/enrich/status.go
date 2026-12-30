package enrich

import (
	"context"
	"slices"
	"time"

	"udit.ca/network-atlas/internal/model"
)

// Status implements model.EnrichQueue. The preview is what the next request
// would hold, also while enrichment is off, so that it can be read before
// turning it on. It is nil when no device is waiting.
func (q *Queue) Status(ctx context.Context) (model.AIStatus, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.status(ctx)
}

// status needs q.mu.
func (q *Queue) status(ctx context.Context) (model.AIStatus, error) {
	settings, err := q.settings.Settings(ctx)
	if err != nil {
		return model.AIStatus{}, err
	}
	devices, known, err := q.load(ctx)
	if err != nil {
		return model.AIStatus{}, err
	}
	runs, err := q.store.AIRuns(ctx, time.Time{})
	if err != nil {
		return model.AIStatus{}, err
	}
	result := model.AIStatus{
		Enabled:    settings.AI.Enabled,
		CallsToday: callsSince(runs, startOfDay(time.Now())),
		DailyLimit: settings.AI.DailyLimit,
	}
	if q.batch != nil {
		result.Analysing = &model.AIBatch{SentAt: q.batch.run.SentAt, DeviceIDs: slices.Clone(q.batch.run.DeviceIDs)}
	}
	countDevices(&result, devices)
	describeLastRun(&result, runs)
	if next := nextDevices(devices, known, q.analysing()); len(next) > 0 {
		preview := buildRequest(next, devices, settings.AI.Send, q.redact)
		result.Preview = &preview
	}
	return result, nil
}

func countDevices(status *model.AIStatus, devices []model.Device) {
	for _, device := range devices {
		status.SuggestionsWaiting += countSuggestions(device)
		switch device.Enrichment {
		case model.EnrichmentQueued:
			status.Waiting++
		case model.EnrichmentSuggested, model.EnrichmentDone:
			status.Enriched++
		case model.EnrichmentAnalysing, model.EnrichmentFailed:
		}
	}
}

// describeLastRun reads the newest finished run. The runs are newest first.
func describeLastRun(status *model.AIStatus, runs []model.AIRun) {
	for _, run := range runs {
		if !run.FinishedAt.IsZero() {
			status.LastRunAt = run.SentAt
			status.LastRunDevices = len(run.DeviceIDs)
			status.LastError = run.Error
			return
		}
	}
}

func callsSince(runs []model.AIRun, since time.Time) int {
	calls := 0
	for _, run := range runs {
		if !run.SentAt.Before(since) {
			calls += run.Calls
		}
	}
	return calls
}

func startOfDay(now time.Time) time.Time {
	year, month, day := now.Date()
	return time.Date(year, month, day, 0, 0, 0, 0, now.Location())
}
