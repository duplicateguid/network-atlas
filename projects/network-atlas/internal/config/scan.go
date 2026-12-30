package config

import (
	"fmt"
	"net/netip"
	"slices"
	"time"

	"gopkg.in/yaml.v3"
	"udit.ca/network-atlas/internal/model"
)

// The schedule of a new installation.
const (
	DefaultSweepInterval = 15 * time.Minute
	DefaultInventoryAt   = "06:00"
)

// MaxSweepInterval is the longest accepted sweep_interval.
const MaxSweepInterval = 24 * time.Hour

const timeOfDayLayout = "15:04"

const (
	sweepIntervalKey  = "sweep_interval"
	sweepIntervalName = "scan." + sweepIntervalKey
)

// privateRanges are the IPv4 ranges set aside for private networks.
var privateRanges = []netip.Prefix{
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"),
}

// ScanConfig controls the scan tiers.
type ScanConfig struct {
	// SweepInterval is a duration in whole minutes, such as 15m. 0s, or a bare
	// 0, sweeps only on request.
	SweepInterval time.Duration `yaml:"sweep_interval"`
	// InventoryAt is a local time as HH:MM. An empty string runs the inventory
	// only on request.
	InventoryAt string `yaml:"inventory_at"`
	// ApprovedSubnets are the private subnets that may be probed.
	ApprovedSubnets []string `yaml:"approved_subnets,omitempty"`
}

func defaultScan() ScanConfig {
	return ScanConfig{SweepInterval: DefaultSweepInterval, InventoryAt: DefaultInventoryAt}
}

// UnmarshalYAML reads the section over the values that s already holds. It also
// takes a bare 0 as the sweep_interval, which YAML reads as a number rather than
// a duration.
func (s *ScanConfig) UnmarshalYAML(node *yaml.Node) error {
	node, err := spellOutZero(node)
	if err != nil {
		return err
	}
	type plain ScanConfig // without this method
	return node.Decode((*plain)(s))
}

// spellOutZero returns the section with a bare 0 sweep_interval written as 0s.
// Any other number has no unit and is refused.
func spellOutZero(section *yaml.Node) (*yaml.Node, error) {
	result := *section
	result.Content = slices.Clone(section.Content)
	for index := 1; index < len(result.Content); index += 2 {
		if result.Content[index-1].Value != sweepIntervalKey {
			continue
		}
		value := result.Content[index]
		if value.Kind == yaml.AliasNode {
			value = value.Alias
		}
		if tag := value.ShortTag(); tag != "!!int" && tag != "!!float" {
			continue
		}
		var number float64
		if err := value.Decode(&number); err != nil || number != 0 {
			return nil, fmt.Errorf("%w: %s: %s needs a unit, such as 15m; only 0 may be written without one",
				model.ErrInvalid, sweepIntervalName, value.Value)
		}
		result.Content[index] = &yaml.Node{Kind: yaml.ScalarNode, Value: "0s"}
	}
	return &result, nil
}

// Validate returns an error that wraps model.ErrInvalid for a value that is not
// accepted.
func (s ScanConfig) Validate() error {
	if s.SweepInterval < 0 || s.SweepInterval > MaxSweepInterval || s.SweepInterval%time.Minute != 0 {
		return fmt.Errorf("%w: %s must be whole minutes up to %s, or 0s to sweep only on request",
			model.ErrInvalid, sweepIntervalName, MaxSweepInterval)
	}
	if s.InventoryAt != "" {
		if _, _, err := ParseTimeOfDay(s.InventoryAt); err != nil {
			return fmt.Errorf("scan.inventory_at: %w", err)
		}
	}
	for _, cidr := range s.ApprovedSubnets {
		if _, err := ParseSubnet(cidr); err != nil {
			return fmt.Errorf("scan.approved_subnets: %w", err)
		}
	}
	return nil
}

// Settings returns the configuration in the shape of the settings API.
func (s ScanConfig) Settings() model.ScheduleSettings {
	return model.ScheduleSettings{
		SweepIntervalMinutes: int(s.SweepInterval / time.Minute),
		InventoryAt:          s.InventoryAt,
		ApprovedSubnets:      append([]string{}, s.ApprovedSubnets...),
	}
}

// ScanFromSettings is the reverse of ScanConfig.Settings. It validates the
// result, and its error wraps model.ErrInvalid.
func ScanFromSettings(settings model.ScheduleSettings) (ScanConfig, error) {
	// Clamping keeps a huge number from overflowing into an accepted one.
	limit := int(MaxSweepInterval/time.Minute) + 1
	minutes := min(max(settings.SweepIntervalMinutes, -1), limit)
	scan := ScanConfig{
		SweepInterval:   time.Duration(minutes) * time.Minute,
		InventoryAt:     settings.InventoryAt,
		ApprovedSubnets: slices.Clone(settings.ApprovedSubnets),
	}
	if err := scan.Validate(); err != nil {
		return ScanConfig{}, err
	}
	return scan, nil
}

// ParseTimeOfDay reads a time as HH:MM.
func ParseTimeOfDay(value string) (hour, minute int, err error) {
	parsed, err := time.Parse(timeOfDayLayout, value)
	if err != nil || len(value) != len(timeOfDayLayout) {
		return 0, 0, fmt.Errorf("%w: %q is not a time as HH:MM", model.ErrInvalid, value)
	}
	return parsed.Hour(), parsed.Minute(), nil
}

// ParseSubnet reads a private IPv4 subnet in CIDR notation and clears its host
// bits, so that two spellings of one subnet compare equal.
func ParseSubnet(cidr string) (netip.Prefix, error) {
	prefix, err := netip.ParsePrefix(cidr)
	if err != nil {
		return netip.Prefix{}, fmt.Errorf("%w: %q is not a subnet in CIDR notation", model.ErrInvalid, cidr)
	}
	prefix = prefix.Masked()
	for _, private := range privateRanges {
		if prefix.Bits() >= private.Bits() && private.Contains(prefix.Addr()) {
			return prefix, nil
		}
	}
	return netip.Prefix{}, fmt.Errorf("%w: %q is not a private IPv4 subnet", model.ErrInvalid, cidr)
}
