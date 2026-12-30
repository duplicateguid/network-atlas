package app

import (
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"udit.ca/network-atlas/internal/model"
)

// bannerAge is past the 48 hours for which a service that is not listed, or the
// evidence of an inventory, holds, and within the time that evidence is kept.
const bannerAge = 72 * time.Hour

// bannerProber says what the banners of the printer said, some time ago.
func bannerProber() *fakeProber {
	at := time.Now().Add(-bannerAge)
	return &fakeProber{name: "banner", say: []model.Observation{{
		Source: model.SourceBanner, Tier: model.TierInventory, ObservedAt: at, Addresses: []string{printerIP},
		Reach: model.ReachAnswered,
		Facts: []model.Fact{{
			Field: model.FieldSSHBanner, Value: "SSH-2.0-OpenSSH_10.0", Source: model.SourceBanner,
			Level: model.LevelStated, ObservedAt: at, Port: 22,
		}},
		Evidence: &model.Evidence{
			Source: model.SourceBanner, Tier: model.TierInventory, ObservedAt: at, Text: "SSH-2.0-OpenSSH_10.0",
		},
	}}}
}

// kept is what the banners left on a device.
type kept struct {
	facts    []model.Fact
	hash     string
	evidence []model.Evidence
}

func keptOf(t *testing.T, app *App) kept {
	t.Helper()
	device := devices(t, app)[printerIP]
	evidence, err := app.store.Evidence(t.Context(), device.ID)
	must(t, err)
	other := func(fact model.Fact) bool { return fact.Source != model.SourceBanner }
	return kept{
		facts: slices.DeleteFunc(slices.Clone(device.Facts), other),
		hash:  device.EvidenceHash,
		evidence: slices.DeleteFunc(evidence, func(one model.Evidence) bool {
			return one.Source != model.SourceBanner
		}),
	}
}

func TestBannerFactsOutlastSweeps(t *testing.T) {
	for name, quiet := range map[string]bool{"the device answers": false, "the device has gone": true} {
		t.Run(name, func(t *testing.T) {
			tools := fakeTools(t, nil)
			app := openTest(t, nil, nil, homeSubnet)
			banners := bannerProber()
			app.probers = func(tier model.Tier) []model.Prober {
				if tier == model.TierInventory {
					return []model.Prober{banners}
				}
				return nil
			}
			run := func(tier model.Tier) {
				t.Helper()
				must(t, app.RunTier(t.Context(), request(tier, homeSubnet), nil))
			}
			run(model.TierSweep)
			run(model.TierInventory)
			before := keptOf(t, app)
			if len(before.facts) != 1 || len(before.evidence) != 1 {
				t.Fatalf("after the inventory: %+v", before)
			}
			if quiet {
				write(t, filepath.Join(tools, "nmap"), "#!/bin/sh\n")
				write(t, filepath.Join(tools, "ip"), "#!/bin/sh\ncase \"$*\" in \"-4 route show\") printf '"+
					escaped(routes)+"' ;; \"-details address show\") printf '"+escaped(addressShow)+"' ;; esac\n")
			}
			for range model.AwayAfterSweeps {
				run(model.TierSweep)
			}
			if after := keptOf(t, app); !reflect.DeepEqual(after, before) {
				t.Errorf("after the sweeps: %+v, want %+v", after, before)
			}
			if len(banners.targets) != 1 {
				t.Errorf("banners were asked %d times, want once", len(banners.targets))
			}
		})
	}
}
