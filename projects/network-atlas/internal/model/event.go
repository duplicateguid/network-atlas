package model

import "time"

// EventType names what an Event reports. It is also the SSE event name.
type EventType string

// The events of GET /api/events.
const (
	EventDeviceChanged  EventType = "device-changed"  // Device
	EventDeviceRemoved  EventType = "device-removed"  // DeviceID
	EventChangeRecorded EventType = "change-recorded" // Change
	EventScanProgress   EventType = "scan-progress"   // Scan, also when it starts and ends
	EventAIStatus       EventType = "ai-status"       // AI
)

// Event is one live update. Type says which of the other fields is set, and the
// SSE data line is the whole Event as JSON. Device has no New or Presence; a
// client keeps the ones it has or fetches the device again. Device is re-read
// from the Store, so its resolved fields are filled. AI has no CLI.
//
// An Event and everything it points to is read-only once published.
type Event struct {
	Type     EventType `json:"type"`
	At       time.Time `json:"at"`
	DeviceID string    `json:"deviceId,omitempty"`
	Device   *Device   `json:"device,omitempty"`
	Change   *Change   `json:"change,omitempty"`
	Scan     *ScanRun  `json:"scan,omitempty"`
	AI       *AIStatus `json:"ai,omitempty"`
}
