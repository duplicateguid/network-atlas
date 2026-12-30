package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"udit.ca/network-atlas/internal/model"
)

// discoveredOnly returns what a merge would pass to Apply for a device.
func discoveredOnly(device model.Device) model.Device {
	device.Name, device.Type, device.Model, device.Vendor = "ignored", "ignored", "ignored", "ignored"
	device.Hostname, device.Tags, device.Note, device.Known = "ignored", nil, "ignored", true
	return device
}

// The shared API fixture comes back from the store as it went in.
func TestFixtureRoundTrip(t *testing.T) {
	content, err := os.ReadFile(filepath.Join("..", "model", "testdata", "api-fixture.json"))
	must(t, err)
	var fixture struct {
		Devices model.DevicesResponse `json:"devices"`
	}
	must(t, json.Unmarshal(content, &fixture))
	s := openTest(t)
	var states []model.Enrichment
	for _, view := range fixture.Devices.Devices {
		want := view.Device
		applyDevices(t, s, discoveredOnly(want))
		var offers []model.Fact
		edit := model.DeviceEdit{Known: &want.Known}
		for _, fact := range want.Facts {
			switch fact.Level {
			case model.LevelSuggested:
				offers = append(offers, fact)
			case model.LevelYours:
				switch fact.Field {
				case model.FieldName:
					edit.Name = &want.Name
				case model.FieldType:
					edit.Type = &want.Type
				case model.FieldTags:
					edit.Tags = &want.Tags
				default:
					edit.Note = &want.Note
				}
			default:
			}
		}
		must(t, s.AddSuggestions(t.Context(), want.ID, offers))
		_, err := s.EditDevice(t.Context(), want.ID, edit, testNow)
		must(t, err)
		states = append(states, model.Enrichment{DeviceID: want.ID, Status: want.Enrichment})
	}
	must(t, s.SaveEnrichments(t.Context(), states))
	for _, view := range fixture.Devices.Devices {
		want, got := view.Device, deviceOf(t, s, view.ID)
		if len(got.Facts) != len(want.Facts) {
			t.Errorf("%s: %d facts, want %d", want.ID, len(got.Facts), len(want.Facts))
		}
		got.Facts, want.Facts = nil, nil // their IDs and order are the store's
		wantEqual(t, want.ID, got, want)
	}
}

func TestApplyKeepsWhatItDoesNotOwn(t *testing.T) {
	s := openTest(t)
	applyDevices(t, s, router(stated(model.FieldName, "Gateway"), stated(model.FieldModel, "old")))
	name, known := "Hallway", true
	_, err := s.EditDevice(t.Context(), routerID, model.DeviceEdit{Name: &name, Known: &known}, testNow)
	must(t, err)
	must(t, s.AddSuggestions(t.Context(), routerID, []model.Fact{suggested(model.FieldType, "router")}))
	must(t, s.SaveEnrichments(t.Context(), []model.Enrichment{{DeviceID: routerID, Status: model.EnrichmentSuggested}}))
	before := deviceOf(t, s, routerID)

	update := deviceOf(t, s, routerID)
	update.Known, update.MissedSweeps, update.EvidenceHash = false, 1, "hash"
	update.Facts = append(update.Facts[:0:0], stated(model.FieldName, "Gateway 2"),
		model.Fact{Field: model.FieldNote, Value: "ignored", Source: model.SourceUser, Level: model.LevelYours})
	applyDevices(t, s, update)

	after := deviceOf(t, s, routerID)
	if after.Name != name || !after.Known || after.Enrichment != model.EnrichmentSuggested || after.Note != "" {
		t.Errorf("the user's part changed: %+v", after)
	}
	if after.MissedSweeps != 1 || after.EvidenceHash != "hash" || after.Model != "" {
		t.Errorf("the discovered part did not change: %+v", after)
	}
	for _, level := range []model.Level{model.LevelYours, model.LevelStated} {
		was, is := factOf(t, before, model.FieldName, level), factOf(t, after, model.FieldName, level)
		if was.ID == "" || was.ID != is.ID {
			t.Errorf("the %s name went from ID %q to %q", level, was.ID, is.ID)
		}
	}
}

func TestApplyKeepsOneOfEachFactAndService(t *testing.T) {
	s := openTest(t)
	older := stated(model.FieldHTTPTitle, "older")
	older.ObservedAt = testNow.Add(-time.Minute)
	otherPort := stated(model.FieldHTTPTitle, "other port")
	otherPort.Port = 8080
	device := router(stated(model.FieldHTTPTitle, "newer"), older, otherPort)
	device.Services = []model.Service{
		{Name: "http", Protocol: "tcp", Port: 80, Label: "older", LastSeen: testNow.Add(-time.Minute)},
		{Name: "http", Protocol: "tcp", Port: 8080, Label: "other port"},
		{Name: "http", Protocol: "tcp", Port: 80, Label: "newer", LastSeen: testNow},
	}
	applyDevices(t, s, device)
	got := deviceOf(t, s, routerID)
	if len(got.Facts) != 2 || got.Facts[0].Value != "newer" || got.Facts[1].Value != "other port" {
		t.Errorf("facts = %+v", got.Facts)
	}
	if len(got.Services) != 2 || got.Services[0].Label != "newer" || got.Services[1].Label != "other port" {
		t.Errorf("services = %+v", got.Services)
	}
}

func TestApplyPassesAMACBetweenDevices(t *testing.T) {
	s := openTest(t)
	applyDevices(t, s, router(), printer())
	from, to := router(), printer()
	from.MAC, to.MAC = "", routerMAC
	applyDevices(t, s, to, from)
	if got := deviceOf(t, s, printerID).MAC; got != routerMAC {
		t.Errorf("MAC = %q", got)
	}
}

func TestApplyFailsWhole(t *testing.T) {
	twin := printer()
	twin.MAC = "00:00:5E:00:53:01"
	for name, test := range map[string]struct {
		update model.Update
		want   error
	}{
		"device without an ID":   {model.Update{Devices: []model.Device{{}}}, model.ErrInvalid},
		"two devices, one MAC":   {model.Update{Devices: []model.Device{router(), twin}}, model.ErrInvalid},
		"unknown fact level":     {model.Update{Devices: []model.Device{printer(model.Fact{Level: "rumour"})}}, model.ErrInvalid},
		"sighting of no device":  {model.Update{Sightings: []model.Sighting{sightingOf(unknownID, testNow)}}, model.ErrNotFound},
		"change of no device":    {model.Update{Changes: []model.Change{{DeviceID: unknownID}}}, model.ErrNotFound},
		"change without an ID":   {model.Update{Changes: []model.Change{{}}}, model.ErrNotFound},
		"evidence of no device":  {model.Update{Evidence: map[string][]model.Evidence{unknownID: {evidenceAt(testNow, "")}}}, model.ErrNotFound},
		"merge of no device":     {model.Update{Merged: map[string]string{unknownID: routerID}}, model.ErrNotFound},
		"merge into no device":   {model.Update{Merged: map[string]string{routerID: unknownID}}, model.ErrNotFound},
		"merge into itself":      {model.Update{Merged: map[string]string{routerID: routerID}}, model.ErrInvalid},
		"merge that goes around": {model.Update{Merged: map[string]string{"a": "b", "b": "c", "c": "b"}}, model.ErrInvalid},
	} {
		t.Run(name, func(t *testing.T) {
			s := openTest(t)
			applyDevices(t, s, router())
			update := test.update
			extra := model.Device{ID: "extra"}
			update.Devices = append([]model.Device{extra}, update.Devices...)
			changes, err := s.Apply(t.Context(), update)
			wantError(t, err, test.want)
			if changes != nil {
				t.Errorf("changes = %v", changes)
			}
			devices, err := s.Devices(t.Context())
			must(t, err)
			if len(devices) != 1 || devices[0].MAC != routerMAC {
				t.Errorf("part of the update was kept: %+v", devices)
			}
		})
	}
}

func TestDeleteDevice(t *testing.T) {
	s := openTest(t)
	device := router(stated(model.FieldName, "Gateway"), stated(model.FieldVendor, "eero"))
	device.Services = []model.Service{{Name: "domain"}}
	recorded := apply(t, s, model.Update{
		Devices:   []model.Device{device, printer()},
		Sightings: []model.Sighting{sightingOf(routerID, testNow), sightingOf(printerID, testNow)},
		Changes:   []model.Change{{At: testNow, Kind: model.ChangeJoined, DeviceID: routerID}},
		Evidence:  map[string][]model.Evidence{routerID: {evidenceAt(testNow, "raw")}},
	})
	must(t, s.SaveEnrichments(t.Context(), []model.Enrichment{{DeviceID: routerID}}))
	must(t, s.DeleteDevice(t.Context(), routerID))

	for _, table := range []string{"addresses", "services", "facts", "evidence", "sightings", "enrichments"} {
		var rows int
		must(t, s.reader.QueryRowContext(t.Context(),
			"SELECT count(*) FROM "+table+" WHERE device_id = ?", routerID).Scan(&rows))
		if rows != 0 {
			t.Errorf("%s keeps %d rows", table, rows)
		}
	}
	wantEqual(t, "changes", read(t, s.Changes, model.ChangeFilter{}), recorded)
	if recorded[0].DeviceName != "Gateway" || recorded[0].Vendor != "eero" {
		t.Errorf("recorded as %+v", recorded[0])
	}
	if left := read(t, s.Sightings, model.SightingFilter{}); len(left) != 1 {
		t.Errorf("sightings of the other device: %+v", left)
	}
	wantError(t, s.DeleteDevice(t.Context(), routerID), model.ErrNotFound)
}

func TestUnknownDevice(t *testing.T) {
	s := openTest(t)
	applyDevices(t, s, router())
	for _, id := range []string{unknownID, ""} {
		_, err := s.Device(t.Context(), id)
		wantError(t, err, model.ErrNotFound)
		_, err = s.Evidence(t.Context(), id)
		wantError(t, err, model.ErrNotFound)
	}
}

func TestEmptyListsAreNotNil(t *testing.T) {
	s := openTest(t)
	devices, err := s.Devices(t.Context())
	must(t, err)
	enrichments, err := s.Enrichments(t.Context())
	must(t, err)
	states, err := s.CollectorStates(t.Context())
	must(t, err)
	if devices == nil || enrichments == nil || states == nil || apply(t, s, model.Update{}) == nil ||
		read(t, s.Changes, model.ChangeFilter{}) == nil || read(t, s.Sightings, model.SightingFilter{}) == nil ||
		read(t, s.ScanRuns, model.ScanFilter{}) == nil || read(t, s.AIRuns, testNow) == nil {
		t.Error("a list is nil")
	}
	applyDevices(t, s, printer())
	device := deviceOf(t, s, printerID)
	if device.Tags == nil || device.LastSeenBy == nil || device.Addresses == nil || device.Services == nil ||
		device.Facts == nil || read(t, s.Evidence, printerID) == nil {
		t.Errorf("a list of the device is nil: %+v", device)
	}
}

func TestHost(t *testing.T) {
	s := openTest(t)
	for _, want := range []model.Host{{}, {Hostname: "one"}, {Hostname: "two", Kernel: "Linux", Interface: "eth0"}} {
		if want != (model.Host{}) {
			must(t, s.SaveHost(t.Context(), want))
		}
		got, err := s.Host(t.Context())
		must(t, err)
		wantEqual(t, "host", got, want)
	}
}

func TestResolved(t *testing.T) {
	fact := func(value, source string, level model.Level, minutes, port int) model.Fact {
		return model.Fact{
			Field: model.FieldName, Value: value, Source: source, Level: level, Port: port,
			ObservedAt: testNow.Add(time.Duration(minutes) * time.Minute),
		}
	}
	const want = "winner"
	for name, facts := range map[string][]model.Fact{
		"level before source": {
			fact("", model.SourceUser, model.LevelYours, 9, 0),
			fact("rules", model.SourceMDNS, model.LevelDerived, 9, 0),
			fact(want, model.SourceNmap, model.LevelStated, 0, 0),
		},
		"source before time": {
			fact("later", model.SourceNetBIOS, model.LevelStated, 9, 0),
			fact(want, model.SourceMDNS, model.LevelStated, 0, 0),
			fact("unlisted", probed, model.LevelStated, 9, 0),
		},
		"later before port": {
			fact("earlier", model.SourceBanner, model.LevelStated, 0, 22),
			fact(want, model.SourceBanner, model.LevelStated, 1, 80),
		},
		"lower port": {
			fact("higher", model.SourceBanner, model.LevelStated, 0, 443),
			fact(want, model.SourceBanner, model.LevelStated, 0, 80),
		},
		"never a suggestion": {
			fact("offer", model.SourceAI, model.LevelSuggested, 9, 0),
			fact(want, model.SourceRules, model.LevelDerived, 0, 0),
		},
	} {
		t.Run(name, func(t *testing.T) {
			if got := resolved(facts, model.FieldName); got != want {
				t.Errorf("resolved %q", got)
			}
		})
	}
}
