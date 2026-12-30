package enrich

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"udit.ca/network-atlas/internal/enrich/enrichtest"
	"udit.ca/network-atlas/internal/model"
)

// These tests run in a synctest bubble: its clock is fake, and time.Sleep moves
// it on without waiting.

var errTest = errors.New("test failure")

// runNow starts a request and waits for its outcome.
func (h *harness) runNow(t *testing.T) {
	t.Helper()
	if err := h.RunNow(t.Context()); err != nil {
		t.Fatal(err)
	}
	synctest.Wait()
}

// follow runs the queue in the background and returns how to stop it.
func (h *harness) follow(t *testing.T) func() {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- h.Run(ctx) }()
	synctest.Wait()
	return func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("Run = %v", err)
		}
	}
}

// holdAnswers makes the Enricher wait until the returned function is called.
func (h *harness) holdAnswers() func() {
	release := make(chan struct{})
	h.enricher.Reply = func(ctx context.Context, request model.EnrichRequest) (model.EnrichResult, error) {
		select {
		case <-release:
			return enrichtest.Answer(request), nil
		case <-ctx.Done():
			return model.EnrichResult{Calls: 1}, ctx.Err()
		}
	}
	return func() { close(release) }
}

func (h *harness) expectRequests(t *testing.T, want int) {
	t.Helper()
	if got := len(h.enricher.Requests()); got != want {
		t.Fatalf("%d requests, want %d", got, want)
	}
}

func (h *harness) expectStatus(t *testing.T, id string, want model.EnrichmentStatus) {
	t.Helper()
	if got := h.store.state(id); got.Status != want {
		t.Errorf("%s = %+v, want %q", id, got, want)
	}
}

func TestNewNeedsItsParts(t *testing.T) {
	h := newHarness(t)
	full := Options{Store: h.store, Settings: h.settings, Enricher: h.enricher, Events: h.bus, Username: testUser}
	for name, edit := range map[string]func(*Options){
		"store":    func(o *Options) { o.Store = nil },
		"settings": func(o *Options) { o.Settings = nil },
		"enricher": func(o *Options) { o.Enricher = nil },
		"events":   func(o *Options) { o.Events = nil },
		"username": func(o *Options) { o.Username = "" },
	} {
		options := full
		edit(&options)
		if _, err := New(options); err == nil {
			t.Errorf("New accepted options without %s", name)
		}
	}
	queue, err := New(full)
	if err != nil || queue.settle != DefaultSettle {
		t.Errorf("New = %+v, %v", queue, err)
	}
	queue.logf("goes nowhere")
}

func TestRequestFollowsAScanAfterSettling(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, newDevice("d1"), newDevice("d2"))
		defer h.follow(t)()
		h.expectStatus(t, "d1", model.EnrichmentQueued)

		h.scanEnds()
		time.Sleep(DefaultSettle - time.Second)
		h.scanEnds() // an inventory that ends shortly after shares the request
		time.Sleep(DefaultSettle - time.Second)
		synctest.Wait()
		h.expectRequests(t, 0)

		time.Sleep(time.Second)
		synctest.Wait()
		h.expectRequests(t, 1)
		if got := h.enricher.Requests()[0].Devices; len(got) != 2 {
			t.Errorf("devices = %+v", got)
		}
		h.expectStatus(t, "d2", model.EnrichmentSuggested)

		// Answered devices are not sent again until their evidence changes.
		h.scanEnds()
		time.Sleep(DefaultSettle)
		synctest.Wait()
		h.expectRequests(t, 1)
		h.store.change("d2", func(device *model.Device) { device.EvidenceHash = "other" })
		h.scanEnds()
		time.Sleep(DefaultSettle)
		synctest.Wait()
		h.expectRequests(t, 2)
		if got := h.enricher.Requests()[1].Devices; len(got) != 1 || got[0].Vendor != "Vendor d2" {
			t.Errorf("devices = %+v", got)
		}
	})
}

func TestOnlyTheEndOfAScanCounts(t *testing.T) {
	scan := func(tier model.Tier, status model.ScanStatus) model.Event {
		return model.Event{Type: model.EventScanProgress, Scan: &model.ScanRun{Tier: tier, Status: status}}
	}
	for _, testCase := range []struct {
		name  string
		event model.Event
		want  bool
	}{
		{"sweep", scan(model.TierSweep, model.ScanOK), true},
		{"inventory", scan(model.TierInventory, model.ScanOK), true},
		{"failed", scan(model.TierSweep, model.ScanFailed), true},
		{"running", scan(model.TierSweep, model.ScanRunning), false},
		{"listen", scan(model.TierListen, model.ScanOK), false},
		{"no scan", model.Event{Type: model.EventScanProgress}, false},
		{"other event", model.Event{Type: model.EventDeviceChanged}, false},
	} {
		if got := endsScan(testCase.event); got != testCase.want {
			t.Errorf("%s: endsScan = %v", testCase.name, got)
		}
	}
}

func TestDroppedSubscriptionIsRenewed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, newDevice("d1"))
		defer h.follow(t)()
		h.bus.drop(nil)
		// The scan that may have been missed is made up for.
		time.Sleep(2 * DefaultSettle)
		synctest.Wait()
		h.expectRequests(t, 1)
		h.store.change("d1", func(device *model.Device) { device.EvidenceHash = "other" })
		h.scanEnds()
		time.Sleep(DefaultSettle)
		synctest.Wait()
		h.expectRequests(t, 2)
	})
}

func TestScanDuringARequestWaitsForIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, newDevice("d1"))
		release := h.holdAnswers()
		defer h.follow(t)()
		h.runNow(t)
		h.store.change("d1", func(device *model.Device) { device.EvidenceHash = "other" })
		h.scanEnds()
		time.Sleep(3 * DefaultSettle)
		synctest.Wait()
		h.expectRequests(t, 1)
		h.expectStatus(t, "d1", model.EnrichmentAnalysing)
		release()
		synctest.Wait()
		for _, suggested := range h.store.suggestions("d1") {
			if got := suggested.Suggestion.EvidenceHash; got != "hash-d1" {
				t.Errorf("suggestion under %q, want the hash that was sent", got)
			}
		}
		// It was answered under the hash that was sent, so it waits again.
		if got := h.store.state("d1"); got.EvidenceHash != "hash-d1" || got.Status != model.EnrichmentQueued {
			t.Errorf("state = %+v", got)
		}
		time.Sleep(DefaultSettle)
		synctest.Wait()
		h.expectRequests(t, 2)
	})
}

func TestRunNowRefusals(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, newDevice("d1"))
		cancelled, cancel := context.WithCancel(t.Context())
		cancel()
		if err := h.RunNow(cancelled); !errors.Is(err, context.Canceled) {
			t.Errorf("cancelled: %v", err)
		}
		h.settings.set(func(s *fakeSettings) { s.value.Enabled = false })
		if err := h.RunNow(t.Context()); !errors.Is(err, model.ErrDisabled) {
			t.Errorf("off: %v", err)
		}
		h.settings.set(func(s *fakeSettings) { s.value.Enabled, s.value.DailyLimit = true, 0 })
		if err := h.RunNow(t.Context()); !errors.Is(err, model.ErrDailyLimit) {
			t.Errorf("limit of zero: %v", err)
		}
		h.expectStatus(t, "d1", model.EnrichmentQueued)
		h.expectRequests(t, 0)

		h.settings.set(func(s *fakeSettings) { s.value.DailyLimit = 5 })
		release := h.holdAnswers()
		h.runNow(t)
		if err := h.RunNow(t.Context()); !errors.Is(err, model.ErrBusy) {
			t.Errorf("while one is out: %v", err)
		}
		release()
		synctest.Wait()
		h.runNow(t) // nothing is waiting
		h.expectRequests(t, 1)
	})
}

func TestRunNowOutlivesItsCaller(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, newDevice("d1"))
		release := h.holdAnswers()
		ctx, cancel := context.WithCancel(t.Context())
		if err := h.RunNow(ctx); err != nil {
			t.Fatal(err)
		}
		cancel()
		synctest.Wait()
		release()
		synctest.Wait()
		h.expectStatus(t, "d1", model.EnrichmentSuggested)
	})
}

func TestDailyLimitCountsCallsByLocalDay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, newDevice("d1"))
		h.settings.set(func(s *fakeSettings) { s.value.DailyLimit = 3 })
		h.enricher.Reply = func(context.Context, model.EnrichRequest) (model.EnrichResult, error) {
			return model.EnrichResult{Calls: 2}, errTest
		}
		now := time.Now()
		time.Sleep(startOfDay(now).AddDate(0, 0, 1).Add(-time.Hour).Sub(now)) // 23:00
		h.runNow(t)
		h.runNow(t) // starts at 2 of 3 and passes the limit by one
		if err := h.RunNow(t.Context()); !errors.Is(err, model.ErrDailyLimit) {
			t.Fatalf("err = %v", err)
		}
		if got := h.status(t).CallsToday; got != 4 {
			t.Errorf("calls = %d, want 4", got)
		}
		time.Sleep(time.Hour)
		if got := h.status(t).CallsToday; got != 0 {
			t.Errorf("calls after midnight = %d", got)
		}
		h.runNow(t)
		h.expectRequests(t, 3)
	})
}

func TestMoreThanOneRequestfulRollsOver(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var devices []model.Device
		for index := range MaxDevices + 5 {
			devices = append(devices, newDevice(fmt.Sprintf("d%02d", index)))
		}
		h := newHarness(t, devices...)
		h.runNow(t)
		h.expectRequests(t, 1)
		if got := h.status(t); got.Waiting != 5 || len(got.Preview.Devices) != 5 || got.LastRunDevices != MaxDevices {
			t.Errorf("status = %+v", got)
		}
		time.Sleep(time.Second)
		h.runNow(t)
		sizes := []int{}
		for _, request := range h.enricher.Requests() {
			sizes = append(sizes, len(request.Devices))
		}
		if !slices.Equal(sizes, []int{MaxDevices, 5}) || h.status(t).Waiting != 0 {
			t.Errorf("requests of %v devices", sizes)
		}
	})
}

func TestOutcomeIsDatedWhenItArrives(t *testing.T) {
	for name, testCase := range map[string]struct {
		failure error
		want    model.EnrichmentStatus
	}{
		"no answer": {nil, model.EnrichmentQueued},
		"failure":   {errTest, model.EnrichmentFailed},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newHarness(t, newDevice("d1"))
				h.enricher.Reply = func(context.Context, model.EnrichRequest) (model.EnrichResult, error) {
					time.Sleep(time.Minute)
					return model.EnrichResult{}, testCase.failure
				}
				h.runNow(t)
				time.Sleep(time.Minute)
				synctest.Wait()
				h.expectStatus(t, "d1", testCase.want)
				run := h.store.runs[0]
				if got := h.store.state("d1").UpdatedAt; !got.Equal(run.FinishedAt) || got.Equal(run.SentAt) {
					t.Errorf("updated at %v, run %+v", got, run)
				}
			})
		})
	}
}

func TestTheLongestWaitingGoFirst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var devices []model.Device
		for index := range MaxDevices + 5 {
			devices = append(devices, newDevice(fmt.Sprintf("d%02d", index)))
		}
		h := newHarness(t, devices...)
		h.enricher.Reply = func(context.Context, model.EnrichRequest) (model.EnrichResult, error) {
			time.Sleep(time.Second)
			return model.EnrichResult{}, nil // nothing is answered, so all stay queued
		}
		for range 2 {
			h.runNow(t)
			time.Sleep(time.Minute)
			synctest.Wait()
		}
		h.expectRequests(t, 2)
		var got []string
		for _, device := range h.enricher.Requests()[1].Devices[:5] {
			got = append(got, device.Vendor)
		}
		want := []string{"Vendor d20", "Vendor d21", "Vendor d22", "Vendor d23", "Vendor d24"}
		if !slices.Equal(got, want) {
			t.Errorf("first of the second request = %v, want %v", got, want)
		}
	})
}

func TestPartialAnswerKeepsTheRestQueued(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, newDevice("d1"), newDevice("d2"), newDevice("d3"))
		h.enricher.Reply = func(_ context.Context, request model.EnrichRequest) (model.EnrichResult, error) {
			result := enrichtest.Answer(request)
			result.Answers["z9"] = result.Answers["a1"]
			delete(result.Answers, "b2")
			result.Answers["c3"] = model.EnrichAnswer{Type: "toaster", Confidence: "low", Rationale: "r"}
			return result, nil
		}
		h.runNow(t)
		h.expectStatus(t, "d1", model.EnrichmentSuggested)
		for _, id := range []string{"d2", "d3"} {
			h.expectStatus(t, id, model.EnrichmentQueued)
			if got := h.store.state(id); got.EvidenceHash != "" || got.Error == "" || len(h.store.suggestions(id)) != 0 {
				t.Errorf("%s = %+v", id, got)
			}
		}
		facts := h.store.suggestions("d1")
		if len(facts) != 2 {
			t.Fatalf("suggestions = %+v", facts)
		}
		want := model.Suggestion{
			CLI: enrichtest.CLI, Model: enrichtest.Model, Confidence: model.ConfidenceMedium,
			Rationale: enrichtest.Rationale, EvidenceHash: "hash-d1",
		}
		if *facts[0].Suggestion != want || !facts[0].ObservedAt.Equal(time.Now()) {
			t.Errorf("fact = %+v, %+v", facts[0], *facts[0].Suggestion)
		}
		if got := h.status(t); got.Waiting != 2 || got.Enriched != 1 || got.SuggestionsWaiting != 2 || got.LastError != "" {
			t.Errorf("status = %+v", got)
		}
	})
}

func TestFailedRequestIsSentAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, newDevice("d1"))
		h.enricher.Reply = func(context.Context, model.EnrichRequest) (model.EnrichResult, error) {
			return model.EnrichResult{}, fmt.Errorf("exit status 1\n%s", strings.Repeat("x", 1000))
		}
		h.runNow(t)
		h.expectStatus(t, "d1", model.EnrichmentFailed)
		got := h.status(t)
		if got.Waiting != 0 || len(got.Preview.Devices) != 1 || got.CallsToday != 0 {
			t.Errorf("status = %+v", got)
		}
		if !strings.HasPrefix(got.LastError, "exit status 1 x") || len(got.LastError) > maxErrorRunes {
			t.Errorf("error = %q", got.LastError)
		}
		h.enricher.Reply = nil
		h.runNow(t)
		h.expectStatus(t, "d1", model.EnrichmentSuggested)
		if got := h.store.state("d1"); got.Error != "" {
			t.Errorf("state = %+v", got)
		}
	})
}

func TestEmptyAnswerIsReported(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, newDevice("d1"))
		h.enricher.Reply = func(context.Context, model.EnrichRequest) (model.EnrichResult, error) {
			return model.EnrichResult{}, nil
		}
		h.runNow(t)
		h.expectStatus(t, "d1", model.EnrichmentQueued)
		if got := h.status(t); got.LastError != noAnswerText || got.CallsToday != 1 {
			t.Errorf("status = %+v", got)
		}
	})
}

func TestDeviceChangedWhileARequestIsOut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, newDevice("d1"), newDevice("d2"))
		release := h.holdAnswers()
		h.runNow(t)
		h.store.remove("d1")
		h.store.change("d2", func(device *model.Device) {
			device.Facts = append(slices.Clone(device.Facts),
				fact(model.FieldName, "Mine", model.SourceUser, model.LevelYours),
				fact(model.FieldType, "phone", model.SourceUser, model.LevelYours))
		})
		release()
		synctest.Wait()
		h.expectStatus(t, "d2", model.EnrichmentDone)
		if got := h.store.suggestions("d2"); len(got) != 0 {
			t.Errorf("suggestions = %+v", got)
		}
		if h.log.Len() != 0 {
			t.Errorf("log = %s", h.log)
		}
	})
}

func TestStoppingStoresTheOutcome(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, newDevice("d1"))
		h.holdAnswers()
		stop := h.follow(t)
		h.runNow(t)
		stop()
		h.expectStatus(t, "d1", model.EnrichmentFailed)
		if h.store.runs[0].FinishedAt.IsZero() || h.store.runs[0].Error == "" {
			t.Errorf("run = %+v", h.store.runs[0])
		}
		if err := h.RunNow(t.Context()); !errors.Is(err, errStopped) {
			t.Errorf("RunNow = %v", err)
		}
		if err := h.Run(t.Context()); !errors.Is(err, errStarted) {
			t.Errorf("Run = %v", err)
		}
	})
}

func TestAnEndedProcessLeavesNothingBehind(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, newDevice("d1"))
		h.store.states["d1"] = model.Enrichment{DeviceID: "d1", Status: model.EnrichmentAnalysing}
		h.store.runs = []model.AIRun{{ID: "r1", SentAt: time.Now(), Calls: 1, DeviceIDs: []string{"d1"}}}
		defer h.follow(t)()
		h.expectStatus(t, "d1", model.EnrichmentQueued)
		if got := h.status(t); got.Analysing != nil || got.LastError != interruptedText || got.CallsToday != 1 {
			t.Errorf("status = %+v", got)
		}
	})
}

func TestStoreFailures(t *testing.T) {
	for _, method := range []string{"Devices", "Enrichments", "AIRuns", "SaveAIRun", "SaveEnrichments"} {
		t.Run(method, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newHarness(t, newDevice("d1"))
				h.store.fail(method, errTest)
				if err := h.RunNow(t.Context()); !errors.Is(err, errTest) {
					t.Errorf("RunNow = %v", err)
				}
				stop := h.follow(t)
				h.scanEnds()
				time.Sleep(DefaultSettle)
				synctest.Wait()
				stop()
				h.expectRequests(t, 0)
				if h.log.Len() == 0 {
					t.Error("nothing was logged")
				}
			})
		})
	}
}

func TestUnstoredAnswerIsAskedForAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, newDevice("d1"))
		h.store.fail("AddSuggestions", errTest)
		h.runNow(t)
		if got := h.store.state("d1"); got.Status != model.EnrichmentQueued || got.EvidenceHash != "" {
			t.Errorf("state = %+v", got)
		}
		if !strings.Contains(h.log.String(), errTest.Error()) {
			t.Errorf("log = %s", h.log)
		}
	})
}

func TestStoreFailingDuringARequest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, newDevice("d1"))
		release := h.holdAnswers()
		h.runNow(t)
		for _, method := range []string{"SaveEnrichments", "SaveAIRun", "Devices"} {
			h.store.fail(method, errTest)
		}
		release()
		synctest.Wait()
		for _, method := range []string{"SaveEnrichments", "SaveAIRun", "Devices"} {
			h.store.fail(method, nil)
		}
		// The queue is free again, and the next run puts the state right.
		h.runNow(t)
		h.expectRequests(t, 2)
		h.expectStatus(t, "d1", model.EnrichmentSuggested)
	})
}

func TestConcurrentUse(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, newDevice("d1"), newDevice("d2"))
		h.settings.set(func(s *fakeSettings) { s.value.DailyLimit = 1000 })
		stop := h.follow(t)
		for worker := range 8 {
			go func() {
				for round := range 20 {
					h.store.change("d1", func(device *model.Device) { device.EvidenceHash = fmt.Sprint(worker, round) })
					if err := h.RunNow(t.Context()); err != nil && !errors.Is(err, model.ErrBusy) {
						t.Errorf("RunNow = %v", err)
					}
					if _, err := h.Status(t.Context()); err != nil {
						t.Errorf("Status = %v", err)
					}
					h.scanEnds()
					time.Sleep(time.Second)
				}
			}()
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		stop()
		h.expectStatus(t, "d1", model.EnrichmentSuggested)
		if h.log.Len() != 0 {
			t.Errorf("log = %s", h.log)
		}
	})
}
