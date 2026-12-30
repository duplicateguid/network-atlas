package model

import (
	"context"
	"time"
)

// Update is what one round of merging observations writes.
//
// For each device, Apply inserts or replaces its discovered state: identity
// flags, state, reach, times, MissedSweeps, EvidenceHash, addresses, services,
// peripherals, and the facts at LevelStated and LevelDerived. It leaves the
// facts at LevelYours and LevelSuggested, Known and the enrichment state as
// they are, so an edit survives every rescan.
type Update struct {
	Devices   []Device
	Sightings []Sighting
	Changes   []Change
	// Evidence is keyed by device ID and replaces the earlier evidence of the
	// same source.
	Evidence map[string][]Evidence
	// Merged maps the ID of a device to the ID that survives it, as when a
	// device without a MAC is later matched to one. Apply moves the old
	// device's sightings, changes, evidence, yours and suggested facts, Known
	// and enrichment state to the survivor, which wins where both have one, and
	// deletes the old device. The survivor is in Devices. Whoever publishes the
	// events sends device-removed for the old ID.
	Merged map[string]string
}

// ChangeFilter selects changes. A zero field selects everything.
type ChangeFilter struct {
	DeviceID string
	Kinds    []ChangeKind
	Since    time.Time
	Until    time.Time
	Limit    int
}

// SightingFilter selects sightings. A zero field selects everything.
type SightingFilter struct {
	DeviceID string
	Tier     Tier
	Since    time.Time
	Until    time.Time
}

// ScanFilter selects scan runs. A zero field selects everything.
type ScanFilter struct {
	Tier  Tier
	Since time.Time
	Limit int
}

// Store keeps everything between scans. It is safe for concurrent use and
// returns non-nil lists. A method given an unknown ID returns ErrNotFound.
type Store interface {
	DeviceStore
	HistoryStore
	ScanStore
	EnrichmentStore

	// Stats reports the size of what is kept.
	Stats(ctx context.Context) (StorageStats, error)
	Close() error
}

// DeviceStore keeps the devices.
type DeviceStore interface {
	// Devices returns every device with its resolved fields filled.
	Devices(ctx context.Context) ([]Device, error)
	Device(ctx context.Context, id string) (Device, error)
	Evidence(ctx context.Context, deviceID string) ([]Evidence, error)
	// Apply writes an Update in one transaction and returns its changes with
	// their IDs. Discovery calls it from one goroutine at a time.
	Apply(ctx context.Context, update Update) ([]Change, error)
	// EditDevice stores an edit as facts at LevelYours and records a
	// ChangeEdited for each field that changed. Known is not a fact, and
	// setting it records no change.
	EditDevice(ctx context.Context, id string, edit DeviceEdit, at time.Time) (Device, error)
	// DeleteDevice forgets a device, its facts and sightings. Its changes stay.
	DeleteDevice(ctx context.Context, id string) error
	// Host returns the zero Host before SaveHost.
	Host(ctx context.Context) (Host, error)
	SaveHost(ctx context.Context, host Host) error
}

// HistoryStore keeps changes and sightings.
type HistoryStore interface {
	// Changes returns the newest first.
	Changes(ctx context.Context, filter ChangeFilter) ([]Change, error)
	// Sightings returns the oldest first.
	Sightings(ctx context.Context, filter SightingFilter) ([]Sighting, error)
	// PruneSightings deletes sightings before a time and returns how many.
	PruneSightings(ctx context.Context, before time.Time) (int, error)
}

// ScanStore keeps scan runs and collector health.
type ScanStore interface {
	// SaveScanRun inserts or replaces a run by its ID.
	SaveScanRun(ctx context.Context, run ScanRun) error
	// ScanRuns returns the newest first.
	ScanRuns(ctx context.Context, filter ScanFilter) ([]ScanRun, error)
	// SaveCollectorStates inserts or replaces states by name.
	SaveCollectorStates(ctx context.Context, states []CollectorState) error
	CollectorStates(ctx context.Context) ([]CollectorState, error)
}

// EnrichmentStore keeps suggestions and the enrichment state.
type EnrichmentStore interface {
	// AddSuggestions stores facts at LevelSuggested, replacing the device's
	// earlier suggestion for the same field. A new value gets a new fact ID.
	AddSuggestions(ctx context.Context, deviceID string, facts []Fact) error
	// ResolveSuggestion removes a suggestion. Accepting it first stores its
	// value at LevelYours; suggested tags are added to the shown ones, up to
	// MaxTags. A ChangeEdited is recorded only when the shown value changes.
	ResolveSuggestion(ctx context.Context, deviceID, factID string, action SuggestionAction, at time.Time) (Device, error)
	// ClearSuggestions removes every suggestion and returns how many.
	ClearSuggestions(ctx context.Context) (int, error)
	// SaveEnrichments inserts or replaces states by device ID.
	SaveEnrichments(ctx context.Context, states []Enrichment) error
	Enrichments(ctx context.Context) ([]Enrichment, error)
	// SaveAIRun inserts or replaces a run by its ID.
	SaveAIRun(ctx context.Context, run AIRun) error
	// AIRuns returns the runs sent at or after a time, newest first.
	AIRuns(ctx context.Context, since time.Time) ([]AIRun, error)
}
