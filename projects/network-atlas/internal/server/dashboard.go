package server

import (
	"io/fs"
	"path"
	"strings"

	"udit.ca/network-atlas/internal/resources"
)

const (
	dashboardPrefix = "/ui/"
	dashboardIndex  = "index.html"
)

// dashboardTypes are the only kinds of file served from the dashboard. They are
// listed here because the types Go looks up depend on the machine.
var dashboardTypes = map[string]string{
	".html":  "text/html; charset=utf-8",
	".css":   "text/css; charset=utf-8",
	".js":    "text/javascript; charset=utf-8",
	".svg":   "image/svg+xml",
	".woff2": "font/woff2",
	".txt":   "text/plain; charset=utf-8",
}

// dashboardFile returns the embedded dashboard file for a request path and its
// content type. /network-map.html is the address of the page before the
// dashboard; it is kept for bookmarks and the URL that the commands print.
func dashboardFile(requestPath string) ([]byte, string, bool) {
	name := dashboardIndex
	switch requestPath {
	case "/", "/network-map.html":
	default:
		var found bool
		if name, found = strings.CutPrefix(requestPath, dashboardPrefix); !found {
			return nil, "", false
		}
	}
	contentType, known := dashboardTypes[path.Ext(name)]
	if !known {
		return nil, "", false
	}
	content, err := fs.ReadFile(resources.UI(), name)
	if err != nil {
		return nil, "", false
	}
	return content, contentType, true
}
