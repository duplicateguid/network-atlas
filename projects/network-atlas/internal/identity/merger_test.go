package identity

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"udit.ca/network-atlas/internal/model"
)

func TestNewNeedsItsParts(t *testing.T) {
	full := Options{Store: &fakeStore{}, Classifier: fakeClassifier{}, Events: &fakeBus{}}
	tests := []struct {
		name  string
		strip func(*Options)
		fails bool
	}{
		{"complete", func(*Options) {}, false},
		{"no store", func(o *Options) { o.Store = nil }, true},
		{"no classifier", func(o *Options) { o.Classifier = nil }, true},
		{"no bus", func(o *Options) { o.Events = nil }, true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			options := full
			test.strip(&options)
			merger, err := New(options)
			expect(t, "failed", err != nil, test.fails)
			if merger != nil && (merger.now == nil || merger.newID() == "" || merger.log == nil) {
				t.Error("defaults are missing")
			}
		})
	}
}

func TestJoining(t *testing.T) {
	h := newHarness(t)
	h.sweep(
		serving(with(answered("00-00-5E-00-53-01", ipA), fact(model.FieldName, "Kitchen Speaker", model.SourceMDNS)), cast),
		neighbour(model.ReachAnswered, macA, ipA),
	)

	device := h.device("d1")
	expect(t, "MAC", device.MAC, macA)
	expect(t, "state", device.State, model.StateOnline)
	expect(t, "reach", device.Reach, model.ReachAnswered)
	expect(t, "first seen", device.FirstSeen, start)
	expect(t, "last seen", device.LastSeen, start)
	expect(t, "seen by", device.LastSeenBy, []string{model.SourceNmap, model.SourceNeighbour})
	expect(t, "addresses", current(device), []string{ipA})
	expect(t, "label", device.Services[0].Label, "Google Cast")
	expect(t, "derived type", resolved(device.Facts, model.FieldType), string(model.TypeSpeaker))
	if device.EvidenceHash == "" {
		t.Error("no evidence hash")
	}

	change := h.newChanges()[0]
	expect(t, "kind", change.Kind, model.ChangeJoined)
	expect(t, "name", change.DeviceName, "Kitchen Speaker")
	expect(t, "address", change.Address, ipA)
	expect(t, "seen by", change.SeenBy, device.LastSeenBy)
	expect(t, "sightings", len(h.store.sightings), 2)
	expect(t, "device events", h.bus.count(model.EventDeviceChanged), 1)
	expect(t, "change events", h.bus.count(model.EventChangeRecorded), 1)
}

func TestARepeatedRoundWritesNothingNew(t *testing.T) {
	h := newHarness(t)
	batch := []model.Observation{serving(answered(macA, ipA), cast)}
	h.sweep(batch...)
	h.newChanges()
	h.sweep(batch...)

	update := h.store.updates[len(h.store.updates)-1]
	expect(t, "devices written", len(update.Devices), 0)
	expect(t, "changes", kinds(h.newChanges()), []string{})
	expect(t, "sightings", len(h.store.sightings), 1)
	expect(t, "device events", h.bus.count(model.EventDeviceChanged), 1)
}

func TestNothingToDo(t *testing.T) {
	h := newHarness(t)
	h.observe()
	h.observe(neighbour(model.ReachCached, macA, ipA))
	h.sweep()
	expect(t, "updates", len(h.store.updates), 0)
}

func TestSightings(t *testing.T) {
	h := newHarness(t)
	h.later(12*time.Minute + 30*time.Second)
	h.observe(heard(macA, ipA, ip6A))
	h.later(time.Minute)
	h.observe(heard(macA, ipA, ip6A))
	h.observe(neighbour(model.ReachCached, macA, ipA))
	h.observe(model.Observation{Source: model.SourceUSB, Tier: model.TierInventory, ThisMachine: true})

	expect(t, "sightings", len(h.store.sightings), 3)
	expect(t, "listen time", h.store.sightings[0].At, start.Add(10*time.Minute))
	expect(t, "without an address", h.store.sightings[2].Address, "")
}

func TestEvidence(t *testing.T) {
	h := newHarness(t)
	raw := func(source, file, text string) model.Observation {
		observation := answered(macA, ipA)
		observation.Evidence = &model.Evidence{Source: source, SourceFile: file, Text: text}
		return observation
	}
	h.sweep(
		raw("", "nmap.txt", "one\n"), raw("", "nmap.txt", "two"), raw("", "nmap.txt", "one"),
		raw(model.SourceMetadata, "", "secret"), raw(model.SourceIP, "run/metadata.txt", "secret"),
	)

	evidence := h.store.evidence["d1"]
	expect(t, "sources", len(evidence), 1)
	expect(t, "source", evidence[0].Source, model.SourceNmap)
	expect(t, "text", evidence[0].Text, "one\ntwo")
	expect(t, "tier", evidence[0].Tier, model.TierSweep)
	expect(t, "time", evidence[0].ObservedAt, start)
}

func TestErrors(t *testing.T) {
	broken := errors.New("broken")
	tests := []struct {
		name    string
		prepare func(*fakeStore)
		want    error
	}{
		{"devices", func(s *fakeStore) { s.devicesErr = broken }, broken},
		{"host", func(s *fakeStore) { s.hostErr = broken }, broken},
		{"apply", func(s *fakeStore) { s.applyErrs = []error{broken} }, broken},
		{"changes", func(s *fakeStore) { s.changesErr = broken }, broken},
		{"always gone", func(s *fakeStore) {
			s.applyErrs = []error{model.ErrNotFound, model.ErrNotFound, model.ErrNotFound}
		}, model.ErrNotFound},
		{"gone once", func(s *fakeStore) { s.applyErrs = []error{model.ErrNotFound} }, nil},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			h := newHarness(t)
			h.sweep(answered(macA, ipA))
			h.sweep()
			h.sweep()
			test.prepare(h.store)
			err := h.merger.Observe(context.Background(), h.stamp([]model.Observation{answered(macA, ipA)}))
			if !errors.Is(err, test.want) {
				t.Errorf("error = %v, want %v", err, test.want)
			}
		})
	}
}

func TestPublishingADeviceThatCannotBeRead(t *testing.T) {
	h := newHarness(t)
	h.store.deviceErr = model.ErrNotFound
	h.observe(answered(macA, ipA))
	expect(t, "device events", h.bus.count(model.EventDeviceChanged), 0)
	expect(t, "change events", h.bus.count(model.EventChangeRecorded), 1)
	if !strings.Contains(h.log.String(), "d1") {
		t.Errorf("log = %q", h.log.String())
	}
}

func TestDeleteDevice(t *testing.T) {
	h := newHarness(t)
	h.observe(answered(macA, ipA))
	if err := h.merger.DeleteDevice(context.Background(), "d1"); err != nil {
		t.Fatalf("DeleteDevice: %v", err)
	}
	expect(t, "devices", h.deviceIDs(), []string{})
	expect(t, "removed events", h.bus.count(model.EventDeviceRemoved), 1)

	err := h.merger.DeleteDevice(context.Background(), "d1")
	if !errors.Is(err, model.ErrNotFound) {
		t.Errorf("error = %v", err)
	}
	expect(t, "removed events", h.bus.count(model.EventDeviceRemoved), 1)
}

func TestConcurrentUse(t *testing.T) {
	h := newHarness(t)
	var wait sync.WaitGroup
	repeat := func(times int, merge func() error) {
		wait.Go(func() {
			for range times {
				if err := merge(); err != nil {
					t.Error(err)
				}
			}
		})
	}
	for range 8 {
		repeat(20, func() error {
			return h.merger.Observe(context.Background(), []model.Observation{answered(macA, ipA), heard(macB, ipB)})
		})
		repeat(5, func() error {
			return h.merger.FinishSweep(context.Background(), model.ScanRequest{}, nil)
		})
	}
	wait.Wait()
	expect(t, "devices", len(h.deviceIDs()), 2)
}
