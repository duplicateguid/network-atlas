package model

import "context"

// Prober asks devices about themselves. It stops when ctx ends, and a device
// that does not answer is not an error.
type Prober interface {
	// Name identifies the prober in its CollectorState.
	Name() string
	Probe(ctx context.Context, targets ProbeTargets) ([]Observation, error)
}

// Sink receives what listeners notice.
type Sink interface {
	Observe(ctx context.Context, observations []Observation) error
	Report(ctx context.Context, state CollectorState) error
}

// Listener watches the network without sending anything.
type Listener interface {
	Name() string
	// Listen blocks until ctx ends, restarting what it supervises as needed.
	Listen(ctx context.Context, sink Sink) error
}

// Classifier derives facts from what is known about a device.
type Classifier interface {
	// Classify returns the device with its derived facts from SourceRules
	// replaced and its service labels filled. Other facts are not touched.
	Classify(device Device) Device
}

// TierRunner does the work of a sweep or inventory and stores what it finds.
type TierRunner interface {
	RunTier(ctx context.Context, request ScanRequest, progress func(ScanProgress)) error
}

// SubnetSource lists the private, directly connected subnets.
type SubnetSource interface {
	ConnectedSubnets(ctx context.Context) ([]Subnet, error)
}

// Scheduler runs the sweep and inventory tiers.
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

// SettingsStore reads and writes the settings in the configuration file.
type SettingsStore interface {
	Settings(ctx context.Context) (Settings, error)
	// UpdateSettings returns ErrInvalid for a value it does not accept.
	UpdateSettings(ctx context.Context, patch SettingsPatch) (Settings, error)
	// ApproveSubnet returns ErrNotEligible for a subnet that is not private and
	// directly connected.
	ApproveSubnet(ctx context.Context, cidr string) (Settings, error)
}

// Enricher asks a model about devices. It sends nothing but the request and a
// fixed instruction. The result is untrusted and the caller validates it.
type Enricher interface {
	Enrich(ctx context.Context, request EnrichRequest) (EnrichResult, error)
}

// AgentCLI reports on the agent CLI that an Enricher uses.
type AgentCLI interface {
	Info(ctx context.Context) CLIInfo
	// Check runs a small prompt. A failing CLI is reported in the CLICheck.
	Check(ctx context.Context) (CLICheck, error)
	// Models lists the CLI's models, reading them again when refresh is true.
	Models(ctx context.Context, refresh bool) (ModelList, error)
}

// EnrichQueue decides what is sent for enrichment and when.
type EnrichQueue interface {
	// RunNow starts a request without waiting for it. It returns ErrDisabled,
	// ErrBusy or ErrDailyLimit when it cannot.
	RunNow(ctx context.Context) error
	// Status returns everything in AIStatus but CLI, which the server fills
	// from AgentCLI.
	Status(ctx context.Context) (AIStatus, error)
}

// EventBus carries live updates within the process.
type EventBus interface {
	// Publish never blocks.
	Publish(event Event)
	// Subscribe returns the events published from now on. The channel is closed
	// when ctx ends, or when the subscriber falls too far behind.
	Subscribe(ctx context.Context) <-chan Event
}
