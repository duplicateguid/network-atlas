package server

import (
	"context"
	"slices"
	"time"

	"udit.ca/network-atlas/internal/model"
)

// change edits a stored device without touching the copies handed out before.
func (s *fakeStore) change(id string, edit func(*model.Device)) (model.Device, error) {
	index := slices.IndexFunc(s.devices, func(device model.Device) bool { return device.ID == id })
	if index < 0 {
		return model.Device{}, model.ErrNotFound
	}
	device := s.devices[index]
	device.Facts = slices.Clone(device.Facts)
	edit(&device)
	s.devices[index] = device
	return device, nil
}

// wrote runs the hook of a test as a write reaches the store.
func (s *fakeStore) wrote() {
	if s.onWrite != nil {
		s.onWrite()
	}
}

// record adds an edit to the history, newest first.
func (s *fakeStore) record(id string, at time.Time, to string) {
	change := model.Change{ID: "new " + to, Kind: model.ChangeEdited, DeviceID: id, At: at, Field: model.FieldName, To: to}
	s.history = slices.Insert(s.history, 0, change)
}

func (s *fakeStore) EditDevice(_ context.Context, id string, edit model.DeviceEdit, at time.Time) (model.Device, error) {
	s.wrote()
	s.edits = append(s.edits, edit)
	if err := s.failures["EditDevice"]; err != nil {
		return model.Device{}, err
	}
	return s.change(id, func(device *model.Device) {
		if edit.Name != nil {
			if device.Name != *edit.Name {
				s.record(id, at, *edit.Name)
			}
			device.Name = *edit.Name
		}
		if edit.Type != nil {
			device.Type = *edit.Type
		}
		if edit.Model != nil {
			device.Model = *edit.Model
		}
		if edit.Tags != nil {
			device.Tags = *edit.Tags
		}
		if edit.Note != nil {
			device.Note = *edit.Note
		}
		if edit.Known != nil {
			device.Known = *edit.Known
		}
	})
}

func (s *fakeStore) DeleteDevice(_ context.Context, id string) error {
	s.wrote()
	if err := s.failures["DeleteDevice"]; err != nil {
		return err
	}
	if _, err := s.change(id, func(*model.Device) {}); err != nil {
		return err
	}
	s.devices = slices.DeleteFunc(s.devices, func(device model.Device) bool { return device.ID == id })
	return nil
}

func (s *fakeStore) ResolveSuggestion(
	_ context.Context, id, factID string, action model.SuggestionAction, at time.Time,
) (model.Device, error) {
	s.wrote()
	found := false
	device, err := s.change(id, func(device *model.Device) {
		index := slices.IndexFunc(device.Facts, func(fact model.Fact) bool { return fact.ID == factID && isSuggested(fact) })
		if found = index >= 0; !found {
			return
		}
		if action == model.SuggestionAccept {
			device.Name = device.Facts[index].Value
			s.record(id, at, device.Name)
		}
		device.Facts = slices.Delete(device.Facts, index, index+1)
	})
	if err == nil && !found {
		err = model.ErrNotFound
	}
	return device, err
}

func (s *fakeStore) ClearSuggestions(context.Context) (int, error) {
	s.wrote()
	if err := s.failures["ClearSuggestions"]; err != nil {
		return 0, err
	}
	cleared := 0
	for _, device := range s.devices {
		_, _ = s.change(device.ID, func(device *model.Device) {
			before := len(device.Facts)
			device.Facts = slices.DeleteFunc(device.Facts, isSuggested)
			cleared += before - len(device.Facts)
		})
	}
	return cleared, nil
}

// fakeSettings keeps settings in memory.
type fakeSettings struct {
	settings model.Settings
	patches  []model.SettingsPatch
	approved []string
	failure  error
}

func (s *fakeSettings) Settings(context.Context) (model.Settings, error) {
	return s.settings, s.failure
}

func (s *fakeSettings) UpdateSettings(_ context.Context, patch model.SettingsPatch) (model.Settings, error) {
	s.patches = append(s.patches, patch)
	return s.settings, s.failure
}

func (s *fakeSettings) ApproveSubnet(_ context.Context, cidr string) (model.Settings, error) {
	s.approved = append(s.approved, cidr)
	return s.settings, s.failure
}
