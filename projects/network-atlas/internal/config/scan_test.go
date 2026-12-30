package config

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"udit.ca/network-atlas/internal/model"
)

const testSubnet = "192.168.50.0/24"

// writeConfig writes a configuration file for one test and returns its path.
func writeConfig(t *testing.T, yaml string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// expectScan loads a configuration and checks its scan section.
func expectScan(t *testing.T, path string, want ScanConfig) *Config {
	t.Helper()
	cfg, err := LoadFrom(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(cfg.Scan, want) {
		t.Fatalf("%s: got %#v, want %#v", path, cfg.Scan, want)
	}
	return cfg
}

func TestLoadScan(t *testing.T) {
	for name, test := range map[string]struct {
		yaml string
		want ScanConfig // the zero value when loading fails
	}{
		"left out":        {"server_port: 8001", defaultScan()},
		"empty":           {"scan:", defaultScan()},
		"one key":         {"scan:\n  sweep_interval: 1h", ScanConfig{time.Hour, DefaultInventoryAt, nil}},
		"only on request": {"scan:\n  sweep_interval: 0s\n  inventory_at: \"\"", ScanConfig{}},
		"bare zero":       {"scan:\n  sweep_interval: 0", ScanConfig{0, DefaultInventoryAt, nil}},
		"aliased zero":    {"bare_port: &off 0\nscan:\n  sweep_interval: *off", ScanConfig{0, DefaultInventoryAt, nil}},
		"unquoted time":   {"scan:\n  inventory_at: 23:30", ScanConfig{DefaultSweepInterval, "23:30", nil}},
		"subnets": {
			"scan:\n  approved_subnets: [" + testSubnet + "]",
			ScanConfig{DefaultSweepInterval, DefaultInventoryAt, []string{testSubnet}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			path := writeConfig(t, test.yaml)
			cfg := expectScan(t, path, test.want)
			if err := SaveTo(cfg, path); err != nil {
				t.Fatal(err)
			}
			expectScan(t, path, test.want) // saved and loaded
		})
	}
}

func TestLoadScanRefuses(t *testing.T) {
	for name, test := range map[string]struct{ yaml, want string }{
		"bare number":   {"scan:\n  sweep_interval: 15", "needs a unit"},
		"bare fraction": {"scan:\n  sweep_interval: 0.5", "needs a unit"},
		"bare negative": {"scan:\n  sweep_interval: -1", "needs a unit"},
		"not a section": {"scan: 0", "cannot unmarshal"},
	} {
		t.Run(name, func(t *testing.T) {
			path := writeConfig(t, test.yaml)
			if _, err := LoadFrom(path); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got %v, want an error with %q", err, test.want)
			}
		})
	}
}

func TestScanValidate(t *testing.T) {
	for name, scan := range map[string]ScanConfig{
		"negative interval": {SweepInterval: -time.Minute},
		"seconds":           {SweepInterval: 90 * time.Second},
		"long interval":     {SweepInterval: MaxSweepInterval + time.Minute},
		"hour":              {InventoryAt: "24:00"},
		"short time":        {InventoryAt: "6:00"},
		"not a time":        {InventoryAt: "noon"},
		"not a subnet":      {ApprovedSubnets: []string{"192.168.50.1"}},
		"public subnet":     {ApprovedSubnets: []string{testSubnet, "192.0.2.0/24"}},
		"IPv6 subnet":       {ApprovedSubnets: []string{"fd00::/64"}},
		"beyond private":    {ApprovedSubnets: []string{"10.0.0.0/7"}},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := Default()
			cfg.Scan = scan
			if err := cfg.Validate(); !errors.Is(err, model.ErrInvalid) {
				t.Fatalf("got %v, want an invalid value", err)
			}
		})
	}
}

func TestScanSettings(t *testing.T) {
	scan := ScanConfig{SweepInterval: 30 * time.Minute, InventoryAt: "04:15", ApprovedSubnets: []string{testSubnet}}
	settings := scan.Settings()
	if settings.SweepIntervalMinutes != 30 || settings.InventoryAt != "04:15" {
		t.Fatalf("unexpected settings: %#v", settings)
	}
	back, err := ScanFromSettings(settings)
	if err != nil || !reflect.DeepEqual(back, scan) {
		t.Fatalf("got %#v, %v", back, err)
	}
	if subnets := (ScanConfig{}).Settings().ApprovedSubnets; subnets == nil {
		t.Fatal("no approved subnets should be an empty list")
	}
	for _, minutes := range []int{-1, 24*60 + 1, math.MaxInt, math.MinInt} {
		if _, err := ScanFromSettings(model.ScheduleSettings{SweepIntervalMinutes: minutes}); !errors.Is(err, model.ErrInvalid) {
			t.Errorf("%d minutes: got %v, want an invalid value", minutes, err)
		}
	}
}

func TestParseSubnetClearsHostBits(t *testing.T) {
	for given, want := range map[string]string{
		"192.168.50.12/24": testSubnet,
		"10.0.0.0/8":       "10.0.0.0/8",
		"172.31.4.0/22":    "172.31.4.0/22",
	} {
		prefix, err := ParseSubnet(given)
		if err != nil || prefix.String() != want {
			t.Errorf("%s: got %s, %v", given, prefix, err)
		}
	}
}
