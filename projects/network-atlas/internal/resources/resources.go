package resources

import _ "embed"

//go:embed network-snapshot.schema.json
var Schema []byte

//go:embed network-map.html
var NetworkMap []byte
