package enrich

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"udit.ca/network-atlas/internal/agentcli"
	"udit.ca/network-atlas/internal/model"
)

func numbered(count int) []model.Device {
	var devices []model.Device
	for index := range count {
		devices = append(devices, newDevice(fmt.Sprintf("d%02d", index)))
	}
	return devices
}

// largeDevice has more to say than one device may add to a prompt, in signs
// that take the most room.
func largeDevice(id string) model.Device {
	device := newDevice(id)
	for index := range maxListed {
		text := fmt.Sprintf("z%d%s", index, strings.Repeat("@", maxValueRunes))
		device.Facts = append(device.Facts,
			fact(model.FieldName, text, model.SourceMDNS, model.LevelStated),
			fact(model.FieldHTTPTitle, text, model.SourceBanner, model.LevelStated))
		device.Services = append(device.Services, model.Service{Name: text, Source: model.SourceMDNS})
	}
	return device
}

// TestABatchThatAlwaysFailsTakesTurns has more devices than one request holds,
// of which the first requestful makes every request that holds one of it fail.
func TestABatchThatAlwaysFailsTakesTurns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newHarness(t, numbered(MaxDevices+5)...)
		h.settings.set(func(s *fakeSettings) { s.value.DailyLimit = 100 })
		tried := map[string]bool{}
		h.enricher.Reply = func(_ context.Context, request model.EnrichRequest) (model.EnrichResult, error) {
			time.Sleep(time.Second)
			for _, device := range request.Devices {
				tried[device.Vendor] = true
			}
			return model.EnrichResult{Calls: 1}, errTest
		}
		for range 2 {
			h.runNow(t)
			time.Sleep(time.Minute)
			synctest.Wait()
		}
		if len(tried) != MaxDevices+5 {
			t.Errorf("%d devices had a turn, want %d", len(tried), MaxDevices+5)
		}
	})
}

func TestDevicesThatDoNotFitStayQueued(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var devices []model.Device
		for index := range 8 {
			devices = append(devices, largeDevice(fmt.Sprintf("d%02d", index)))
		}
		h := newHarness(t, devices...)
		h.settings.set(func(s *fakeSettings) { s.value.DailyLimit = 100 })
		preview := h.status(t).Preview
		h.runNow(t)
		first := h.enricher.Requests()[0]
		sent := len(first.Devices)
		if sent == 0 || sent >= len(devices) || len(preview.Devices) != sent {
			t.Fatalf("sent %d devices, previewed %d", sent, len(preview.Devices))
		}
		if run := h.store.runs[0]; len(run.DeviceIDs) != sent {
			t.Errorf("the run lists %d devices, want %d", len(run.DeviceIDs), sent)
		}
		for index, device := range devices {
			want := model.EnrichmentQueued
			if index < sent {
				want = model.EnrichmentSuggested
			}
			h.expectStatus(t, device.ID, want)
			if got := h.store.state(device.ID); got.Error != "" {
				t.Errorf("%s = %+v", device.ID, got)
			}
		}
		time.Sleep(time.Second)
		h.runNow(t)
		if got := h.status(t).Waiting; got != 0 {
			t.Errorf("%d devices still wait after a second request", got)
		}
	})
}

func TestPromptIsBounded(t *testing.T) {
	devices := []model.Device{largeDevice("d1"), largeDevice("d2")}
	send := model.AISend{Names: true, Services: true}
	kept, request, err := fitRequest(devices, devices, send, testRedactor(t, testUser))
	if err != nil || len(kept) != len(request.Devices) || len(kept) == 0 {
		t.Fatalf("%d devices for %d, %v", len(kept), len(request.Devices), err)
	}
	for _, device := range request.Devices {
		if size := len(encodeEvidence(device)); size > maxDeviceBytes || len(device.Names) == 0 || len(device.Services) == 0 {
			t.Errorf("a device takes %d bytes: %d names, %d services", size, len(device.Names), len(device.Services))
		}
	}
	if maxPromptBytes+len(retryInstruction) > agentcli.MaxPrompt {
		t.Error("the longest prompt cannot be passed to a CLI")
	}
	// Even the largest device fits alone.
	prompt, err := buildPrompt(buildRequest(devices[:1], devices, send, testRedactor(t, testUser)), true)
	if err != nil || len(prompt) > maxPromptBytes {
		t.Errorf("one device makes %d bytes, %v", len(prompt), err)
	}
}

func TestShortenLeavesTheVendor(t *testing.T) {
	device := model.EnrichDevice{Vendor: strings.Repeat("v", 2*maxDeviceBytes), Names: []model.NamedValue{{Value: "n"}}}
	if got := shorten(device); got.Vendor != device.Vendor || len(got.Names) != 0 {
		t.Errorf("%d names", len(got.Names))
	}
}
