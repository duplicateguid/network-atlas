package model

import "time"

// EnrichmentStatus is where a device stands with AI enrichment. Empty means
// nothing is waiting or happening.
type EnrichmentStatus string

// The enrichment statuses of a device.
const (
	EnrichmentQueued    EnrichmentStatus = "queued"
	EnrichmentAnalysing EnrichmentStatus = "analysing"
	EnrichmentSuggested EnrichmentStatus = "suggested" // suggestions wait for the user
	EnrichmentDone      EnrichmentStatus = "done"      // answered, nothing waiting
	// EnrichmentFailed means the whole request holding this device failed. It
	// waits its turn with the queued devices, by Enrichment.UpdatedAt, and is
	// not counted in AIStatus.Waiting. A device whose entry in an answer is missing or invalid stays queued.
	EnrichmentFailed EnrichmentStatus = "failed"
)

// Enrichment is the stored enrichment state of one device. The Store fills
// Device.Enrichment from Status, but reports EnrichmentDone for a device marked
// EnrichmentSuggested that has no suggestion left.
type Enrichment struct {
	DeviceID string
	// EvidenceHash is the hash the device had when it was last answered, so it
	// is sent again only when that changes.
	EvidenceHash string
	Status       EnrichmentStatus
	UpdatedAt    time.Time
	Error        string
	// ProposedNames are names that a model proposed for the device and that were
	// offered or already shown, oldest first.
	ProposedNames []string
}

// AIRun is one request to the agent CLI. The daily limit counts the calls of
// all of today's runs, by local calendar day. A test of the CLI through
// AgentCLI.Check is not a run and does not count.
type AIRun struct {
	ID         string
	SentAt     time.Time
	FinishedAt time.Time // zero while running
	CLI        string
	Model      string
	DeviceIDs  []string
	// Calls is how many times the CLI was called, counting a retry. A running
	// request counts as one.
	Calls int
	Error string
}

// NamedValue is a value with the source it came from, as sent to a model.
type NamedValue struct {
	Value  string `json:"value"`
	Source string `json:"source"`
}

// EnrichDevice is everything about one device that may leave the machine.
//
// It is built from the stated and derived facts and the services, never from
// the resolved fields of Device, which may hold what the user typed. Facts at
// LevelYours (so notes and tags), Fact.Detail and Evidence are never included.
// Services holds Service.Name only, never Instance, Process or Binds, and
// never a service from SourceSockets, whose Name is a local process name.
// Probes carries only facts of the fields listed under Device.EvidenceHash.
//
// A full MAC address is never sent, and no setting allows it. MAC addresses are
// always stripped from every string, whether separated by colons, hyphens or
// dots, or 12 bare hex digits, including ones embedded in hostnames or advertised
// names. No vendor prefix is sent as a field, and the prefixes of recorded
// devices are stripped from strings, as one would complete the tail that a device
// may advertise of an interface that is not recorded (ADR 014 lists the limits).
// The local username is always removed too. AISend.Names covers Vendor, Names
// and RejectedNames, and AISend.Services covers Services and Probes.
type EnrichDevice struct {
	// Key is opaque and only matches the answer to the device.
	Key        string       `json:"key"`
	Vendor     string       `json:"vendor,omitempty"`
	PrivateMAC bool         `json:"privateMac"`
	Names      []NamedValue `json:"names"`
	Services   []string     `json:"services"`
	Probes     []NamedValue `json:"probes"`
	// RejectedNames are names that a model proposed for this device before and
	// that were offered or already shown. They are sent only when the user asks
	// again, and are never sent only because the user typed them.
	RejectedNames []string `json:"rejectedNames,omitempty"`
}

// EnrichRequest is one prompt's worth of devices.
type EnrichRequest struct {
	Devices []EnrichDevice `json:"devices"`
}

// Confidence is how sure a model says it is.
type Confidence string

// The confidence values of an answer.
const (
	ConfidenceLow    Confidence = "low"
	ConfidenceMedium Confidence = "medium"
	ConfidenceHigh   Confidence = "high"
)

// EnrichAnswer is a model's answer about one device. It is untrusted input.
type EnrichAnswer struct {
	Type       DeviceType `json:"type,omitempty"`
	Model      string     `json:"model,omitempty"`
	Name       string     `json:"name,omitempty"`
	Tags       []string   `json:"tags,omitempty"`
	Confidence Confidence `json:"confidence"`
	Rationale  string     `json:"rationale"`
}

// EnrichResult is the answer to an EnrichRequest, keyed by EnrichDevice.Key.
// A key that is absent stays queued.
type EnrichResult struct {
	CLI     string                  `json:"cli"`
	Model   string                  `json:"model"`
	Answers map[string]EnrichAnswer `json:"answers"`
	// Calls is how many times the CLI was called, counting a retry. It is set
	// when Enrich returns an error too.
	Calls int `json:"calls"`
}

// CLICheck is the outcome of testing the agent CLI.
type CLICheck struct {
	At         time.Time `json:"at"`
	OK         bool      `json:"ok"`
	DurationMS int64     `json:"durationMs"`
	Error      string    `json:"error,omitempty"`
}

// CLIInfo is what is known about the configured agent CLI.
type CLIInfo struct {
	CLI       string    `json:"cli"` // "claude" or "copilot"
	Path      string    `json:"path,omitempty"`
	Found     bool      `json:"found"`
	LastCheck *CLICheck `json:"lastCheck,omitempty"` // passed or failed
	// LastSuccessAt is the last time a check or a request worked.
	LastSuccessAt time.Time `json:"lastSuccessAt,omitzero"`
}

// ModelSource says where a model list came from.
type ModelSource string

// The sources of a model list.
const (
	ModelsFromCLI      ModelSource = "cli"
	ModelsFromStale    ModelSource = "stale"    // an earlier list, not current
	ModelsFromFallback ModelSource = "fallback" // nothing was ever read
)

// AIModel is one model the agent CLI offers.
type AIModel struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ModelList answers GET /api/ai/models.
type ModelList struct {
	CLI    string      `json:"cli"`
	Source ModelSource `json:"source"`
	Models []AIModel   `json:"models"`
}

// AIBatch is a request that is out with the agent CLI.
type AIBatch struct {
	SentAt    time.Time `json:"sentAt"`
	DeviceIDs []string  `json:"deviceIds"`
}

// AIStatus is the standing of enrichment for the devices and scans views.
type AIStatus struct {
	Enabled bool `json:"enabled"`
	// CLI is filled by the server from AgentCLI. An ai-status event leaves it
	// out, and a client keeps the one it has.
	CLI                *CLIInfo `json:"cli,omitempty"`
	Analysing          *AIBatch `json:"analysing,omitempty"`
	Waiting            int      `json:"waiting"` // devices queued
	Enriched           int      `json:"enriched"`
	SuggestionsWaiting int      `json:"suggestionsWaiting"`
	// CallsToday is the sum of AIRun.Calls for today.
	CallsToday int `json:"callsToday"`
	// DailyLimit of zero allows no calls; there is no unlimited value. A run
	// starts only while CallsToday is below it, so a retry may pass it by one.
	DailyLimit int `json:"dailyLimit"`
	// LastRunAt is when the last finished request was sent.
	LastRunAt      time.Time `json:"lastRunAt,omitzero"`
	LastRunDevices int       `json:"lastRunDevices"`
	LastError      string    `json:"lastError,omitempty"`
	// Preview is the next request, sent with the scans view only.
	Preview *EnrichRequest `json:"preview,omitempty"`
}
