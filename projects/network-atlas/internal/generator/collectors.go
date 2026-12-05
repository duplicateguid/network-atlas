package generator

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/duplicateguid/network-atlas/projects/network-atlas/internal/schema"
)

var exitStatusPattern = regexp.MustCompile(`Exit status: (\d+)`)

func collectorState(path string) (string, *int) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return "missing", nil
	}
	text := string(data)
	if strings.HasPrefix(text, "Unavailable command:") {
		return "unavailable", nil
	}
	match := exitStatusPattern.FindStringSubmatch(text)
	status := 0
	if len(match) == 2 {
		status, _ = strconv.Atoi(match[1])
	}
	if status == 124 {
		return "timeout", &status
	}
	if status == 0 {
		return "ok", &status
	}
	return "failed", &status
}

func collectors(run string) ([]schema.CollectorStatus, []schema.Warning) {
	paths, _ := filepath.Glob(filepath.Join(run, "*.txt"))
	sort.Strings(paths)
	names := map[string]struct{}{}
	for _, path := range paths {
		names[filepath.Base(path)] = struct{}{}
	}
	for _, required := range coreFiles {
		if _, exists := names[required]; !exists {
			paths = append(paths, filepath.Join(run, required))
		}
	}
	sort.Strings(paths)
	result := []schema.CollectorStatus{}
	warnings := []schema.Warning{}
	for _, path := range paths {
		name := filepath.Base(path)
		if name == "metadata.txt" || name == "collection-complete.txt" || name == "mdns-address-names.txt" {
			continue
		}
		state, exitCode := collectorState(path)
		stem := strings.TrimSuffix(name, filepath.Ext(name))
		result = append(result, schema.CollectorStatus{Name: stem, SourceFile: name, Status: state, ExitCode: exitCode})
		if state != "ok" {
			message := name + ": " + state
			if exitCode != nil {
				message += fmt.Sprintf(" (exit %d)", *exitCode)
			}
			warnings = append(warnings, schema.Warning{Collector: stem, Message: message})
		}
	}
	return result, warnings
}
