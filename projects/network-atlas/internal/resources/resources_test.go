package resources

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const (
	indexFile = "index.html"
	// The first Node.js version that loads ES modules from .js files without a
	// package.json.
	minimumNodeMajor = 22
	minimumNodeMinor = 7
	maxLines         = 500
)

func uiFiles(t *testing.T) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := fs.WalkDir(UI(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		content, err := fs.ReadFile(UI(), name)
		files[name] = string(content)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func isText(name string) bool {
	switch path.Ext(name) {
	case ".html", ".css", ".js":
		return true
	}
	return false
}

func TestDashboardIsComplete(t *testing.T) {
	files := uiFiles(t)
	for _, name := range []string{indexFile, "console.css", "shell.js", "fonts/OFL-Oxanium.txt", "fonts/OFL-ShareTechMono.txt"} {
		if files[name] == "" {
			t.Errorf("%s is not embedded", name)
		}
	}
	absolute := regexp.MustCompile(`["(]/ui/([^")]+)[")]`)
	relative := regexp.MustCompile(`(?:from |import\()'(\.[^']+)'`)
	for name, content := range files {
		if !isText(name) {
			continue
		}
		for _, match := range absolute.FindAllStringSubmatch(content, -1) {
			if _, found := files[match[1]]; !found {
				t.Errorf("%s refers to /ui/%s, which is not embedded", name, match[1])
			}
		}
		for _, match := range relative.FindAllStringSubmatch(content, -1) {
			if _, found := files[path.Join(path.Dir(name), match[1])]; !found {
				t.Errorf("%s imports %s, which is not embedded", name, match[1])
			}
		}
	}
}

// Devices choose their names and banners, so no text may become markup, and the
// content security policy allows neither inline code or style nor other hosts.
func TestDashboardKeepsToThePolicy(t *testing.T) {
	forbidden := map[string]*regexp.Regexp{
		"markup from a string": regexp.MustCompile(`innerHTML|outerHTML|insertAdjacentHTML|document\.write|DOMParser|createContextualFragment|srcdoc`),
		"code from a string":   regexp.MustCompile(`\beval\(|new Function|javascript:`),
		"another host":         regexp.MustCompile(`(?:src|href|url|from|import|fetch)\s*[=(]?\s*["'(]?(?:https?:)?//`),
	}
	inline := regexp.MustCompile(`(?i)<style|\sstyle=|\son[a-z]+=|<script(?:\s[^>]*)?>[^<]`)
	for name, content := range uiFiles(t) {
		if !isText(name) {
			continue
		}
		for what, pattern := range forbidden {
			if found := pattern.FindString(content); found != "" {
				t.Errorf("%s has %s: %q", name, what, found)
			}
		}
		if path.Ext(name) == ".html" && inline.MatchString(content) {
			t.Errorf("%s has inline code or style: %q", name, inline.FindString(content))
		}
		if lines := strings.Count(content, "\n"); lines > maxLines {
			t.Errorf("%s has %d lines, more than %d", name, lines, maxLines)
		}
	}
}

// loadsModules reports whether a Node.js version, as "22.7.0", can run the tests.
func loadsModules(version string) bool {
	var major, minor int
	if _, err := fmt.Sscanf(version, "%d.%d", &major, &minor); err != nil {
		return false
	}
	return major > minimumNodeMajor || major == minimumNodeMajor && minor >= minimumNodeMinor
}

func TestLoadsModules(t *testing.T) {
	for version, want := range map[string]bool{
		"22.7.0": true, "22.12.1": true, "26.0.0": true,
		"22.6.0": false, "20.19.0": false, "": false, "nonsense": false,
	} {
		if got := loadsModules(version); got != want {
			t.Errorf("loadsModules(%q) = %v, want %v", version, got, want)
		}
	}
}

// TestDashboardModules runs the JavaScript tests in uitest. Building and testing
// Network Atlas must not need Node.js, so they are skipped where it is missing.
func TestDashboardModules(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	version, err := exec.Command(node, "-p", "process.versions.node").Output()
	if err != nil || !loadsModules(string(version)) {
		t.Skipf("node %d.%d or later is needed", minimumNodeMajor, minimumNodeMinor)
	}
	tests, err := filepath.Glob("uitest/*.test.js")
	if err != nil || len(tests) == 0 {
		t.Fatalf("no tests found: %v", err)
	}
	// Reading them here makes go test run again when only they change.
	for _, name := range append([]string{"uitest/helpers.js", "uitest/dom.js", "../model/testdata/api-fixture.json"}, tests...) {
		if _, err := os.ReadFile(name); err != nil {
			t.Fatal(err)
		}
	}
	output, err := exec.Command(node, append([]string{"--test"}, tests...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
}
