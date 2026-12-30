package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"udit.ca/network-atlas/internal/model"
)

// A device that no sweep finds any more goes away, which takes two sweeps.
func TestSweepsCountMisses(t *testing.T) {
	tools := fakeTools(t, nil)
	app := openTest(t, nil, nil, homeSubnet)
	sweep := func() {
		t.Helper()
		must(t, app.RunTier(t.Context(), request(model.TierSweep, homeSubnet), nil))
	}
	sweep()
	if state := devices(t, app)[printerIP].State; state != model.StateOnline {
		t.Fatalf("state = %s", state)
	}
	// The printer is switched off.
	write(t, filepath.Join(tools, "nmap"), "#!/bin/sh\n")
	write(t, filepath.Join(tools, "ip"), "#!/bin/sh\ncase \"$*\" in \"-4 route show\") printf '"+escaped(routes)+
		"' ;; \"-details address show\") printf '"+escaped(addressShow)+"' ;; esac\n")
	sweep()
	sweep()
	if state := devices(t, app)[printerIP].State; state != model.StateAway {
		t.Errorf("state = %s", state)
	}
	host, err := app.store.Host(t.Context())
	must(t, err)
	if host.Interface != homeDevice || host.Hostname == "" {
		t.Errorf("host = %+v", host)
	}
}

func TestRunTierPrunesOldRuns(t *testing.T) {
	fakeTools(t, nil)
	app := openTest(t, nil, nil, homeSubnet)
	unmarked := filepath.Join(app.root, "20261202-204353")
	write(t, filepath.Join(unmarked, completionFile), "")
	app.now = func() time.Time { return time.Now().Add(8 * 24 * time.Hour) }
	must(t, app.RunTier(t.Context(), request(model.TierSweep, homeSubnet), nil))
	entries, err := os.ReadDir(app.root)
	must(t, err)
	for _, entry := range entries {
		if entry.IsDir() && entry.Name() != filepath.Base(unmarked) {
			t.Errorf("%s was not deleted", entry.Name())
		}
	}
	if _, err := os.Stat(unmarked); err != nil {
		t.Errorf("the unmarked run is gone: %v", err)
	}
}

func TestStoppedRunTier(t *testing.T) {
	fakeTools(t, nil)
	app := openTest(t, nil, nil, homeSubnet)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := app.RunTier(ctx, request(model.TierSweep, homeSubnet), nil); !errors.Is(err, context.Canceled) {
		t.Errorf("RunTier() = %v", err)
	}
	if err := app.RunTier(t.Context(), request(model.TierListen), nil); !errors.Is(err, model.ErrInvalid) {
		t.Errorf("RunTier(listen) = %v", err)
	}
}

// What was seen is merged also when the run is stopped while probing, and
// counts no device as missed.
func TestStoppedWhileProbing(t *testing.T) {
	fakeTools(t, nil)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	app := openTest(t, nil, []model.Prober{cancellingProber{cancel}}, homeSubnet)
	if err := app.RunTier(ctx, request(model.TierSweep, homeSubnet), nil); !errors.Is(err, context.Canceled) {
		t.Errorf("RunTier() = %v", err)
	}
	if _, found := devices(t, app)[printerIP]; !found {
		t.Error("what was seen is lost")
	}
}

type cancellingProber struct{ cancel context.CancelFunc }

func (cancellingProber) Name() string { return "names" }

func (p cancellingProber) Probe(ctx context.Context, _ model.ProbeTargets) ([]model.Observation, error) {
	p.cancel()
	return nil, ctx.Err()
}
