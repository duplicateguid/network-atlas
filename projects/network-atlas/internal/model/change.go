package model

import "time"

// ChangeKind is what happened to a device.
type ChangeKind string

// The kinds of change.
const (
	ChangeJoined         ChangeKind = "joined"
	ChangeWentAway       ChangeKind = "went-away"
	ChangeCameBack       ChangeKind = "came-back"
	ChangeAddressChanged ChangeKind = "address-changed"
	ChangeServiceAdded   ChangeKind = "service-added"
	ChangeServiceRemoved ChangeKind = "service-removed"
	// ChangeServiceExposure is a service of this machine that moved between
	// loopback and the network. From and To hold the bind addresses.
	ChangeServiceExposure ChangeKind = "service-exposure"
	// ChangeEdited is an edit by the user. It belongs to a device's history and
	// is left out of the changes feed.
	ChangeEdited ChangeKind = "edited"
)

// Change is one entry of the history. Changes are kept for good.
type Change struct {
	ID       string     `json:"id,omitempty"` // assigned by the Store
	At       time.Time  `json:"at"`
	Kind     ChangeKind `json:"kind"`
	DeviceID string     `json:"deviceId"`
	// DeviceName is the device's current display name, or the one recorded with
	// the change if the device has been forgotten.
	DeviceName  string `json:"deviceName"`
	ThisMachine bool   `json:"thisMachine"`
	// Vendor is the device's vendor, when known, filled like DeviceName.
	Vendor  string `json:"vendor,omitempty"`
	Address string `json:"address,omitempty"`
	// SeenBy names the sources that showed a device joining.
	SeenBy []string `json:"seenBy,omitempty"`
	// Field is what an edit changed.
	Field Field  `json:"field,omitempty"`
	From  string `json:"from,omitempty"`
	To    string `json:"to,omitempty"`
	// Service is set on the service kinds.
	Service *Service `json:"service,omitempty"`
	// AwaySeconds is how long a device that came back had been away.
	AwaySeconds int64 `json:"awaySeconds,omitempty"`
}
