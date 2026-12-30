package model

import "context"

// Prober asks devices about themselves. It stops when ctx ends, and a device
// that does not answer is not an error. When ctx ends it returns what it has
// found so far together with ctx.Err(). Different probers run concurrently.
type Prober interface {
	// Name identifies the prober in its CollectorState.
	Name() string
	Probe(ctx context.Context, targets ProbeTargets) ([]Observation, error)
}

// Sink receives what listeners notice. It is safe for concurrent use.
type Sink interface {
	Observe(ctx context.Context, observations []Observation) error
	Report(ctx context.Context, state CollectorState) error
}

// Listener watches the network without probing it. A tool it runs may make a
// system daemon send ordinary traffic, such as mDNS queries.
type Listener interface {
	Name() string
	// Listen blocks until ctx ends, restarting what it supervises as needed.
	// When its tool is missing it reports CollectorUnavailable once and returns
	// nil at once.
	Listen(ctx context.Context, sink Sink) error
}

// Merger folds observations into the stored devices and publishes what
// changed. internal/identity implements it. It is safe for concurrent use and
// serializes its work itself, so that only one Update is built and applied at a
// time.
type Merger interface {
	// Observe merges what was seen. It never counts a device as missed.
	Observe(ctx context.Context, observations []Observation) error
	// FinishSweep merges everything a successful sweep saw, and counts a miss
	// for each device with a current address on request.Subnets that the
	// observations do not show answering or advertising. A failed or cancelled
	// sweep is not a miss: pass what it saw to Observe instead.
	FinishSweep(ctx context.Context, request ScanRequest, observations []Observation) error
}

// Classifier derives facts from what is known about a device. It is safe for
// concurrent use.
type Classifier interface {
	// Classify returns the device with its derived facts from SourceRules
	// replaced and its service labels filled. Other facts are not touched. It
	// reads Facts, Services and the identity flags, never the resolved fields,
	// which are empty for a new device. It ignores facts at LevelSuggested and
	// its own earlier SourceRules facts. It does not modify the slices it is
	// given.
	Classify(device Device) Device
}

// TierRunner does the work of a sweep or inventory and stores what it finds.
type TierRunner interface {
	// RunTier calls progress from one goroutine at a time and never after it
	// returns. progress returns quickly.
	RunTier(ctx context.Context, request ScanRequest, progress func(ScanProgress)) error
}

// SubnetSource lists the private, directly connected subnets. Block W1
// implements it. It is safe for concurrent use.
type SubnetSource interface {
	ConnectedSubnets(ctx context.Context) ([]Subnet, error)
}

// Scheduler runs the sweep and inventory tiers. It is safe for concurrent use.
type Scheduler interface {
	// ScanNow starts a run and returns without waiting for it. It returns
	// ErrBusy while that tier is running.
	ScanNow(ctx context.Context, tier Tier) (ScanRun, error)
	// Current returns the running scan that started last, if any.
	Current() (ScanRun, bool)
	// Tiers returns the standing of the sweep and inventory tiers. The server
	// works out the listen tier from sightings.
	Tiers(ctx context.Context) ([]TierStatus, error)
	// Subnets returns the connected subnets, approved or not.
	Subnets(ctx context.Context) ([]Subnet, error)
	// Reload reads the schedule settings again.
	Reload(ctx context.Context) error
}

// SettingsStore reads and writes the settings in the configuration file. Block
// W1 implements it. It is safe for concurrent use.
type SettingsStore interface {
	Settings(ctx context.Context) (Settings, error)
	// UpdateSettings returns ErrInvalid for a value it does not accept.
	UpdateSettings(ctx context.Context, patch SettingsPatch) (Settings, error)
	// ApproveSubnet returns ErrNotEligible for a subnet that is not private and
	// directly connected.
	ApproveSubnet(ctx context.Context, cidr string) (Settings, error)
}

// Enricher asks a model about devices. It sends nothing but the request and a
// fixed instruction. The result is untrusted and the caller validates it. It is
// safe for concurrent use.
type Enricher interface {
	Enrich(ctx context.Context, request EnrichRequest) (EnrichResult, error)
}

// AgentCLI reports on the agent CLI that an Enricher uses. It is safe for
// concurrent use.
type AgentCLI interface {
	Info(ctx context.Context) CLIInfo
	// Check runs a small prompt. A failing CLI is reported in the CLICheck. It
	// does not count towards the daily limit.
	Check(ctx context.Context) (CLICheck, error)
	// Models lists a CLI's models, reading them again when refresh is true. An
	// empty cli is the configured one, and an unknown one is ErrInvalid. It
	// answers GET /api/ai/models?cli=&refresh=, where both are optional.
	Models(ctx context.Context, cli string, refresh bool) (ModelList, error)
}

// EnrichQueue decides what is sent for enrichment and when. It is safe for
// concurrent use.
type EnrichQueue interface {
	// RunNow starts a request without waiting for it. It returns ErrDisabled,
	// ErrBusy or ErrDailyLimit when it cannot.
	RunNow(ctx context.Context) error
	// RunDevice is RunNow for one device, waiting or not. A device that is not
	// stored is ErrNotFound.
	RunDevice(ctx context.Context, deviceID string) error
	// Status returns everything in AIStatus but CLI, which is nil and which the
	// server fills from AgentCLI.
	Status(ctx context.Context) (AIStatus, error)
}

// EventBus carries live updates within the process. It is safe for concurrent
// use.
type EventBus interface {
	// Publish never blocks.
	Publish(event Event)
	// Subscribe returns the events published from now on. The channel is closed
	// when ctx ends, or when the subscriber falls too far behind.
	Subscribe(ctx context.Context) <-chan Event
}
