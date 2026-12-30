package model

// MaxTags is the most tags that an edit or an accepted suggestion gives a device.
const MaxTags = 32

// DeviceEdit is the body of PATCH /api/devices/{id}. A field left out is not
// changed. An empty value removes the user's edit, so that what was discovered
// shows again. A tag cannot contain a comma. Known records no change.
type DeviceEdit struct {
	Name  *string     `json:"name,omitempty"`
	Type  *DeviceType `json:"type,omitempty"`
	Model *string     `json:"model,omitempty"`
	Tags  *[]string   `json:"tags,omitempty"`
	Note  *string     `json:"note,omitempty"`
	Known *bool       `json:"known,omitempty"`
}

// SuggestionAction is what the user does with a suggested fact.
type SuggestionAction string

// The actions on a suggestion.
const (
	SuggestionAccept  SuggestionAction = "accept"
	SuggestionDismiss SuggestionAction = "dismiss"
)

// SuggestionDecision is the body of
// POST /api/devices/{id}/suggestions/{factId}.
type SuggestionDecision struct {
	Action SuggestionAction `json:"action"`
}

// ScanNow is the body of POST /api/scans, which answers with the ScanRun.
type ScanNow struct {
	Tier Tier `json:"tier"`
}

// SubnetApproval is the body of POST /api/subnets, which answers with Settings.
type SubnetApproval struct {
	CIDR string `json:"cidr"`
}

// EnrichAction is what POST /api/enrich is asked to do.
type EnrichAction string

// The actions of POST /api/enrich.
const (
	EnrichRun  EnrichAction = "run"  // answers with AIStatus
	EnrichTest EnrichAction = "test" // answers with CLICheck
)

// EnrichCommand is the body of POST /api/enrich.
type EnrichCommand struct {
	Action EnrichAction `json:"action"`
	// DeviceID has EnrichRun ask about that device alone, also when it was
	// answered before. Empty means the devices that are waiting.
	DeviceID string `json:"deviceId,omitempty"`
}

// ClearedSuggestions answers DELETE /api/suggestions.
type ClearedSuggestions struct {
	Cleared int `json:"cleared"`
}
