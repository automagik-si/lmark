// Package schemas embeds the JSON Schemas of lmark records, so the validator works wherever the binary runs.
package schemas

import _ "embed"

// Measurements1 is schemas/measurements-1.schema.json (RFC-0002 section 2).
//
//go:embed measurements-1.schema.json
var Measurements1 []byte
