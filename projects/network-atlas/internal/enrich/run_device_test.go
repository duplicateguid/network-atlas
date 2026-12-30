package enrich

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"

	"udit.ca/network-atlas/internal/model"
)

func TestRunDeviceAsksAgainAboutOneDevice(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, newDevice("d1"), newDevice("d2"))
		h.runNow(t)
		h.runNow(t) // both are answered, so this sends nothing
		h.expectRequests(t, 1)
		if err := h.RunDevice(t.Context(), "d2"); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		h.expectRequests(t, 2)
		if got := h.enricher.Requests()[1].Devices; len(got) != 1 || got[0].Vendor != "Vendor d2" {
			t.Errorf("devices = %+v", got)
		}
		h.expectStatus(t, "d2", model.EnrichmentSuggested)
	})
}

// A device that was answered before keeps that standing when asking again fails.
func TestRunDeviceFailureKeepsTheAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, newDevice("d1"))
		h.runNow(t)
		h.enricher.Reply = func(context.Context, model.EnrichRequest) (model.EnrichResult, error) {
			return model.EnrichResult{Calls: 1}, errTest
		}
		if err := h.RunDevice(t.Context(), "d1"); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		h.expectRequests(t, 2)
		h.expectStatus(t, "d1", model.EnrichmentSuggested)
	})
}

func TestRunDeviceRefusals(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, newDevice("d1"))
		cancelled, cancel := context.WithCancel(t.Context())
		cancel()
		expect := func(ctx context.Context, id string, want error) {
			t.Helper()
			if err := h.RunDevice(ctx, id); !errors.Is(err, want) {
				t.Errorf("RunDevice(%q) = %v, want %v", id, err, want)
			}
		}
		expect(cancelled, "d1", context.Canceled)
		expect(t.Context(), "", model.ErrNotFound)
		expect(t.Context(), "gone", model.ErrNotFound)
		h.settings.set(func(s *fakeSettings) { s.value.Enabled = false })
		expect(t.Context(), "d1", model.ErrDisabled)
		h.settings.set(func(s *fakeSettings) { s.value.Enabled, s.value.DailyLimit = true, 0 })
		expect(t.Context(), "d1", model.ErrDailyLimit)
		h.expectRequests(t, 0)
	})
}
