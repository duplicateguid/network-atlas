package parse

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"udit.ca/network-atlas/internal/model"
)

// The raw captures of a run directory.
const (
	fileComplete            = "collection-complete.txt"
	fileMetadata            = "metadata.txt"
	fileInterfaces          = "ip-addresses.txt"
	fileRoutes              = "ipv4-routes.txt"
	fileNeighbours          = "ip-neighbors-after.txt"
	fileNameServers         = "nmcli-device-details.txt"
	fileMDNS                = "mdns-services.txt"
	fileResolvedNames       = "mdns-address-names.txt"
	fileSockets             = "local-sockets.txt"
	fileUSB                 = "usb-devices.txt"
	filePCI                 = "pci-devices.txt"
	fileBluetoothController = "bluetooth-controller.txt"
	fileBluetoothPaired     = "bluetooth-paired.txt"
	fileBluetoothConnected  = "bluetooth-connected.txt"

	nmapFiles = "nmap-*.txt"
	// runNameLayout is how the collector names a run directory. A suffix may
	// follow.
	runNameLayout = "20060102-150405"
)

// ErrIncomplete is returned for a run directory whose collection did not finish.
var ErrIncomplete = errors.New("collection is incomplete")

// Result is what a run directory holds.
type Result struct {
	// Host is this machine. Save it before the observations are merged, which
	// need its interface.
	Host model.Host
	// At is when the run was collected, and the time of every observation.
	At           time.Time
	Observations []model.Observation
}

// Run reads the captures in a run directory. A capture that is missing gives
// nothing, and one that failed gives what it still shows, except where a short
// list would clear what is known.
func Run(directory string, tier model.Tier) (Result, error) {
	if _, err := os.Stat(filepath.Join(directory, fileComplete)); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Result{}, fmt.Errorf("%w: %s", ErrIncomplete, directory)
		}
		return Result{}, err
	}
	run := &runReader{directory: directory, tier: tier}
	about, routes := run.text(fileMetadata), run.text(fileRoutes)
	at, err := collectedAt(about, filepath.Base(directory))
	if err != nil {
		return Result{}, err
	}
	run.at = at
	host := Host(about, routes)
	if host.Hostname == "" {
		host.Hostname, _ = os.Hostname()
	}
	observations := slices.Concat(
		Hostname(host, run.capture(fileMetadata)), run.network(host.Interface), run.hardware(),
	)
	if run.err != nil {
		return Result{}, run.err
	}
	return Result{Host: host, At: at, Observations: observations}, nil
}

// collectedAt is the time in the metadata, else the one in the directory name.
func collectedAt(about, name string) (time.Time, error) {
	if at, err := time.Parse(time.RFC3339, metadata(about)[metadataCollected]); err == nil {
		return at, nil
	}
	at, err := time.ParseInLocation(runNameLayout, name[:min(len(name), len(runNameLayout))], time.Local)
	if err != nil {
		return time.Time{}, fmt.Errorf("find when run %s was collected: %w", name, err)
	}
	return at, nil
}

// runReader reads captures and keeps the first error.
type runReader struct {
	directory string
	tier      model.Tier
	at        time.Time
	err       error
}

func (r *runReader) capture(file string) Capture {
	return Capture{Tier: r.tier, At: r.at, File: file}
}

// text returns a capture, or nothing when it is missing.
func (r *runReader) text(file string) string {
	data, err := os.ReadFile(filepath.Join(r.directory, file))
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) && r.err == nil {
			r.err = err
		}
		return ""
	}
	return strings.ToValidUTF8(string(data), "")
}

// complete returns the captures of commands that all succeeded.
func (r *runReader) complete(files ...string) ([]string, bool) {
	texts := make([]string, len(files))
	for index, file := range files {
		texts[index] = r.text(file)
		if texts[index] == "" || !Succeeded(texts[index]) {
			return nil, false
		}
	}
	return texts, true
}

func (r *runReader) network(primary string) []model.Observation {
	var result []model.Observation
	if texts, ok := r.complete(fileInterfaces); ok {
		result = Interfaces(texts[0], primary, r.capture(fileInterfaces))
	}
	// The pattern is valid, which is the only thing that Glob reports.
	scans, _ := filepath.Glob(filepath.Join(r.directory, nmapFiles))
	for _, path := range scans {
		file := filepath.Base(path)
		result = append(result, Nmap(r.text(file), r.capture(file))...)
	}
	for _, source := range []struct {
		file string
		read func(string, Capture) []model.Observation
	}{
		{fileRoutes, Gateways},
		{fileNameServers, NameServers},
		{fileNeighbours, Neighbours},
		{fileMDNS, MDNS},
		{fileResolvedNames, ResolvedNames},
	} {
		result = append(result, source.read(r.text(source.file), r.capture(source.file))...)
	}
	return result
}

// hardware reads the lists that replace what was known, so that each needs a
// command that succeeded.
func (r *runReader) hardware() []model.Observation {
	var result []model.Observation
	for _, source := range []struct {
		file string
		read func(string, Capture) []model.Observation
	}{
		{fileSockets, Sockets},
		{fileUSB, USB},
		{filePCI, PCI},
	} {
		if texts, ok := r.complete(source.file); ok {
			result = append(result, source.read(texts[0], r.capture(source.file))...)
		}
	}
	files := []string{fileBluetoothController, fileBluetoothPaired, fileBluetoothConnected}
	if texts, ok := r.complete(files...); ok {
		result = append(result, Bluetooth(texts[0], texts[1], texts[2], r.capture(fileBluetoothPaired))...)
	}
	return result
}
