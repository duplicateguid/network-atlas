package resources

import (
	"embed"
	"io/fs"
)

//go:embed network-snapshot.schema.json
var Schema []byte

//go:embed ui
var ui embed.FS

// UI returns the files of the dashboard, with index.html at the root.
func UI() fs.FS {
	files, _ := fs.Sub(ui, "ui") // fails only for an invalid name
	return files
}
