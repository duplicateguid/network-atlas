package schema

const Version = "1.0.0"

type Snapshot struct {
	SchemaVersion string            `json:"schemaVersion"`
	SnapshotID    string            `json:"snapshotId"`
	CollectedAt   string            `json:"collectedAt"`
	GeneratedAt   string            `json:"generatedAt"`
	Host          Host              `json:"host"`
	Status        string            `json:"status"`
	Collectors    []CollectorStatus `json:"collectors"`
	Warnings      []Warning         `json:"warnings"`
	Nodes         []Node            `json:"nodes"`
}

type Host struct {
	Hostname string `json:"hostname"`
	Kernel   string `json:"kernel"`
}

type CollectorStatus struct {
	Name       string `json:"name"`
	SourceFile string `json:"sourceFile"`
	Status     string `json:"status"`
	ExitCode   *int   `json:"exitCode"`
}

type Warning struct {
	Collector string `json:"collector"`
	Message   string `json:"message"`
}

type Node struct {
	ID          string            `json:"id"`
	Category    string            `json:"category"`
	Kind        string            `json:"kind"`
	Title       string            `json:"title"`
	Subtitle    string            `json:"subtitle"`
	Status      string            `json:"status"`
	StatusLabel string            `json:"statusLabel"`
	Address     string            `json:"address"`
	GraphLabel  string            `json:"graphLabel"`
	Description string            `json:"description"`
	Facts       map[string]string `json:"facts"`
	Services    []Service         `json:"services"`
	Addresses   Addresses         `json:"addresses"`
	Evidence    []Evidence        `json:"evidence"`
}

type Service struct {
	Name     string `json:"name"`
	Label    string `json:"label"`
	Protocol string `json:"protocol"`
	Port     *int   `json:"port"`
	Scope    string `json:"scope"`
	Source   string `json:"source"`
}

type Addresses struct {
	IPv4 []string `json:"ipv4"`
	IPv6 []string `json:"ipv6"`
	MAC  []string `json:"mac"`
}

type Evidence struct {
	Collector  string `json:"collector"`
	SourceFile string `json:"sourceFile"`
}
