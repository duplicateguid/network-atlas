package store

import (
	"testing"
	"time"

	"udit.ca/network-atlas/internal/model"
)

func TestEditDevice(t *testing.T) {
	s := openTest(t)
	applyDevices(t, s, router(stated(model.FieldName, "Gateway")))
	name, kind, note := " Hallway ", model.TypeRouter, "Top shelf"
	tags := []string{"upstairs", " wired", "", "upstairs"}
	got, err := s.EditDevice(t.Context(), routerID,
		model.DeviceEdit{Name: &name, Type: &kind, Tags: &tags, Note: &note}, testNow)
	must(t, err)
	wantEqual(t, "returned device", got, deviceOf(t, s, routerID))
	if got.Name != "Hallway" || got.Type != kind || got.Note != note || got.Known {
		t.Errorf("device = %+v", got)
	}
	wantEqual(t, "tags", got.Tags, []string{"upstairs", "wired"})
	fact := factOf(t, got, model.FieldName, model.LevelYours)
	if fact.Source != model.SourceUser || !fact.ObservedAt.Equal(testNow) {
		t.Errorf("fact = %+v", fact)
	}

	changes := read(t, s.Changes, model.ChangeFilter{})
	if len(changes) != 4 {
		t.Fatalf("%d changes, want one per field", len(changes))
	}
	wantEqual(t, "rename", changes[3], model.Change{
		ID: changes[3].ID, At: testNow, Kind: model.ChangeEdited, DeviceID: routerID, DeviceName: "Hallway",
		Address: routerIP, Field: model.FieldName, From: "Gateway", To: "Hallway",
	})
}

func TestEditRecordsOnlyWhatChanged(t *testing.T) {
	s := openTest(t)
	applyDevices(t, s, router(stated(model.FieldName, "Gateway")))
	edit := func(edit model.DeviceEdit, at time.Time) model.Device {
		t.Helper()
		device, err := s.EditDevice(t.Context(), routerID, edit, at)
		must(t, err)
		return device
	}
	count := func() int { return len(read(t, s.Changes, model.ChangeFilter{})) }

	known, same, name, empty := true, "Gateway", "Hallway", ""
	if device := edit(model.DeviceEdit{Known: &known}, testNow); !device.Known || count() != 0 {
		t.Errorf("known = %v with %d changes", device.Known, count())
	}
	device := edit(model.DeviceEdit{Name: &same}, testNow)
	factOf(t, device, model.FieldName, model.LevelYours)
	if count() != 0 {
		t.Error("repeating the discovered name was recorded")
	}
	edit(model.DeviceEdit{Name: &name}, testNow)
	device = edit(model.DeviceEdit{Name: &name}, testNow.Add(time.Hour))
	if fact := factOf(t, device, model.FieldName, model.LevelYours); count() != 1 || !fact.ObservedAt.Equal(testNow) {
		t.Errorf("after the same edit twice: %d changes, %+v", count(), fact)
	}
	device = edit(model.DeviceEdit{Name: &empty}, testNow.Add(time.Hour))
	if device.Name != "Gateway" || len(device.Facts) != 1 || !device.Known {
		t.Errorf("after removing the edit: %+v", device)
	}
	if newest := read(t, s.Changes, model.ChangeFilter{})[0]; newest.From != name || newest.To != "Gateway" {
		t.Errorf("change = %+v", newest)
	}
	known = false
	if edit(model.DeviceEdit{Known: &known}, testNow).Known {
		t.Error("known was not unset")
	}
}

func TestEditDeviceModel(t *testing.T) {
	s := openTest(t)
	applyDevices(t, s, router(stated(model.FieldModel, "Pro 6")))
	for _, test := range []struct {
		name, typed, want string
		facts             int
	}{
		{"set", " Pro 7 ", "Pro 7", 2},
		{"cleared", "", "Pro 6", 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := s.EditDevice(t.Context(), routerID, model.DeviceEdit{Model: &test.typed}, testNow)
			must(t, err)
			if got.Model != test.want || len(got.Facts) != test.facts {
				t.Errorf("device = %+v", got)
			}
			if change := read(t, s.Changes, model.ChangeFilter{})[0]; change.Field != model.FieldModel || change.To != test.want {
				t.Errorf("change = %+v", change)
			}
		})
	}
}

func TestEditDeviceFails(t *testing.T) {
	s := openTest(t)
	applyDevices(t, s, router())
	known, tags := true, []string{"a,b"}
	_, err := s.EditDevice(t.Context(), unknownID, model.DeviceEdit{Known: &known}, testNow)
	wantError(t, err, model.ErrNotFound)
	_, err = s.EditDevice(t.Context(), routerID, model.DeviceEdit{Known: &known, Tags: &tags}, testNow)
	wantError(t, err, model.ErrInvalid)
	if deviceOf(t, s, routerID).Known {
		t.Error("part of a refused edit was kept")
	}
}
