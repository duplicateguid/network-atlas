package schema

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func validSnapshot() Snapshot {
	return Snapshot{
		SchemaVersion: Version,
		SnapshotID:    "test",
		CollectedAt:   "2026-01-01T00:00:00+00:00",
		GeneratedAt:   "2026-01-01T00:00:00+00:00",
		Host:          Host{Hostname: "test", Kernel: "Linux"},
		Status:        "complete",
		Collectors:    []CollectorStatus{},
		Warnings:      []Warning{},
		Nodes: []Node{{
			ID: "host", Category: "network", Kind: "host", Title: "test", Subtitle: "host",
			Status: "online", StatusLabel: "This host", Address: "192.168.1.2", GraphLabel: "test",
			Description: "test host", Facts: map[string]string{}, Services: []Service{},
			Addresses: Addresses{IPv4: []string{"192.168.1.2"}, IPv6: []string{}, MAC: []string{}},
			Evidence:  []Evidence{{Collector: "test", SourceFile: "test.txt"}},
		}},
	}
}

func TestDocument(t *testing.T) {
	document, err := Document()
	if err != nil {
		t.Fatal(err)
	}
	if document["title"] != "Network Atlas snapshot" {
		t.Fatalf("unexpected schema title: %v", document["title"])
	}
}

func TestValidateSnapshot(t *testing.T) {
	if err := Validate(validSnapshot()); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name  string
		value any
	}{
		{"not object", []any{}},
		{"missing fields", map[string]any{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := Validate(test.value); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestValidateRejectsInvalidNodes(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Snapshot)
	}{
		{"version", func(s *Snapshot) { s.SchemaVersion = "2.0.0" }},
		{"status", func(s *Snapshot) { s.Status = "invalid" }},
		{"nodes", func(s *Snapshot) { s.Nodes = []Node{} }},
		{"category", func(s *Snapshot) { s.Nodes[0].Category = "invalid" }},
		{"node status", func(s *Snapshot) { s.Nodes[0].Status = "invalid" }},
		{"id", func(s *Snapshot) { s.Nodes[0].ID = "" }},
		{"service", func(s *Snapshot) { s.Nodes[0].Services = []Service{{}} }},
		{"evidence", func(s *Snapshot) { s.Nodes[0].Evidence = []Evidence{{}} }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			snapshot := validSnapshot()
			test.mutate(&snapshot)
			if err := Validate(snapshot); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestValidateRejectsDuplicateIDsAndNonStringFacts(t *testing.T) {
	snapshot := validSnapshot()
	snapshot.Nodes = append(snapshot.Nodes, snapshot.Nodes[0])
	if err := Validate(snapshot); err == nil {
		t.Fatal("expected duplicate ID error")
	}
	var document map[string]any
	raw, _ := json.Marshal(validSnapshot())
	_ = json.Unmarshal(raw, &document)
	document["nodes"].([]any)[0].(map[string]any)["facts"] = map[string]any{"count": 1}
	if err := Validate(document); err == nil {
		t.Fatal("expected fact type error")
	}
}

func TestValidateFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "snapshot.json")
	data, _ := json.Marshal(validSnapshot())
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ValidateFile(path); err != nil {
		t.Fatal(err)
	}
	if _, err := ValidateFile(filepath.Join(t.TempDir(), "missing.json")); err == nil {
		t.Fatal("expected missing file error")
	}
}

func TestMalformedInputs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ValidateFile(path); err == nil {
		t.Fatal("expected JSON error")
	}
	for _, value := range []any{"not-array", []any{"not-object"}, []any{map[string]any{"name": 1}}} {
		if err := validateRecords(value, []string{"name"}); err == nil {
			t.Fatalf("expected invalid record error for %#v", value)
		}
	}
}
