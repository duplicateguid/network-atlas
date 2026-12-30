package app

import (
	"errors"
	"slices"
	"testing"

	"udit.ca/network-atlas/internal/model"
)

func ptr[T any](value T) *T { return &value }

func TestUpdateSettings(t *testing.T) {
	tests := []struct {
		name  string
		patch model.SettingsPatch
		check func(model.Settings) bool
		fails error
	}{
		{"schedule", model.SettingsPatch{Schedule: &model.SchedulePatch{
			SweepIntervalMinutes: ptr(30), InventoryAt: ptr("07:30"),
		}}, func(s model.Settings) bool {
			return s.Schedule.SweepIntervalMinutes == 30 && s.Schedule.InventoryAt == "07:30" &&
				slices.Equal(s.Schedule.ApprovedSubnets, []string{homeSubnet})
		}, nil},
		{"ai", model.SettingsPatch{AI: &model.AIPatch{
			Enabled: ptr(true), CLI: ptr("copilot"), Model: ptr("auto"), DailyLimit: ptr(2),
			Send: &model.AISend{Names: true},
		}}, func(s model.Settings) bool {
			return s.AI == model.AISettings{Enabled: true, CLI: "copilot", Model: "auto", DailyLimit: 2, Send: model.AISend{Names: true}}
		}, nil},
		{"nothing", model.SettingsPatch{}, func(s model.Settings) bool { return s.Schedule.SweepIntervalMinutes == 15 }, nil},
		{"bad time", model.SettingsPatch{Schedule: &model.SchedulePatch{InventoryAt: ptr("25:00")}}, nil, model.ErrInvalid},
		{"bad limit", model.SettingsPatch{AI: &model.AIPatch{DailyLimit: ptr(-1)}}, nil, model.ErrInvalid},
	}
	fakeTools(t, nil)
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			app := openTest(t, nil, nil, homeSubnet)
			updated, err := app.settings.UpdateSettings(t.Context(), test.patch)
			if !errors.Is(err, test.fails) {
				t.Fatalf("UpdateSettings() = %v", err)
			}
			read, err := app.settings.Settings(t.Context())
			must(t, err)
			if test.check != nil && (!test.check(updated) || !test.check(read)) {
				t.Errorf("updated %+v, read %+v", updated, read)
			}
		})
	}
}

func TestApproveSubnet(t *testing.T) {
	tests := []struct {
		name, cidr string
		want       []string
		fails      error
	}{
		{"connected", "192.168.50.7/24", []string{homeSubnet}, nil},
		{"not connected", "192.168.51.0/24", nil, model.ErrNotEligible},
		{"public", "8.8.8.0/24", nil, model.ErrNotEligible},
		{"not a subnet", "home", nil, model.ErrNotEligible},
	}
	fakeTools(t, nil)
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			app := openTest(t, nil, nil)
			// Twice, as a subnet is listed once.
			for range 2 {
				settings, err := app.settings.ApproveSubnet(t.Context(), test.cidr)
				if !errors.Is(err, test.fails) {
					t.Fatalf("ApproveSubnet() = %v", err)
				}
				if err == nil && !slices.Equal(settings.Schedule.ApprovedSubnets, test.want) {
					t.Errorf("approved = %v", settings.Schedule.ApprovedSubnets)
				}
			}
		})
	}
}

func TestSettingsThatCannotBeReadOrWritten(t *testing.T) {
	fakeTools(t, map[string]string{"ip": "exit 1"})
	app := openTest(t, nil, nil)
	if _, err := app.settings.ApproveSubnet(t.Context(), homeSubnet); err == nil || errors.Is(err, model.ErrNotEligible) {
		t.Errorf("without routes: %v", err)
	}
	write(t, app.configPath, "tls: [")
	if _, err := app.settings.Settings(t.Context()); err == nil {
		t.Error("a broken file was read")
	}
	if _, err := app.settings.UpdateSettings(t.Context(), model.SettingsPatch{}); err == nil {
		t.Error("a broken file was replaced")
	}
	app.settings.path = app.root + "/atlas.db/config.yaml"
	if _, err := app.settings.UpdateSettings(t.Context(), model.SettingsPatch{}); err == nil {
		t.Error("saved below a file")
	}
}
