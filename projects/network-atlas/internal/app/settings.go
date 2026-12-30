package app

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"udit.ca/network-atlas/internal/config"
	"udit.ca/network-atlas/internal/model"
)

// settingsStore is a model.SettingsStore over the configuration file. It reads
// the file for each call, so that what the user writes there applies.
type settingsStore struct {
	path    string
	subnets model.SubnetSource
	// mu keeps two changes from each writing over the other.
	mu sync.Mutex
}

var _ model.SettingsStore = (*settingsStore)(nil)

func settingsOf(cfg *config.Config) model.Settings {
	return model.Settings{Schedule: cfg.Scan.Settings(), AI: cfg.AI.Settings()}
}

// Settings implements model.SettingsStore.
func (s *settingsStore) Settings(context.Context) (model.Settings, error) {
	cfg, err := config.LoadFrom(s.path)
	if err != nil {
		return model.Settings{}, err
	}
	return settingsOf(cfg), nil
}

// UpdateSettings implements model.SettingsStore.
func (s *settingsStore) UpdateSettings(_ context.Context, patch model.SettingsPatch) (model.Settings, error) {
	return s.change(func(cfg *config.Config) error {
		if err := patchSchedule(cfg, patch.Schedule); err != nil {
			return err
		}
		return patchAI(cfg, patch.AI)
	})
}

// ApproveSubnet implements model.SettingsStore.
func (s *settingsStore) ApproveSubnet(ctx context.Context, cidr string) (model.Settings, error) {
	prefix, err := config.ParseSubnet(cidr)
	if err != nil {
		return model.Settings{}, fmt.Errorf("%w: %w", model.ErrNotEligible, err)
	}
	connected, err := s.subnets.ConnectedSubnets(ctx)
	if err != nil {
		return model.Settings{}, err
	}
	if !slices.ContainsFunc(connected, func(subnet model.Subnet) bool { return subnet.CIDR == prefix.String() }) {
		return model.Settings{}, fmt.Errorf("%w: %s is not connected to this machine", model.ErrNotEligible, prefix)
	}
	return s.change(func(cfg *config.Config) error {
		approved := func(held string) bool {
			other, err := config.ParseSubnet(held)
			return err == nil && other == prefix
		}
		if !slices.ContainsFunc(cfg.Scan.ApprovedSubnets, approved) {
			cfg.Scan.ApprovedSubnets = append(cfg.Scan.ApprovedSubnets, prefix.String())
		}
		return nil
	})
}

// change reads the file, applies a change and writes it back.
func (s *settingsStore) change(apply func(*config.Config) error) (model.Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cfg, err := config.LoadFrom(s.path)
	if err != nil {
		return model.Settings{}, err
	}
	if err := apply(cfg); err != nil {
		return model.Settings{}, err
	}
	if err := config.SaveTo(cfg, s.path); err != nil {
		return model.Settings{}, err
	}
	return settingsOf(cfg), nil
}

// set changes a value when a patch gives one.
func set[T any](target *T, value *T) {
	if value != nil {
		*target = *value
	}
}

func patchSchedule(cfg *config.Config, patch *model.SchedulePatch) error {
	if patch == nil {
		return nil
	}
	schedule := cfg.Scan.Settings()
	set(&schedule.SweepIntervalMinutes, patch.SweepIntervalMinutes)
	set(&schedule.InventoryAt, patch.InventoryAt)
	scan, err := config.ScanFromSettings(schedule)
	if err != nil {
		return err
	}
	cfg.Scan = scan
	return nil
}

func patchAI(cfg *config.Config, patch *model.AIPatch) error {
	if patch == nil {
		return nil
	}
	ai := cfg.AI.Settings()
	set(&ai.Enabled, patch.Enabled)
	set(&ai.CLI, patch.CLI)
	set(&ai.Model, patch.Model)
	set(&ai.DailyLimit, patch.DailyLimit)
	set(&ai.Send, patch.Send)
	changed, err := config.AIFromSettings(ai)
	if err != nil {
		return err
	}
	cfg.AI = changed
	return nil
}
