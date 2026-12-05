package schema

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/duplicateguid/network-atlas/projects/network-atlas/internal/resources"
)

var (
	categories = setOf("network", "usb", "internal", "bluetooth", "service")
	statuses   = setOf("online", "advertised", "cached", "connected", "listening", "unknown")
	nodeFields = []string{
		"id", "category", "kind", "title", "subtitle", "status", "statusLabel",
		"address", "graphLabel", "description", "facts", "services", "addresses", "evidence",
	}
)

func Document() (map[string]any, error) {
	var document map[string]any
	if err := json.Unmarshal(resources.Schema, &document); err != nil {
		return nil, fmt.Errorf("decode packaged schema: %w", err)
	}
	return document, nil
}

func ValidateFile(path string) (map[string]any, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var snapshot any
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return nil, err
	}
	if err := Validate(snapshot); err != nil {
		return nil, err
	}
	return snapshot.(map[string]any), nil
}

func Validate(value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("encode snapshot for validation: %w", err)
	}
	var snapshot any
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		return fmt.Errorf("decode snapshot for validation: %w", err)
	}
	object, ok := snapshot.(map[string]any)
	if !ok {
		return fmt.Errorf("snapshot must be a JSON object")
	}
	required := []string{"schemaVersion", "snapshotId", "collectedAt", "generatedAt", "host", "status", "collectors", "warnings", "nodes"}
	if missing := missingFields(object, required); len(missing) > 0 {
		return fmt.Errorf("missing snapshot fields: %s", strings.Join(missing, ", "))
	}
	if object["schemaVersion"] != Version {
		return fmt.Errorf("unsupported schema version: %v", object["schemaVersion"])
	}
	if object["status"] != "complete" && object["status"] != "partial" {
		return fmt.Errorf("snapshot status must be complete or partial")
	}
	nodes, ok := object["nodes"].([]any)
	if !ok || len(nodes) == 0 {
		return fmt.Errorf("snapshot must contain at least one node")
	}
	identifiers := map[string]struct{}{}
	for index, value := range nodes {
		node, ok := value.(map[string]any)
		if !ok {
			return fmt.Errorf("node %d must be an object", index)
		}
		if missing := missingFields(node, nodeFields); len(missing) > 0 {
			return fmt.Errorf("node %d is missing: %s", index, strings.Join(missing, ", "))
		}
		category, _ := node["category"].(string)
		if _, ok := categories[category]; !ok {
			return fmt.Errorf("invalid node category: %v", node["category"])
		}
		status, _ := node["status"].(string)
		if _, ok := statuses[status]; !ok {
			return fmt.Errorf("invalid node status: %v", node["status"])
		}
		id, _ := node["id"].(string)
		if id == "" {
			return fmt.Errorf("node %d has an invalid id", index)
		}
		if _, exists := identifiers[id]; exists {
			return fmt.Errorf("duplicate node id: %s", id)
		}
		identifiers[id] = struct{}{}
		facts, ok := node["facts"].(map[string]any)
		if !ok {
			return fmt.Errorf("node %s facts must be string values", id)
		}
		for _, fact := range facts {
			if _, ok := fact.(string); !ok {
				return fmt.Errorf("node %s facts must be string values", id)
			}
		}
		if err := validateRecords(node["services"], []string{"name", "label", "source"}); err != nil {
			return fmt.Errorf("node %s has an invalid service", id)
		}
		if err := validateRecords(node["evidence"], []string{"collector", "sourceFile"}); err != nil {
			return fmt.Errorf("node %s has invalid evidence", id)
		}
	}
	return nil
}

func missingFields(object map[string]any, fields []string) []string {
	var missing []string
	for _, field := range fields {
		if _, exists := object[field]; !exists {
			missing = append(missing, field)
		}
	}
	sort.Strings(missing)
	return missing
}

func validateRecords(value any, required []string) error {
	records, ok := value.([]any)
	if !ok {
		return fmt.Errorf("not an array")
	}
	for _, value := range records {
		record, ok := value.(map[string]any)
		if !ok {
			return fmt.Errorf("not an object")
		}
		for _, field := range required {
			value, exists := record[field]
			text, valid := value.(string)
			if !exists || !valid || text == "" {
				return fmt.Errorf("missing or invalid field: %s", field)
			}
		}
	}
	return nil
}

func setOf(values ...string) map[string]struct{} {
	result := make(map[string]struct{}, len(values))
	for _, value := range values {
		result[value] = struct{}{}
	}
	return result
}
