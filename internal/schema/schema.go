// Package schema builds schemas/measurements-1.schema.json (RFC-0002 section 2) from one Go definition.
//
// Rules it applies everywhere: JSON Schema draft 2020-12; `additionalProperties: false` on every object; every
// leaf nullable except ids, keys and the labels a record must carry (null rule: an unmeasured value is null and has
// a `missing` entry, which `lmark validate` checks). Maps with free keys use `patternProperties` and still set
// `additionalProperties: false`.
//
// Regenerate the committed file with `bin/lmark schema > schemas/measurements-1.schema.json`; a test fails when
// the two differ.
package schema

import (
	"bytes"
	"encoding/json"
	"sort"

	"automagik.si/lmark/internal/gate"
)

type M = map[string]any

const (
	shaPattern = "^[0-9a-f]{64}$"
	keyPattern = "^sha256:[0-9a-f]{64}$"
)

// Roles are the 12 omp model roles (RFC-0002 harness block).
var Roles = []string{"default", "smol", "slow", "plan", "commit", "tiny", "memory", "task", "advisor", "widget",
	"vision", "judge"}

// Switches are the harness switches read back from the effective config (RFC-0002 harness block).
var Switches = []string{"offline", "spotlight", "judge_restricted", "web_search", "otlp_export", "skills",
	"context_files", "extensions", "rules", "title", "advisor", "prewalk", "lsp", "mcp"}

// EndStates are the six end states of RFC-0003 section 7.
var EndStates = []string{"done", "blocked", "error", "exited", "stalled", "infra-fail"}

// TelemetryKeys are the top-level fields of the telemetry block (RFC-0006 sections 2-7).
var TelemetryKeys = []string{"wall_split_s", "busy_s", "split_version", "tokens", "cache_hit_rate", "requests",
	"turns", "peak_context_tokens", "compactions", "subagents", "preemptions", "kv_peak_fraction",
	"engine_restarts", "oom_events", "relay_drops", "energy", "exclusive", "sources", "cross_checks"}

func n(t string, kv ...any) M {
	o := M{"type": []any{t, "null"}}
	for i := 0; i+1 < len(kv); i += 2 {
		o[kv[i].(string)] = kv[i+1]
	}
	return o
}

func ts() M { return M{"type": []any{"string", "null"}, "format": "date-time"} }

func enum(vals []string, nullable bool) M {
	e := make([]any, 0, len(vals)+1)
	for _, v := range vals {
		e = append(e, v)
	}
	if nullable {
		e = append(e, nil)
	}
	return M{"enum": e}
}

func obj(props M, nullable bool, desc string) M {
	req := make([]string, 0, len(props))
	for k := range props {
		req = append(req, k)
	}
	sort.Strings(req)
	var t any = "object"
	if nullable {
		t = []any{"object", "null"}
	}
	o := M{"type": t, "additionalProperties": false, "properties": props, "required": req}
	if desc != "" {
		o["description"] = desc
	}
	return o
}

func arr(items M, nullable bool, desc string) M {
	var t any = "array"
	if nullable {
		t = []any{"array", "null"}
	}
	a := M{"type": t, "items": items}
	if desc != "" {
		a["description"] = desc
	}
	return a
}

func pmap(value M, pattern string, nullable bool, desc string) M {
	var t any = "object"
	if nullable {
		t = []any{"object", "null"}
	}
	o := M{"type": t, "patternProperties": M{pattern: value}, "additionalProperties": false}
	if desc != "" {
		o["description"] = desc
	}
	return o
}

func str() M { return M{"type": "string"} }

func with(m M, kv ...any) M {
	out := M{}
	for k, v := range m {
		out[k] = v
	}
	for i := 0; i+1 < len(kv); i += 2 {
		out[kv[i].(string)] = kv[i+1]
	}
	return out
}

func tokens() M {
	o := M{}
	for _, k := range []string{"input", "cache_read", "cache_write", "output", "reasoning"} {
		o[k] = n("integer", "minimum", 0)
	}
	return o
}

func merge(ms ...M) M {
	out := M{}
	for _, m := range ms {
		for k, v := range m {
			out[k] = v
		}
	}
	return out
}

// Build returns the measurements/1 schema as a generic JSON value.
func Build() M {
	outputIdentical := func(m M) M { return with(m, "$comment", "output-identical (RFC-0002 section 4)") }

	versions := obj(M{
		"spec":          M{"type": "string", "pattern": `^lmark/\d+\.\d+(\.\d+)?$`},
		"record_schema": M{"const": "measurements/1"},
		"task":          str(),
		"task_version":  M{"type": "string", "pattern": keyPattern},
		"runner_commit": n("string", "description", "git commit of the lmark repo the runner was built from"),
		"runner_dirty": n("boolean", "description",
			"true when the runner's tree had uncommitted changes or untracked files"),
		"runner_binary_sha256": n("string", "pattern", shaPattern, "description",
			"sha256 of the lmark binary that ran prepare, run and record (it is also the binary mounted in the jail)"),
	}, false, "")

	run := obj(M{
		"id":          M{"type": "string", "pattern": `^[^/]+/[^/]+/[1-9][0-9]*$`},
		"n":           M{"type": "integer", "minimum": 1},
		"uid":         M{"type": "string", "description": "short run id used for the jail and the terminal names"},
		"system_id":   str(),
		"model":       n("string", "description", "model id the system is scored as; null for the null agent"),
		"system_key":  M{"type": "string", "pattern": keyPattern},
		"config_key":  M{"type": "string", "pattern": keyPattern},
		"time_key":    M{"type": "string", "pattern": keyPattern},
		"rerun_of":    n("string"),
		"official":    M{"type": "boolean"},
		"labels":      pmap(str(), "^[a-z0-9_.-]+$", false, "free labels, for example test=sigstop for runner tests"),
		"terminal":    n("string", "description", "herdr terminal name of the timed run (lm-<uid>)"),
		"recorded_at": ts(),
	}, false, "")

	roles := M{}
	for _, r := range Roles {
		roles[r] = n("string")
	}
	switches, switchSrc := M{}, M{}
	for _, s := range Switches {
		switches[s] = n("boolean")
		switchSrc[s] = n("string")
	}
	harness := obj(M{
		"name":             n("string"),
		"version":          n("string", "description", "from the binary (omp --version), never from the package"),
		"binary_sha256":    n("string", "pattern", shaPattern),
		"profile_template": n("string", "description", "<template-id>@<git commit of the template>"),
		"profile_sha256": n("string", "pattern", shaPattern, "description",
			"sha256 over models.yml, config.yml and the resolved role map, taken after warm-up"),
		"profile_files": arr(obj(M{"path": str(), "sha256": n("string", "pattern", shaPattern),
			"bytes": n("integer", "minimum", 0)}, false, ""), true, "every file in the run profile after warm-up"),
		"roles":         obj(roles, true, "the 12 roles mapped to the model each resolves to"),
		"thinking":      enum([]string{"off", "minimal", "low", "medium", "high", "xhigh", "max", "auto"}, true),
		"approval_mode": n("string"),
		"auto_approve":  n("boolean"),
		"argv": arr(str(), true, "the argv that started the agent inside the jail; the prompt element is a fixed "+
			"placeholder (the exact argv is kept privately in artifacts/runner/state.json)"),
		"switches": obj(switches, true,
			"read back from the effective config where omp has a key, else from argv (see switches_source)"),
		"switches_source":      obj(switchSrc, true, ""),
		"skills_loaded":        arr(str(), true, ""),
		"context_files_loaded": arr(str(), true, ""),
		"vision_input":         n("boolean"),
		"hc": obj(M{"version": n("string"), "notes": enum([]string{"on", "off"}, true),
			"wrapper_seen": n("boolean")}, true, ""),
	}, false, "The agent CLI as configured (RFC-0002 section 3, RFC-0003).")

	sampling := obj(M{"temperature": n("number"), "top_p": n("number"), "top_k": n("number"),
		"min_p": n("number"), "max_tokens": n("integer")}, true, "")
	gpu := obj(M{"index": n("integer"), "model": n("string"), "vram_gib": n("number"), "driver": n("string")},
		false, "")
	serving := obj(M{
		"kind":                   enum([]string{"local", "api"}, true),
		"engine":                 n("string"),
		"engine_version":         n("string"),
		"engine_commit":          n("string"),
		"patches":                arr(obj(M{"name": str(), "sha256": n("string", "pattern", shaPattern)}, false, ""), true, ""),
		"patch_set_sha256":       n("string", "pattern", shaPattern),
		"launch_script_sha256":   n("string", "pattern", shaPattern),
		"launch_argv":            arr(str(), true, "effective argv of the engine process"),
		"checkpoint":             n("string"),
		"checkpoint_sha256":      n("string", "pattern", shaPattern),
		"quantisation":           n("string"),
		"tensor_parallel":        n("integer"),
		"expert_parallel":        n("integer"),
		"pipeline_parallel":      n("integer"),
		"kv_dtype":               n("string"),
		"kv_cache_bytes":         n("integer"),
		"kv_cache_tokens":        n("integer"),
		"max_model_len":          n("integer"),
		"max_num_seqs":           n("integer"),
		"max_num_batched_tokens": outputIdentical(n("integer")),
		"async_scheduling":       outputIdentical(n("boolean")),
		"cuda_graphs":            outputIdentical(n("boolean")),
		"prefix_caching":         outputIdentical(n("boolean")),
		"speculative_decoding": obj(M{"method": n("string"), "draft": n("string"), "num_tokens": n("integer"),
			"lossless_shown": n("boolean")}, true, ""),
		"language_model_only": n("boolean"),
		"sampling":            obj(M{"sent": sampling, "server_default": sampling, "source": n("string")}, true, ""),
		"reasoning_effort_map": obj(M{"parameter": n("string"), "levels": pmap(n("number"), "^.+$", true, ""),
			"source": n("string")}, true, ""),
		"relay": outputIdentical(obj(M{"route": n("string"), "auth": n("string"), "hops": n("integer")}, true, "")),
		"gpus":  arr(gpu, true, ""),
		"models_endpoint": obj(M{"url": n("string"), "ids": arr(str(), true, ""), "max_model_len": n("integer")},
			true, "GET /v1/models through the relay"),
		"api": obj(M{"provider": n("string"), "endpoint_host": n("string"), "model_id_requested": n("string"),
			"model_ids_returned": arr(str(), true, "")}, true, ""),
	}, false, "The model server (RFC-0002 section 3). $comment marks the output-identical fields of RFC-0002 "+
		"section 4; every other field counts as output-changing.")

	host := M{
		"alias":       M{"type": "string", "pattern": "^[a-z]+-[0-9]{2}$"},
		"cpu":         n("string"),
		"cpu_threads": n("integer"),
		"ram_gib":     n("number"),
		"software":    obj(M{"os": n("string"), "kernel": n("string")}, true, ""),
	}
	hosts := obj(M{
		"build":     obj(host, false, ""),
		"inference": obj(merge(host, M{"gpus": arr(gpu, true, "")}), true, ""),
	}, false, "Hardware-role aliases (decision 8); the alias-to-hostname map stays private at the run store root.")

	tool := obj(M{"version": n("string"), "path": n("string"), "sha256": n("string", "pattern", shaPattern)}, true, "")
	check := obj(M{"name": str(), "ok": M{"type": "boolean"}, "detail": n("string")}, false, "")
	ns := M{}
	for _, k := range []string{"user", "pid", "ipc", "uts", "cgroup", "net", "mount"} {
		ns[k] = n("boolean")
	}
	environment := obj(M{
		"isolation":          enum([]string{"bubblewrap", "sandbox", "none"}, false),
		"official":           M{"type": "boolean"},
		"label":              str(),
		"bubblewrap_version": n("string"),
		"image_digest":       n("string"),
		"toolchain": obj(M{"omp": tool, "node": tool, "chromium": tool, "python3": tool, "git": tool, "lmark": tool},
			true, "binaries mounted read-only in the jail"),
		"toolchain_digest": n("string", "pattern", keyPattern, "description",
			"runtime digest of the task environment (tasks/<task>/environment.lock.json)"),
		"limits": obj(M{"cpu": n("integer"), "memory": n("string"), "disk": n("string"), "processes": n("integer")},
			true, ""),
		"network": obj(M{"mode": n("string"), "egress": arr(obj(M{"name": str(), "listen": n("string"),
			"connect": n("string")}, false, ""), true, "")}, true, ""),
		"jail": obj(M{
			"namespaces":         obj(ns, true, ""),
			"new_session":        n("boolean"),
			"new_session_tested": n("string"),
			"no_new_privs":       n("boolean"),
			"die_with_parent":    n("boolean"),
			"clearenv":           n("boolean"),
			"env_names":          arr(str(), true, ""),
			"root":               n("string"),
			"writable":           arr(str(), true, ""),
		}, true, ""),
		"mounts": arr(obj(M{"kind": str(), "source": n("string"), "target": str()}, false, ""), true, ""),
		"sandbox_check": obj(M{
			"passed": n("boolean"),
			"ran_at": ts(),
			"checks": arr(check, true, ""),
			"abstract_sockets": arr(str(), true, "names of the abstract unix sockets visible from inside the jail "+
				"(shared network namespace); names only, recorded as residual risk"),
		}, true, "RFC-0005 checks run inside the jail before the timer"),
	}, false, "Isolation (RFC-0005).")

	prompt := obj(M{
		"source_path":      n("string"),
		"source_sha256":    n("string", "pattern", shaPattern),
		"source_bytes":     n("integer"),
		"delivered_sha256": n("string", "pattern", shaPattern),
		"delivered_bytes":  n("integer"),
		"delivery":         enum([]string{"initial-message", "hc-send-notes-off"}, true),
		"match":            n("boolean"),
	}, false, "")

	times := obj(M{
		"t_prepare_start":   ts(),
		"t_warmup_start":    ts(),
		"t_warmup_end":      ts(),
		"t_delivery_runner": ts(),
		"delivery_to_t0_s":  n("number"),
		"clock_skew_s":      n("number"),
		"clock_source":      n("string"),
		"t0":                ts(),
		"t_end":             ts(),
		"t_end_seen":        ts(),
		"wall_s":            n("number", "minimum", 0),
		"end_state":         enum(EndStates, true),
		"end_reason":        n("string"),
		"charged_to":        enum([]string{"system", "infra"}, true),
		"watchdog": obj(M{
			"stall_window_s":       n("number"),
			"fired":                n("boolean"),
			"fired_at":             ts(),
			"last_progress_at":     ts(),
			"last_progress_source": n("string"),
			"longest_gap_s":        n("number"),
			"progress_sources":     arr(str(), true, ""),
		}, true, "stall watchdog (RFC-0003 section 8); a stalled run ends at last_progress_at"),
	}, false, "")

	usage := obj(merge(tokens(), M{
		"turns":       n("integer"),
		"tool_calls":  n("integer"),
		"compactions": n("integer"),
		"subagents":   n("integer"),
		"cost_usd":    n("number"),
		"cost_source": enum([]string{"provider", "omp", "local"}, true),
		"requests":    n("integer"),
		"per_model":   arr(obj(merge(tokens(), M{"model": str(), "requests": n("integer")}), false, ""), true, ""),
		"auxiliary": arr(obj(merge(tokens(), M{"purpose": str(), "model": n("string"), "requests": n("integer")}),
			false, ""), true, "model calls omp made for its own purposes (title, ...)"),
		"prepare_usage": obj(merge(tokens(), M{"requests": n("integer"), "purposes": arr(str(), true, "")}), true,
			"model calls before t0 (warm-up); excluded from every other usage field"),
		"warmup_requests_in_run": n("integer", "description",
			"model requests inside [t0, t_end] seen in the warm-up sessions; must be 0"),
	}), false, "From session.jsonl of the main session and every subagent session.")

	servedBy := arr(obj(M{"model": str(), "requests": n("integer"), "source": n("string")}, false, ""), false, "")

	counted := obj(M{"count": n("integer", "minimum", 0), "timestamps": arr(ts(), true, "")}, true, "")
	split := func(keys ...string) M {
		o := M{}
		for _, k := range keys {
			o[k] = n("number", "minimum", 0)
		}
		return obj(o, true, "")
	}
	telemetry := obj(M{
		"wall_split_s":   split("prefill", "decode", "tool", "idle"),
		"busy_s":         split("prefill", "decode", "tool"),
		"split_version":  n("string"),
		"tokens":         obj(merge(tokens(), M{"prefill_computed": n("integer"), "prefill_cached": n("integer")}), true, ""),
		"cache_hit_rate": n("number", "minimum", 0, "maximum", 1),
		"requests": obj(M{"count": n("integer", "minimum", 0), "items": arr(obj(M{"start": ts(), "first_token": ts(),
			"end": ts(), "prompt_tokens": n("integer"), "output_tokens": n("integer")}, false, ""), true, "")}, true, ""),
		"turns": obj(M{"count": n("integer", "minimum", 0), "items": arr(obj(M{"ttft_s": n("number"),
			"prefill_computed": n("integer"), "prefill_cached": n("integer"), "decode_tok_s": n("number")}, false, ""),
			true, "")}, true, ""),
		"peak_context_tokens": n("integer"),
		"compactions":         counted,
		"subagents": obj(M{"count": n("integer", "minimum", 0), "items": arr(obj(M{"role": n("string"), "start": ts(),
			"end": ts(), "tokens": n("integer")}, false, ""), true, "")}, true, ""),
		"preemptions":      n("integer", "minimum", 0),
		"kv_peak_fraction": n("number", "minimum", 0, "maximum", 1),
		"engine_restarts":  counted,
		"oom_events":       n("integer", "minimum", 0),
		"relay_drops":      n("integer", "minimum", 0),
		"energy": obj(M{
			"card_j": obj(M{"total": n("number"), "per_card": arr(obj(M{"index": n("integer"), "j": n("number")},
				false, ""), true, "")}, true, ""),
			"card_kwh": n("number"),
			"idle_w":   arr(obj(M{"index": n("integer"), "w": n("number")}, false, ""), true, ""),
			"scope":    n("string"),
		}, true, ""),
		"exclusive": n("boolean"),
		"sources": pmap(str(), `^[a-z_][a-z0-9_.\[\]]*$`, true,
			"dotted telemetry field -> source, for example tokens.prefill_computed: vllm"),
		"cross_checks": arr(obj(M{"field": str(), "values": pmap(n("number"), "^.+$", true, ""),
			"difference": n("number"), "note": n("string")}, false, ""), true, ""),
	}, false, "Process and serving telemetry (RFC-0006 sections 2-7). Every field nullable; a null has a missing entry.")
	telemetry["properties"].(M)["crashes"] = n("integer", "minimum", 0, "description",
		"Unexpected exits and fatal health events for RFC-0010, when explicitly measured.")

	missing := arr(obj(M{"field": str(), "reason": str()}, false, ""), false,
		"null-rule entries: dotted path of a null (list items as [n]) and why it was not measured")

	boolean := M{"type": "boolean"}
	stage := obj(M{"exit": n("integer", "minimum", 0), "s": n("number", "minimum", 0)}, false, "")
	preview := obj(M{
		"run": str(),
		"lmark_json": obj(M{
			"present": boolean, "valid": boolean, "missing_keys": arr(str(), false, ""),
		}, false, ""),
		"install": stage,
		"build":   stage,
		"serve": obj(M{
			"started": boolean, "entry_status": n("integer", "minimum", 100, "maximum", 999),
			"s": n("number", "minimum", 0),
		}, false, ""),
		"site_url":         n("string", "format", "uri"),
		"session_url":      n("string", "format", "uri"),
		"session_reason":   str(),
		"first_owner_open": ts(),
		"logs":             arr(str(), false, ""),
		"terminal":         str(),
		"error":            str(),
	}, true, "Owner preview result (RFC-0007).")
	previewGate := obj(M{
		"version": M{"const": "preview-check/1"},
		"passed":  boolean,
		"checks": obj(M{
			"lmark_json.valid": boolean, "install.exit": boolean, "build.exit": boolean,
			"serve.started": boolean, "serve.entry_status": boolean,
		}, false, ""),
	}, true, "First-light preview verdict (RFC-0007).")
	scalar := M{"type": []string{"string", "number", "boolean"}}
	gateCheck := func(status M) M {
		return M{"type": "object", "additionalProperties": false, "required": []string{"status"},
			"properties": M{"status": status, "observed": scalar, "limit": scalar, "reason": str(), "evidence": str()},
			"anyOf":      []M{{"required": []string{"reason"}}, {"required": []string{"evidence"}}}}
	}
	appGate := func(passed bool, check string) M {
		checkProps := M{}
		for _, name := range gate.RequiredChecks() {
			checkProps[name] = M{"$ref": "#/$defs/" + check}
		}
		return obj(M{
			"version": M{"const": gate.Version}, "passed": M{"const": passed},
			"checks": obj(checkProps, false, ""),
		}, false, "App gate verdict (RFC-0008).")
	}
	gate := M{"type": []any{"object", "null"}, "oneOf": []M{previewGate, appGate(false, "appGateCheck"), appGate(true, "appGatePass")}}

	root := obj(M{
		"versions":        versions,
		"run":             run,
		"harness":         harness,
		"serving":         serving,
		"hosts":           hosts,
		"environment":     environment,
		"prompt":          prompt,
		"times":           times,
		"usage":           usage,
		"served_by":       servedBy,
		"telemetry":       telemetry,
		"preview":         preview,
		"gate":            gate,
		"manifest_sha256": M{"type": "string", "pattern": shaPattern},
		"missing":         missing,
	}, false, "")
	root["$defs"] = M{
		"appGateCheck": gateCheck(enum([]string{"pass", "fail", "skipped", "unverified"}, false)),
		"appGatePass":  gateCheck(M{"const": "pass"}),
	}
	root["$schema"] = "https://json-schema.org/draft/2020-12/schema"
	root["$id"] = "https://lmark.automagik.si/schemas/measurements-1.schema.json"
	root["title"] = "lmark run record, measurements/1 (RFC-0002)"
	root["description"] = "Raw measurements of one run. Written once, then read-only. Null rule: a value that " +
		"could not be measured is null and has a `missing` entry {field, reason}; unknown is never 0."
	return root
}

// JSON returns the schema as the committed file holds it (one-space indent, sorted keys, trailing newline).
func JSON() []byte {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", " ")
	if err := enc.Encode(Build()); err != nil {
		panic(err)
	}
	return buf.Bytes()
}
