package generator

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/duplicateguid/network-atlas/projects/network-atlas/internal/schema"
)

var coreFiles = []string{
	"metadata.txt", "ip-addresses.txt", "ipv4-routes.txt", "ip-neighbors-after.txt",
	"local-sockets.txt", "usb-devices.txt", "pci-devices.txt",
}

var now = time.Now

func read(run, name string) string {
	data, err := os.ReadFile(filepath.Join(run, name))
	if err != nil {
		return ""
	}
	return strings.ToValidUTF8(string(data), "")
}

func timestamp() string { return now().Format(time.RFC3339) }

func evidence(collector, sourceFile string) schema.Evidence {
	return schema.Evidence{Collector: collector, SourceFile: sourceFile}
}

func advertisedService(name, label string, port *int, protocol, source string) schema.Service {
	return schema.Service{Name: name, Label: label, Protocol: protocol, Port: port, Scope: "unknown", Source: source}
}

func baseNode(id, category, kind, title, subtitle, status, statusLabel, address, description string, facts map[string]string, sources []schema.Evidence) schema.Node {
	return schema.Node{
		ID: id, Category: category, Kind: kind, Title: title, Subtitle: subtitle,
		Status: status, StatusLabel: statusLabel, Address: address, GraphLabel: graphLabel(title),
		Description: description, Facts: facts, Services: []schema.Service{},
		Addresses: schema.Addresses{IPv4: []string{}, IPv6: []string{}, MAC: []string{}}, Evidence: sources,
	}
}

func graphLabel(title string) string {
	runes := []rune(title)
	if len(runes) <= 20 {
		return title
	}
	return strings.TrimRight(string(runes[:19]), " \t\n\r") + "…"
}

func GenerateSnapshot(run string) (schema.Snapshot, error) {
	if _, err := os.Stat(filepath.Join(run, "collection-complete.txt")); err != nil {
		if os.IsNotExist(err) {
			return schema.Snapshot{}, fmt.Errorf("collection is incomplete: %s", run)
		}
		return schema.Snapshot{}, err
	}
	metadata := parseMetadata(read(run, "metadata.txt"))
	hostname := metadata["Hostname"]
	if hostname == "" {
		hostname, _ = os.Hostname()
	}
	primary := primaryIPPattern.FindStringSubmatch(read(run, "ipv4-routes.txt"))
	primaryIP := ""
	if len(primary) > 1 {
		primaryIP = primary[1]
	}
	network, host := networkNodes(run, primaryIP, hostname)
	nodes := append(network, usbNodes(run)...)
	nodes = append(nodes, pciNodes(run)...)
	nodes = append(nodes, socketNodes(run)...)
	if len(host.Services) > 0 {
		host.Facts["Advertised services"] = fmt.Sprintf("%d", len(host.Services))
	}
	collectorItems, warnings := collectors(run)
	status := "complete"
	if len(warnings) > 0 {
		status = "partial"
	}
	collectedAt := metadata["Collected"]
	if collectedAt == "" {
		collectedAt = timestamp()
	}
	snapshot := schema.Snapshot{
		SchemaVersion: schema.Version,
		SnapshotID:    filepath.Base(run),
		CollectedAt:   collectedAt,
		GeneratedAt:   timestamp(),
		Host:          schema.Host{Hostname: hostname, Kernel: metadata["Kernel"]},
		Status:        status,
		Collectors:    collectorItems,
		Warnings:      warnings,
		Nodes:         nodes,
	}
	if err := schema.Validate(snapshot); err != nil {
		return schema.Snapshot{}, err
	}
	return snapshot, nil
}

func Generate(run string, publish bool) (string, error) {
	snapshot, err := GenerateSnapshot(run)
	if err != nil {
		return "", err
	}
	destination := filepath.Join(run, "snapshot.json")
	if err := atomicJSON(destination, snapshot); err != nil {
		return "", err
	}
	if publish {
		if err := atomicJSON(filepath.Join(filepath.Dir(run), "latest.json"), snapshot); err != nil {
			return "", err
		}
	}
	return destination, nil
}

func atomicJSON(path string, value schema.Snapshot) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	temporary := path + ".tmp"
	file, err := os.Create(temporary)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(file)
	encoder.SetIndent("", "  ")
	encoder.SetEscapeHTML(false)
	encodeErr := encoder.Encode(value)
	closeErr := file.Close()
	if encodeErr != nil {
		return encodeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(temporary, path)
}

func LatestRun(outputRoot string) (string, error) {
	entries, err := os.ReadDir(outputRoot)
	if err != nil {
		return "", err
	}
	var runs []string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		path := filepath.Join(outputRoot, entry.Name())
		if _, err := os.Stat(filepath.Join(path, "collection-complete.txt")); err == nil {
			runs = append(runs, path)
		}
	}
	if len(runs) == 0 {
		return "", fmt.Errorf("no complete collections found in %s", outputRoot)
	}
	sort.Strings(runs)
	return runs[len(runs)-1], nil
}
