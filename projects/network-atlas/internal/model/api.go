package model

import "time"

// The shapes of the API. testdata/api-fixture.json holds an example of each.

// NetworkStatus is the header every view shows.
type NetworkStatus struct {
	// GeneratedAt is the server's time, to count "2 minutes ago" from.
	GeneratedAt time.Time `json:"generatedAt"`
	Host        Host      `json:"host"`
	Subnets     []string  `json:"subnets"` // the approved ones
	LastSweepAt time.Time `json:"lastSweepAt,omitzero"`
	NextSweepAt time.Time `json:"nextSweepAt,omitzero"`
	Current     *ScanRun  `json:"current,omitempty"` // the running scan
	// RecentChanges counts the changes feed over the last 24 hours.
	RecentChanges int `json:"recentChanges"`
}

// Presence is when a device was seen, in equal blocks of time. Blocks start at
// multiples of their length counted from midnight UTC, and the last one holds
// GeneratedAt. OnlineSeries is aligned the same way.
type Presence struct {
	Start      time.Time `json:"start"`
	BlockHours int       `json:"blockHours"`
	Blocks     string    `json:"blocks"` // oldest first, "1" seen, "0" not
	// Percent is the share of "1" among the blocks that end after FirstSeen,
	// rounded to the nearest whole number.
	Percent int `json:"percent"`
}

// DeviceView is a device with what is worked out when it is served. In the
// list, Presence covers 7 days; for one device, 30. Both use 6-hour blocks.
type DeviceView struct {
	Device
	New      bool     `json:"new"` // see NewWindow
	Presence Presence `json:"presence"`
}

// Counts summarises the device list.
type Counts struct {
	Total        int `json:"total"`
	Online       int `json:"online"`
	New          int `json:"new"`
	Unidentified int `json:"unidentified"`
	Away         int `json:"away"` // away and seen within 7 days
}

// DevicesResponse answers GET /api/devices.
type DevicesResponse struct {
	Network NetworkStatus `json:"network"`
	Counts  Counts        `json:"counts"`
	AI      AIStatus      `json:"ai"`
	Devices []DeviceView  `json:"devices"`
}

// DeviceResponse answers GET /api/devices/{id}, and PATCH and the suggestion
// route return it too.
type DeviceResponse struct {
	Network  NetworkStatus `json:"network"`
	Device   DeviceView    `json:"device"`
	Evidence []Evidence    `json:"evidence"`
	History  []Change      `json:"history"` // newest first, at most 200
}

// ChangeRange is the period GET /api/changes covers, as its range parameter.
type ChangeRange string

// The ranges of the changes view.
const (
	RangeDay   ChangeRange = "24h" // the default
	RangeWeek  ChangeRange = "7d"
	RangeMonth ChangeRange = "30d"
)

// Comparison counts the sweeps across a range. A change, whether a sweep or a
// listener found it, belongs to the first sweep that finishes at or after it,
// and SweepsWithChanges counts the sweeps that have one.
type Comparison struct {
	From              time.Time `json:"from"`
	To                time.Time `json:"to"`
	Sweeps            int       `json:"sweeps"`
	SweepsWithChanges int       `json:"sweepsWithChanges"`
	Changes           int       `json:"changes"`
}

// OnlineSeries is the peak number of devices online in each block of time.
type OnlineSeries struct {
	Start      time.Time `json:"start"`
	BlockHours int       `json:"blockHours"`
	Counts     []int     `json:"counts"` // oldest first
}

// AttentionReason says why a device needs a look.
type AttentionReason string

// The reasons a device needs a look.
const (
	AttentionNewUnidentified AttentionReason = "new-unidentified"
	AttentionPrivateMAC      AttentionReason = "private-mac"
)

// Attention is a device that needs a look.
type Attention struct {
	DeviceID   string          `json:"deviceId"`
	DeviceName string          `json:"deviceName"`
	Reason     AttentionReason `json:"reason"`
}

// ChangesResponse answers GET /api/changes. Online always covers 7 days.
type ChangesResponse struct {
	Network    NetworkStatus `json:"network"`
	Range      ChangeRange   `json:"range"`
	Comparison Comparison    `json:"comparison"`
	Online     OnlineSeries  `json:"online"`
	Attention  []Attention   `json:"attention"`
	Changes    []Change      `json:"changes"` // newest first
}

// StorageStats is the size of what is kept.
type StorageStats struct {
	DatabaseBytes int64 `json:"databaseBytes"`
	Devices       int   `json:"devices"`
	Sightings     int   `json:"sightings"`
	Changes       int   `json:"changes"`
	// RawCaptureBytes is added by the server; the Store leaves it zero.
	RawCaptureBytes int64 `json:"rawCaptureBytes"`
}

// ScansResponse answers GET /api/scans.
type ScansResponse struct {
	Network NetworkStatus `json:"network"`
	Tiers   []TierStatus  `json:"tiers"` // listen, sweep, inventory
	Runs    []ScanRun     `json:"runs"`  // newest first
	Subnets []Subnet      `json:"subnets"`
	Storage StorageStats  `json:"storage"`
	AI      AIStatus      `json:"ai"`
}

// CollectorsResponse answers GET /api/collectors.
type CollectorsResponse struct {
	Collectors []CollectorState `json:"collectors"`
}

// ErrorResponse is the body of a failed /api request.
type ErrorResponse struct {
	Error string `json:"error"`
}
