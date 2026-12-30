package app

import (
	"context"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"udit.ca/network-atlas/internal/collector"
	"udit.ca/network-atlas/internal/config"
	"udit.ca/network-atlas/internal/model"
)

const (
	homeSubnet  = "192.168.50.0/24"
	homeDevice  = "eth0"
	ownAddress  = "192.168.50.10"
	routerIP    = "192.168.50.1"
	printerIP   = "192.168.50.20"
	printerMAC  = "aa:bb:cc:00:00:20"
	printerName = "printer.lan"
	cameraIP    = "192.168.50.30"
	cameraMAC   = "aa:bb:cc:00:00:30"

	routes = "default via " + routerIP + " dev " + homeDevice + "\n" +
		homeSubnet + " dev " + homeDevice + " proto kernel scope link src " + ownAddress + "\n"
	addressShow = "2: " + homeDevice + ": <BROADCAST,MULTICAST,UP,LOWER_UP> mtu 1500 state UP\n" +
		"    link/ether 02:00:00:00:00:10 brd ff:ff:ff:ff:ff:ff\n" +
		"    inet " + ownAddress + "/24 brd 192.168.50.255 scope global " + homeDevice + "\n"
	neighbourTable = printerIP + " dev " + homeDevice + " lladdr " + printerMAC + " REACHABLE\n"
	hostReport     = "Nmap scan report for " + printerName + " (" + printerIP + ")\nHost is up (0.0021s latency).\n"
)

// fakeTools puts scripts in place of every tool, so that nothing but the files
// and processes of the test is used. The listeners stay until they are stopped.
func fakeTools(t *testing.T, extra map[string]string) string {
	t.Helper()
	directory := t.TempDir()
	scripts := map[string]string{
		"ip": `case "$*" in
"-4 route show proto kernel scope link") printf '` + homeSubnet + ` dev ` + homeDevice + `\n' ;;
"-4 route show") printf '` + escaped(routes) + `' ;;
"-details address show") printf '` + escaped(addressShow) + `' ;;
"neigh show") printf '` + escaped(neighbourTable) + `' ;;
"monitor neigh") printf '` + cameraIP + ` dev ` + homeDevice + ` lladdr ` + cameraMAC + ` REACHABLE\n'; exec /bin/sleep 600 ;;
esac`,
		"nmap":         `printf '` + escaped(hostReport) + `'`,
		"avahi-browse": `case "$1" in -arpk) exec /bin/sleep 600 ;; esac`,
	}
	for name, script := range extra {
		scripts[name] = script
	}
	for name, script := range scripts {
		if script == "" {
			continue
		}
		write(t, filepath.Join(directory, name), "#!/bin/sh\n"+script+"\n")
	}
	t.Setenv("PATH", directory)
	return directory
}

func escaped(text string) string { return strings.ReplaceAll(text, "\n", `\n`) }

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o700); err != nil {
		t.Fatal(err)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// fakeProber answers for a printer and records what it was asked to probe.
type fakeProber struct {
	name string
	err  error
	say  []model.Observation

	mu      sync.Mutex
	targets []model.ProbeTargets
}

func (p *fakeProber) Name() string { return p.name }

func (p *fakeProber) Probe(_ context.Context, targets model.ProbeTargets) ([]model.Observation, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.targets = append(p.targets, targets)
	return p.say, p.err
}

func (p *fakeProber) asked() []netip.Addr {
	p.mu.Lock()
	defer p.mu.Unlock()
	var result []netip.Addr
	for _, targets := range p.targets {
		for _, host := range targets.Hosts {
			result = append(result, host.Address)
		}
	}
	return result
}

// named is what a prober hears of a device that states its name.
func named(address, name string) model.Observation {
	at := time.Now()
	return model.Observation{
		Source: model.SourceUPnP, Tier: model.TierSweep, ObservedAt: at, Addresses: []string{address},
		Reach: model.ReachAnswered,
		Facts: []model.Fact{{
			Field: model.FieldName, Value: name, Source: model.SourceUPnP, Level: model.LevelStated, ObservedAt: at,
		}},
	}
}

// openTest opens an App over a data directory of the test, with approved
// subnets and no prober that sends anything.
func openTest(t *testing.T, log io.Writer, probers []model.Prober, approved ...string) *App {
	t.Helper()
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, "state"))
	t.Setenv("HOME", home)
	cfg := config.Default()
	cfg.Scan.ApprovedSubnets = approved
	path := filepath.Join(home, "config.yaml")
	must(t, config.SaveTo(cfg, path))
	app, err := Open(t.Context(), Options{
		DataRoot: filepath.Join(home, "data"), ConfigPath: path, Log: log,
		Probers: func(model.Tier) []model.Prober { return probers },
	})
	must(t, err)
	t.Cleanup(func() { _ = app.Close() })
	return app
}

func devices(t *testing.T, app *App) map[string]model.Device {
	t.Helper()
	stored, err := app.store.Devices(t.Context())
	must(t, err)
	result := map[string]model.Device{}
	for _, device := range stored {
		for _, address := range device.Addresses {
			result[address.IP] = device
		}
	}
	return result
}

func states(t *testing.T, app *App) map[string]model.CollectorState {
	t.Helper()
	stored, err := app.store.CollectorStates(t.Context())
	must(t, err)
	result := map[string]model.CollectorState{}
	for _, state := range stored {
		result[state.Name] = state
	}
	return result
}

func isOwn(address netip.Addr) bool { return address.String() == ownAddress }

func collectorAt(root string) *collector.Runner {
	return collector.New(collector.Options{Root: root})
}
