package tuning

import (
	"bytes"
	"encoding/json"
	"maps"
	"strings"

	"automagik.si/lmark/internal/verdict"
)

func intervention(r verdict.Record, field string) (block, name string, effective any) {
	harness, serving := r.ConfigBlocks()
	block, name, qualified := strings.Cut(field, ".")
	if !qualified {
		name = block
		block = "serving"
		if _, exists := harness[name]; exists {
			block = "harness"
		}
	}
	values := serving
	if block == "harness" {
		values = harness
	}
	value, known := values[name]
	if known {
		return block, name, value
	}
	// A new knob may be pinned through a sealed run label before measurements/1 gains a field.
	if label, ok := r.Run.Labels["tuning."+field]; ok {
		dec := json.NewDecoder(bytes.NewBufferString(label))
		dec.UseNumber()
		if json.Valid([]byte(label)) && dec.Decode(&value) == nil {
			return block, name, value
		}
		return block, name, label
	}
	return block, name, nil
}

func controlledInputs(r verdict.Record, block, field string, acrossArms bool) map[string]any {
	harness, serving := r.ConfigBlocks()
	delete(harness, "argv")
	delete(harness, "profile_files")
	if acrossArms && block == "harness" {
		delete(harness, field)
	}
	if acrossArms && block == "serving" {
		delete(serving, field)
		// Serving launch provenance can change when reconfiguring a knob.
		delete(serving, "launch_argv")
		delete(serving, "launch_script_sha256")
		if field == "checkpoint" {
			delete(serving, "checkpoint_sha256")
		}
		if field == "kv_cache_bytes" {
			delete(serving, "kv_cache_tokens")
		}
		if field == "relay" {
			endpoint := maps.Clone(verdict.Object(serving["models_endpoint"]))
			delete(endpoint, "url")
			serving["models_endpoint"] = endpoint
		}
	}
	out := r.Controls()
	out["model"] = verdict.Object(r.Data["run"])["model"]
	out["harness"] = harness
	out["serving"] = serving
	out["prompt_sha256"] = verdict.Object(r.Data["prompt"])["source_sha256"]
	return out
}
