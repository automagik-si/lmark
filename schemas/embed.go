// Package schemas embeds the JSON Schemas of lmark records, so the validator works wherever the binary runs.
package schemas

import _ "embed"

// Measurements1 is schemas/measurements-1.schema.json (RFC-0002 section 2).
//
//go:embed measurements-1.schema.json
var Measurements1 []byte

// ExperimentPlan1 is the RFC-0009 experiment plan and ledger schema.
//
//go:embed experiment-plan-1.schema.json
var ExperimentPlan1 []byte

// StabilitySeries1 is the RFC-0010 stability series schema.
//
//go:embed stability-series-1.schema.json
var StabilitySeries1 []byte
