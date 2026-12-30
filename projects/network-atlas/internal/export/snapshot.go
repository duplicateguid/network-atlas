// Package export writes what the store holds as a snapshot of schema 1.x, so
// that the validate and schema commands and readers of latest.json keep
// working.
package export

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"udit.ca/network-atlas/internal/model"
	"udit.ca/network-atlas/internal/schema"
)

// ErrEmpty is returned when nothing is stored, as a snapshot needs a node.
var ErrEmpty = errors.New("no devices are stored")

// Source is the part of model.Store that a snapshot is made from.
type Source interface {
	Devices(ctx context.Context) ([]model.Device, error)
	Evidence(ctx context.Context, deviceID string) ([]model.Evidence, error)
	Host(ctx context.Context) (model.Host, error)
	CollectorStates(ctx context.Context) ([]model.CollectorState, error)
	ScanRuns(ctx context.Context, filter model.ScanFilter) ([]model.ScanRun, error)
}

const (
	// sourceFileExtension names the raw capture of a source that has none
	// recorded.
	sourceFileExtension = ".txt"
	// unknown is what the schema calls anything that cannot be told.
	unknown = "unknown"

	statusComplete = "complete"
	statusPartial  = "partial"

	collectorOK          = "ok"
	collectorFailed      = "failed"
	collectorTimeout     = "timeout"
	collectorUnavailable = "unavailable"
)

// Snapshot builds the snapshot of everything stored, as of now.
func Snapshot(ctx context.Context, source Source, now time.Time) (schema.Snapshot, error) {
	var snapshot schema.Snapshot
	devices, err := source.Devices(ctx)
	if err != nil {
		return snapshot, err
	}
	if len(devices) == 0 {
		return snapshot, ErrEmpty
	}
	host, err := source.Host(ctx)
	if err != nil {
		return snapshot, err
	}
	devices, captured, err := capturesOf(ctx, source, devices)
	if err != nil {
		return snapshot, err
	}
	nodes := buildNodes(host, devices, captured)
	states, err := source.CollectorStates(ctx)
	if err != nil {
		return snapshot, err
	}
	collectors, warnings := collectorsOf(states)
	runs, err := source.ScanRuns(ctx, model.ScanFilter{})
	if err != nil {
		return snapshot, err
	}
	id, collectedAt := latestRun(runs, devices, now)
	snapshot = schema.Snapshot{
		SchemaVersion: schema.Version,
		SnapshotID:    id,
		CollectedAt:   collectedAt.Format(time.RFC3339),
		GeneratedAt:   now.Format(time.RFC3339),
		Host:          schema.Host{Hostname: host.Hostname, Kernel: host.Kernel},
		Status:        statusComplete,
		Collectors:    collectors,
		Warnings:      warnings,
		Nodes:         nodes,
	}
	if len(warnings) > 0 {
		snapshot.Status = statusPartial
	}
	if err := schema.Validate(snapshot); err != nil {
		return schema.Snapshot{}, fmt.Errorf("the exported snapshot is invalid: %w", err)
	}
	return snapshot, nil
}

// latestRun names the snapshot after the newest successful run. When there is
// none, it takes when a device was last seen, and now if no device says. The
// runs are newest first.
func latestRun(runs []model.ScanRun, devices []model.Device, now time.Time) (string, time.Time) {
	index := slices.IndexFunc(runs, func(run model.ScanRun) bool { return run.Status == model.ScanOK })
	if index < 0 {
		seen := newestSeen(devices, now)
		return seen.Format("20060102-150405"), seen
	}
	return runs[index].ID, runs[index].FinishedAt
}

func newestSeen(devices []model.Device, fallback time.Time) time.Time {
	var newest time.Time
	for _, device := range devices {
		if device.LastSeen.After(newest) {
			newest = device.LastSeen
		}
	}
	if newest.IsZero() {
		return fallback
	}
	return newest
}

// collectorStatus maps a status to one of the schema's, and reports false for
// a collector that the snapshot leaves out.
func collectorStatus(status model.CollectorStatus) (string, bool) {
	switch status {
	case model.CollectorOK, model.CollectorRunning:
		return collectorOK, true
	case model.CollectorFailed:
		return collectorFailed, true
	case model.CollectorTimeout, model.CollectorPaused:
		return collectorTimeout, true
	case model.CollectorUnavailable:
		return collectorUnavailable, true
	case model.CollectorNotApplicable:
		return "", false
	default:
		return collectorFailed, true
	}
}

func collectorsOf(states []model.CollectorState) ([]schema.CollectorStatus, []schema.Warning) {
	collectors := []schema.CollectorStatus{}
	warnings := []schema.Warning{}
	sorted := slices.SortedFunc(slices.Values(states), func(a, b model.CollectorState) int {
		return strings.Compare(a.Name, b.Name)
	})
	for _, state := range sorted {
		status, listed := collectorStatus(state.Status)
		if !listed {
			continue
		}
		file := cmp.Or(state.SourceFile, state.Name+sourceFileExtension)
		collectors = append(collectors, schema.CollectorStatus{Name: state.Name, SourceFile: file, Status: status, ExitCode: state.ExitCode})
		if status == collectorOK {
			continue
		}
		message := file + ": " + status
		if state.ExitCode != nil {
			message += " (exit " + strconv.Itoa(*state.ExitCode) + ")"
		}
		warnings = append(warnings, schema.Warning{Collector: state.Name, Message: message})
	}
	return collectors, warnings
}

// capturesOf reads the evidence of each device, keyed by its ID. A device that
// was forgotten or merged since the list was read is left out, and ErrEmpty is
// returned when none remains.
func capturesOf(ctx context.Context, source Source, devices []model.Device) ([]model.Device, map[string][]schema.Evidence, error) {
	remaining := make([]model.Device, 0, len(devices))
	captured := map[string][]schema.Evidence{}
	for _, device := range devices {
		evidence, err := evidenceOf(ctx, source, device.ID)
		if errors.Is(err, model.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		remaining = append(remaining, device)
		captured[device.ID] = evidence
	}
	if len(remaining) == 0 {
		return nil, nil, ErrEmpty
	}
	return remaining, captured, nil
}

// evidenceOf lists the raw captures behind a device, without their text.
func evidenceOf(ctx context.Context, source Source, deviceID string) ([]schema.Evidence, error) {
	stored, err := source.Evidence(ctx, deviceID)
	if err != nil {
		return nil, err
	}
	result := []schema.Evidence{}
	for _, item := range stored {
		result = append(result, evidence(item.Source, item.SourceFile))
	}
	return result, nil
}

// evidence names a source and its file, substituting what the schema requires
// and the store may leave empty.
func evidence(collector, sourceFile string) schema.Evidence {
	collector = cmp.Or(collector, unknown)
	return schema.Evidence{Collector: collector, SourceFile: cmp.Or(sourceFile, collector+sourceFileExtension)}
}
