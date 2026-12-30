package model

import "time"

// Level says how much a fact can be trusted. See LevelPrecedence.
type Level string

// The levels of a fact.
const (
	LevelYours     Level = "yours"     // the user said so
	LevelStated    Level = "stated"    // the device said so
	LevelDerived   Level = "derived"   // a rule or lookup worked it out
	LevelSuggested Level = "suggested" // a model proposed it
)

// LevelPrecedence lists the levels, strongest first. Between two facts for one
// field the stronger level wins, within a level the source earlier in
// SourcePrecedence, for one source the later ObservedAt, and at equal times the
// lower port. Suggested facts never fill a resolved field of Device; they are
// only offered.
var LevelPrecedence = []Level{LevelYours, LevelStated, LevelDerived, LevelSuggested}

// SourcePrecedence lists the sources, strongest first, to choose between facts
// of one level. A source not listed ranks last.
var SourcePrecedence = []string{
	SourceUser,
	SourceMDNS, SourceUPnP, SourceNetBIOS, SourceLLMNR, SourceDNS, SourceBanner,
	SourceMetadata, SourceIP, SourceSockets, SourceBluetooth, SourceUSB, SourcePCI,
	SourceNeighbour, SourceNmap,
	SourceRules, SourceMACPrefix,
	SourceAI,
}

// Field names what a fact is about.
type Field string

// The fields a fact can describe. FieldName to FieldNote also have a resolved
// field on Device.
const (
	FieldName     Field = "name"
	FieldType     Field = "type" // value is a DeviceType
	FieldModel    Field = "model"
	FieldVendor   Field = "vendor"
	FieldHostname Field = "hostname"
	FieldTags     Field = "tags" // value is a comma separated list
	FieldNote     Field = "note"

	FieldPrivateMAC Field = "private-mac" // value is "true" or "false"
	FieldUPnPType   Field = "upnp-type"
	FieldSSHBanner  Field = "ssh-banner"
	FieldHTTPTitle  Field = "http-title"
	FieldHTTPServer Field = "http-server"
	FieldTLSSubject Field = "tls-subject"
	FieldLatency    Field = "latency"
	FieldDNS        Field = "dns-servers" // of this machine, joined with " · "
	FieldNeighbour  Field = "neighbour-state"
)

// The sources that facts, services, sightings, observations and evidence name.
const (
	SourceUser      = "you"
	SourceRules     = "rules"
	SourceAI        = "ai"
	SourceMetadata  = "metadata"
	SourceIP        = "ip"
	SourceNeighbour = "neighbour"
	SourceNmap      = "nmap"
	SourceMDNS      = "mdns"
	SourceMACPrefix = "mac-prefix"
	SourceNetBIOS   = "netbios"
	SourceLLMNR     = "llmnr"
	SourceDNS       = "dns"
	SourceUPnP      = "upnp"
	SourceBanner    = "banner"
	SourceSockets   = "ss"
	SourceUSB       = "lsusb"
	SourcePCI       = "lspci"
	SourceBluetooth = "bluetooth"
)

// Fact is one thing known about a device, with where it came from. A device
// has at most one fact for each combination of field, source, level and port.
type Fact struct {
	// ID is assigned by the Store and stays the same while the combination of
	// field, source, level and port does. A suggested fact also gets a new ID
	// when its value changes, so that accepting an ID can only store the value
	// that the user saw.
	ID         string    `json:"id,omitempty"`
	Field      Field     `json:"field"`
	Value      string    `json:"value"`
	Source     string    `json:"source"`
	Level      Level     `json:"level"`
	ObservedAt time.Time `json:"observedAt,omitzero"`
	// Port is set when the fact is about one port, such as a banner.
	Port int `json:"port,omitempty"`
	// Detail says how the source knows, such as "mDNS TXT record fn".
	Detail string `json:"detail,omitempty"`
	// Suggestion is set only on facts at LevelSuggested.
	Suggestion *Suggestion `json:"suggestion,omitempty"`
}

// Suggestion is what is recorded about a fact that a model proposed.
type Suggestion struct {
	CLI          string     `json:"cli"`
	Model        string     `json:"model"`
	Confidence   Confidence `json:"confidence"`
	Rationale    string     `json:"rationale"`
	EvidenceHash string     `json:"evidenceHash"`
}

// DeviceType is what a device is. Rules and the user may use other values than
// the constants. An empty value or TypeUnknown means unidentified.
type DeviceType string

// The well-known device types.
const (
	TypeUnknown    DeviceType = "unknown"
	TypeRouter     DeviceType = "router"
	TypeComputer   DeviceType = "computer"
	TypeDisplay    DeviceType = "display"
	TypeSpeaker    DeviceType = "speaker"
	TypeTV         DeviceType = "tv"
	TypePrinter    DeviceType = "printer"
	TypeNAS        DeviceType = "nas"
	TypePhone      DeviceType = "phone"
	TypePeripheral DeviceType = "peripheral"
)

// State says whether a device is still on the network.
type State string

// The states of a device.
const (
	StateOnline State = "online"
	StateAway   State = "away" // it missed AwayAfterSweeps sweeps
)

// Reach says how a device was last noticed.
type Reach string

// The ways a device is noticed.
const (
	ReachAnswered   Reach = "answered"   // it replied to a sweep or probe
	ReachAdvertised Reach = "advertised" // it announced itself
	ReachCached     Reach = "cached"     // only a neighbour table entry, which does not show it is present
	ReachLost       Reach = "lost"       // the neighbour table dropped or failed it
)

const (
	// AwayAfterSweeps is the number of sweeps a device misses before it is away.
	AwayAfterSweeps = 2
	// NewWindow is how long after FirstSeen a device that the user has not
	// marked as known counts as new.
	NewWindow = 24 * time.Hour
)

// Device is one thing on the network, keyed by its MAC address.
//
// Name, Type, Model, Vendor, Hostname, Tags and Note are resolved from Facts by
// LevelPrecedence. The Store fills them, Known and Enrichment when it reads a
// device, and ignores them in Apply.
type Device struct {
	// ID is assigned by whoever builds the Update (internal/identity) before
	// Apply. It is random, not derived from the MAC.
	ID  string `json:"id"`
	MAC string `json:"mac,omitempty"`
	// PrivateMAC marks a locally administered address, which may change.
	PrivateMAC bool `json:"privateMac"`
	// ThisMachine marks the one device that every observation of this machine
	// folds into. Its MAC is that of the primary interface, Host.Interface.
	ThisMachine bool `json:"thisMachine"`
	Gateway     bool `json:"gateway"`

	// Name may be empty. Show the hostname, then the current address, instead.
	Name     string     `json:"name,omitempty"`
	Type     DeviceType `json:"type,omitempty"`
	Model    string     `json:"model,omitempty"`
	Vendor   string     `json:"vendor,omitempty"`
	Hostname string     `json:"hostname,omitempty"`
	Tags     []string   `json:"tags"`
	Note     string     `json:"note,omitempty"`
	// Known is set by the user to stop a device counting as new.
	Known bool `json:"known"`

	State     State     `json:"state"`
	Reach     Reach     `json:"reach"`
	FirstSeen time.Time `json:"firstSeen"`
	LastSeen  time.Time `json:"lastSeen"`
	// LastSeenBy names the sources that noticed it most recently.
	LastSeenBy []string `json:"lastSeenBy"`

	Addresses []Address `json:"addresses"`
	Services  []Service `json:"services"`
	Facts     []Fact    `json:"facts"`
	// Peripherals is the local hardware of this machine; empty for others.
	Peripherals []Peripheral `json:"peripherals,omitempty"`

	Enrichment EnrichmentStatus `json:"enrichment,omitempty"`

	// MissedSweeps and EvidenceHash are stored and not sent to clients.
	MissedSweeps int `json:"-"`
	// EvidenceHash is a hash over the distinct Service.Name values, without
	// those from SourceSockets (they are not sent), and the
	// field, port and value of the stated and derived facts for FieldName,
	// FieldHostname, FieldVendor, FieldModel, FieldPrivateMAC, FieldUPnPType,
	// FieldSSHBanner, FieldHTTPTitle, FieldHTTPServer and FieldTLSSubject,
	// each sorted. Nothing else is hashed: not FieldLatency, FieldNeighbour,
	// any time, or the yours and suggested facts.
	EvidenceHash string `json:"-"`
}

// Family is the version of an IP address.
type Family string

// The address families.
const (
	FamilyIPv4 Family = "ipv4"
	FamilyIPv6 Family = "ipv6"
)

// Address is an IP address a device holds or has held.
type Address struct {
	IP        string    `json:"ip"`
	Family    Family    `json:"family"`
	Interface string    `json:"interface,omitempty"`
	Current   bool      `json:"current"`
	FirstSeen time.Time `json:"firstSeen,omitzero"`
	LastSeen  time.Time `json:"lastSeen,omitzero"`
}

// Exposure says who can reach a service.
type Exposure string

// The exposures of a service.
const (
	ExposureLoopback Exposure = "loopback"
	ExposureNetwork  Exposure = "network"
	ExposureUnknown  Exposure = "unknown"
)

// Service is something a device offers. Name, Protocol and Port identify it
// within a device.
type Service struct {
	// Name is the machine name, such as "_googlecast._tcp" or a process name.
	Name string `json:"name"`
	// Instance is the name an mDNS announcement gave itself. Label is what to
	// show, filled by a Classifier.
	Instance string `json:"instance,omitempty"`
	// Label falls back to Name when no rule gives a better one.
	Label    string `json:"label"`
	Protocol string `json:"protocol,omitempty"` // "tcp" or "udp"
	Port     int    `json:"port,omitempty"`     // zero when there is none
	Source   string `json:"source"`
	// Exposure, Binds and Process are known for this machine's sockets.
	Exposure  Exposure  `json:"exposure"`
	Binds     []string  `json:"binds,omitempty"`
	Process   string    `json:"process,omitempty"`
	FirstSeen time.Time `json:"firstSeen,omitzero"`
	LastSeen  time.Time `json:"lastSeen,omitzero"`
}

// PeripheralCategory groups local hardware, as snapshot schema 1.x does.
type PeripheralCategory string

// The categories of local hardware.
const (
	PeripheralUSB       PeripheralCategory = "usb"
	PeripheralInternal  PeripheralCategory = "internal"
	PeripheralBluetooth PeripheralCategory = "bluetooth"
)

// Peripheral is a piece of hardware attached to this machine. It is kept for
// the snapshot export and is not a network device.
type Peripheral struct {
	ID       string             `json:"id"`
	Category PeripheralCategory `json:"category"`
	Kind     string             `json:"kind"`
	Name     string             `json:"name"`
	Subtitle string             `json:"subtitle,omitempty"`
	Location string             `json:"location,omitempty"`
	// Facts are display pairs, such as "USB ID".
	Facts  map[string]string `json:"facts,omitempty"`
	Source string            `json:"source"`
	// SourceFile may be empty; the snapshot export then substitutes one.
	SourceFile string `json:"sourceFile,omitempty"`
}

// Evidence is the raw text behind what is known about a device. The Store keeps
// the latest for each device and source. It never holds metadata.txt, which
// contains the local username.
type Evidence struct {
	Source string `json:"source"`
	// SourceFile may be empty; the snapshot export then substitutes one.
	SourceFile string    `json:"sourceFile,omitempty"`
	Tier       Tier      `json:"tier"`
	ObservedAt time.Time `json:"observedAt"`
	Text       string    `json:"text"`
}

// Sighting records that a source noticed a device at a time. A device has at
// most one for each At, Tier, Source and Address, so that importing a run again
// adds none.
type Sighting struct {
	DeviceID string    `json:"deviceId"`
	At       time.Time `json:"at"`
	Tier     Tier      `json:"tier"`
	Source   string    `json:"source"`
	Address  string    `json:"address,omitempty"`
	Reach    Reach     `json:"reach"`
}

// Host describes the machine Network Atlas runs on.
type Host struct {
	Hostname  string `json:"hostname"`
	Kernel    string `json:"kernel"`
	Interface string `json:"interface"`
}
