package model

import "time"

// Tier is one of the three ways of discovering.
type Tier string

// The discovery tiers.
const (
	TierListen    Tier = "listen"    // sends no probes
	TierSweep     Tier = "sweep"     // probes approved subnets
	TierInventory Tier = "inventory" // the slow, rarely changing parts
)

// ScanTrigger says why a scan ran.
type ScanTrigger string

// The triggers of a scan.
const (
	TriggerSchedule ScanTrigger = "schedule"
	TriggerManual   ScanTrigger = "manual"
	TriggerImport   ScanTrigger = "import"
)

// ScanStatus is how a scan run stands.
type ScanStatus string

// The statuses of a scan run.
const (
	ScanRunning   ScanStatus = "running"
	ScanOK        ScanStatus = "ok"
	ScanFailed    ScanStatus = "failed"
	ScanCancelled ScanStatus = "cancelled"
)

// ScanProgress is how far a running scan has come.
type ScanProgress struct {
	Step     int    `json:"step"`
	Steps    int    `json:"steps"`
	Done     int    `json:"done"`
	Total    int    `json:"total"` // addresses to probe; zero when not counted
	Target   string `json:"target,omitempty"`
	Answered int    `json:"answered"`
}

// ScanRun is one run of the sweep or inventory tier.
type ScanRun struct {
	ID         string       `json:"id"`
	Tier       Tier         `json:"tier"`
	Trigger    ScanTrigger  `json:"trigger"`
	Status     ScanStatus   `json:"status"`
	StartedAt  time.Time    `json:"startedAt"`
	FinishedAt time.Time    `json:"finishedAt,omitzero"`
	DurationMS int64        `json:"durationMs"`
	Progress   ScanProgress `json:"progress"`
	Error      string       `json:"error,omitempty"`
}

// ScanRequest is what a TierRunner is asked to do.
type ScanRequest struct {
	RunID string
	Tier  Tier
	// Subnets are the approved, private, directly connected subnets. Nothing
	// outside them is probed.
	Subnets []Subnet
}

// TierStatus is the standing of one tier for the scans view.
type TierStatus struct {
	Tier              Tier      `json:"tier"`
	Running           bool      `json:"running"`
	EventsToday       int       `json:"eventsToday"` // the listen tier only
	LastAt            time.Time `json:"lastAt,omitzero"`
	LastDurationMS    int64     `json:"lastDurationMs"`
	TypicalDurationMS int64     `json:"typicalDurationMs"`
	NextAt            time.Time `json:"nextAt,omitzero"` // unset when only on request
}

// Subnet is a private, directly connected IPv4 subnet.
type Subnet struct {
	CIDR      string `json:"cidr"`
	Interface string `json:"interface"`
	Gateway   string `json:"gateway,omitempty"`
	Approved  bool   `json:"approved"`
}

// CollectorStatus is the outcome of a collector's last run.
type CollectorStatus string

// The statuses of a collector.
const (
	CollectorOK            CollectorStatus = "ok"
	CollectorRunning       CollectorStatus = "running"
	CollectorFailed        CollectorStatus = "failed"
	CollectorTimeout       CollectorStatus = "timeout"
	CollectorUnavailable   CollectorStatus = "unavailable"    // the tool is missing
	CollectorNotApplicable CollectorStatus = "not-applicable" // not a warning
	CollectorPaused        CollectorStatus = "paused"         // backed off until RetryAfter
)

// CollectorState is the health of one collector, listener or prober.
type CollectorState struct {
	Name       string          `json:"name"`
	Label      string          `json:"label"`
	Tier       Tier            `json:"tier"`
	Status     CollectorStatus `json:"status"`
	LastRunAt  time.Time       `json:"lastRunAt,omitzero"`
	DurationMS int64           `json:"durationMs"`
	// Summary says what it found, or why it did not run.
	Summary             string    `json:"summary,omitempty"`
	ConsecutiveTimeouts int       `json:"consecutiveTimeouts"`
	RetryAfter          time.Time `json:"retryAfter,omitzero"`
	// SourceFile and ExitCode feed the snapshot export, which substitutes a
	// SourceFile when it is empty.
	SourceFile string `json:"sourceFile,omitempty"`
	ExitCode   *int   `json:"exitCode,omitempty"`
}
