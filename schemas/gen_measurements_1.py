#!/usr/bin/env python3
"""Writes schemas/measurements-1.schema.json (RFC-0002 section 2). Run it after changing a field here.

Rules it enforces everywhere: draft 2020-12, `additionalProperties: false` on every object, every leaf nullable
(null rule: an unmeasured value is null with a `missing` entry; the validator checks the entries). Maps with
free keys use `patternProperties` and still set `additionalProperties: false`.
"""
import json
import sys
from pathlib import Path

SHA = "^[0-9a-f]{64}$"
KEY = "^sha256:[0-9a-f]{64}$"
TS = {"type": ["string", "null"], "format": "date-time"}


def n(t, **kw):
    """A nullable leaf."""
    types = t if isinstance(t, list) else [t]
    return {"type": types + ["null"], **kw}


def obj(props, desc=None, nullable=True, required=None):
    o = {"type": ["object", "null"] if nullable else "object", "additionalProperties": False,
         "properties": props, "required": sorted(props) if required is None else required}
    if desc:
        o["description"] = desc
    return o


def arr(items, nullable=True, desc=None):
    a = {"type": ["array", "null"] if nullable else "array", "items": items}
    if desc:
        a["description"] = desc
    return a


def pmap(value, pattern="^.+$", nullable=True, desc=None):
    o = {"type": ["object", "null"] if nullable else "object", "patternProperties": {pattern: value},
         "additionalProperties": False}
    if desc:
        o["description"] = desc
    return o


def oc(desc):
    return {"$comment": "output-changing" if desc else "output-identical"}


ROLES = ["default", "smol", "slow", "plan", "commit", "tiny", "memory", "task", "advisor", "widget", "vision", "judge"]
SWITCHES = ["offline", "spotlight", "judge_restricted", "web_search", "otlp_export", "skills", "context_files",
            "extensions", "rules", "title", "advisor", "prewalk", "lsp", "mcp"]
THINKING = ["off", "minimal", "low", "medium", "high", "xhigh", "max", "auto", None]
END_STATES = ["done", "blocked", "error", "exited", "stalled", "infra-fail", None]

tok = {k: n("integer", minimum=0) for k in ("input", "cache_read", "cache_write", "output", "reasoning")}

versions = obj({
    "spec": {"type": "string", "pattern": r"^lmark/\d+\.\d+(\.\d+)?$"},
    "record_schema": {"const": "measurements/1"},
    "task": {"type": "string"},
    "task_version": {"type": "string", "pattern": KEY},
    "runner_commit": n("string", description="git commit of the lmark repo the runner ran from"),
    "runner_dirty": n("boolean", description="true when the runner's tree had uncommitted changes"),
}, nullable=False)

run = obj({
    "id": {"type": "string", "pattern": r"^[^/]+/[^/]+/[1-9][0-9]*$"},
    "n": {"type": "integer", "minimum": 1},
    "uid": {"type": "string", "description": "short run id used in the jail and terminal names"},
    "system_id": {"type": "string"},
    "model": n("string", description="model id the system is scored as; null for the null agent"),
    "system_key": {"type": "string", "pattern": KEY},
    "config_key": {"type": "string", "pattern": KEY},
    "time_key": {"type": "string", "pattern": KEY},
    "rerun_of": n("string"),
    "official": {"type": "boolean"},
    "labels": pmap({"type": "string"}, pattern="^[a-z0-9_.-]+$", nullable=False),
    "terminal": n("string", description="herdr terminal name of the timed run (lm-<uid>)"),
    "recorded_at": TS,
}, nullable=False)

harness = obj({
    "name": n("string"),
    "version": n("string", description="from the binary (omp --version), never from the package"),
    "binary_sha256": n("string", pattern=SHA),
    "profile_template": n("string", description="<template-id>@<git commit>"),
    "profile_sha256": n("string", pattern=SHA,
                        description="sha256 over models.yml, config.yml and the resolved role map, after warm-up"),
    "profile_files": arr(obj({"path": {"type": "string"}, "sha256": n("string", pattern=SHA),
                              "bytes": n("integer", minimum=0)}, nullable=False)),
    "roles": obj({r: n("string") for r in ROLES}),
    "thinking": {"enum": THINKING},
    "approval_mode": n("string"),
    "auto_approve": n("boolean"),
    "argv": arr({"type": "string"}, desc="exact argv that started the agent inside the jail"),
    "switches": obj({s: n("boolean") for s in SWITCHES},
                    desc="read back from the effective config where omp has a key; else from argv (switches_source)"),
    "switches_source": obj({s: n("string") for s in SWITCHES}),
    "skills_loaded": arr({"type": "string"}),
    "context_files_loaded": arr({"type": "string"}),
    "vision_input": n("boolean"),
    "hc": obj({"version": n("string"), "notes": {"enum": ["on", "off", None]}, "wrapper_seen": n("boolean")}),
}, desc="The agent CLI as configured (RFC-0002 section 3, RFC-0003).", nullable=False)

sampling_vals = obj({"temperature": n("number"), "top_p": n("number"), "top_k": n("number"),
                     "min_p": n("number"), "max_tokens": n("integer")})
serving = obj({
    "kind": {"enum": ["local", "api", None]},
    "engine": n("string"), "engine_version": n("string"), "engine_commit": n("string"),
    "patches": arr(obj({"name": {"type": "string"}, "sha256": n("string", pattern=SHA)}, nullable=False)),
    "patch_set_sha256": n("string", pattern=SHA),
    "launch_script_sha256": n("string", pattern=SHA),
    "launch_argv": arr({"type": "string"}, desc="effective argv of the engine process"),
    "checkpoint": n("string"), "checkpoint_sha256": n("string", pattern=SHA), "quantisation": n("string"),
    "tensor_parallel": n("integer"), "expert_parallel": n("integer"), "pipeline_parallel": n("integer"),
    "kv_dtype": n("string"), "kv_cache_bytes": n("integer"), "kv_cache_tokens": n("integer"),
    "max_model_len": n("integer"), "max_num_seqs": n("integer"),
    "max_num_batched_tokens": {**n("integer"), **oc(False)},
    "async_scheduling": {**n("boolean"), **oc(False)},
    "cuda_graphs": {**n("boolean"), **oc(False)},
    "prefix_caching": {**n("boolean"), **oc(False)},
    "speculative_decoding": obj({"method": n("string"), "draft": n("string"), "num_tokens": n("integer"),
                                 "lossless_shown": n("boolean")}),
    "language_model_only": n("boolean"),
    "sampling": obj({"sent": sampling_vals, "server_default": sampling_vals, "source": n("string")}),
    "reasoning_effort_map": obj({"parameter": n("string"),
                                 "levels": pmap(n("number")), "source": n("string")}),
    "relay": {**obj({"route": n("string"), "auth": n("string"), "hops": n("integer")}), **oc(False)},
    "gpus": arr(obj({"index": n("integer"), "model": n("string"), "vram_gib": n("number"),
                     "driver": n("string")}, nullable=False)),
    "models_endpoint": obj({"url": n("string"), "ids": arr({"type": "string"}), "max_model_len": n("integer")},
                           desc="GET /v1/models through the relay"),
    "api": obj({"provider": n("string"), "endpoint_host": n("string"), "model_id_requested": n("string"),
                "model_ids_returned": arr({"type": "string"})}),
}, desc="The model server (RFC-0002 section 3). $comment marks output-identical fields (RFC-0002 section 4); "
        "every other field counts as output-changing.", nullable=False)

host_hw = {"alias": {"type": "string", "pattern": "^[a-z]+-[0-9]{2}$"}, "cpu": n("string"),
           "cpu_threads": n("integer"), "ram_gib": n("number"),
           "software": obj({"os": n("string"), "kernel": n("string")})}
hosts = obj({
    "build": obj(dict(host_hw), nullable=False),
    "inference": obj({**host_hw, "gpus": arr(obj({"index": n("integer"), "model": n("string"),
                                                 "vram_gib": n("number"), "driver": n("string")},
                                                nullable=False))}),
}, desc="Hardware-role aliases (decision 8); the alias-to-hostname map stays private at the run store root.",
    nullable=False)

check = obj({"name": {"type": "string"}, "ok": {"type": "boolean"}, "detail": n("string")}, nullable=False)
tool = obj({"version": n("string"), "path": n("string"), "sha256": n("string", pattern=SHA)})
environment = obj({
    "isolation": {"enum": ["bubblewrap", "sandbox", "none"]},
    "official": {"type": "boolean"},
    "label": {"type": "string"},
    "bubblewrap_version": n("string"),
    "image_digest": n("string"),
    "toolchain": obj({"omp": tool, "node": tool, "chromium": tool, "python3": tool, "git": tool}),
    "toolchain_digest": n("string", pattern=KEY,
                          description="runtime digest of the task environment (environment.lock.json)"),
    "limits": obj({"cpu": n("integer"), "memory": n("string"), "disk": n("string"), "processes": n("integer")}),
    "network": obj({"mode": n("string"), "egress": arr(obj({"name": {"type": "string"}, "listen": n("string"),
                                                             "connect": n("string")}, nullable=False))}),
    "jail": obj({
        "namespaces": obj({k: n("boolean") for k in ("user", "pid", "ipc", "uts", "cgroup", "net", "mount")}),
        "new_session": n("boolean"), "new_session_tested": n("string"),
        "die_with_parent": n("boolean"), "clearenv": n("boolean"), "env_names": arr({"type": "string"}),
        "root": n("string"), "writable": arr({"type": "string"}),
    }),
    "mounts": arr(obj({"kind": {"type": "string"}, "source": n("string"), "target": {"type": "string"}},
                      nullable=False)),
    "sandbox_check": obj({"passed": n("boolean"), "ran_at": TS, "checks": arr(check)}),
}, desc="Isolation (RFC-0005).", nullable=False)

prompt = obj({
    "source_path": n("string"), "source_sha256": n("string", pattern=SHA), "source_bytes": n("integer"),
    "delivered_sha256": n("string", pattern=SHA), "delivered_bytes": n("integer"),
    "delivery": {"enum": ["initial-message", "hc-send-notes-off", None]},
    "match": n("boolean"),
}, nullable=False)

times = obj({
    "t_prepare_start": TS, "t_warmup_start": TS, "t_warmup_end": TS,
    "t_delivery_runner": TS,
    "delivery_to_t0_s": n("number"),
    "clock_skew_s": n("number"),
    "clock_source": n("string"),
    "t0": TS, "t_end": TS, "t_end_seen": TS,
    "wall_s": n("number", minimum=0),
    "end_state": {"enum": END_STATES},
    "end_reason": n("string"),
    "charged_to": {"enum": ["system", "infra", None]},
    "watchdog": obj({"stall_window_s": n("number"), "fired": n("boolean"), "fired_at": TS,
                     "longest_gap_s": n("number"), "progress_sources": arr({"type": "string"})}),
}, nullable=False)

model_usage = obj({"model": {"type": "string"}, "requests": n("integer"), **tok}, nullable=False)
usage = obj({
    **tok,
    "turns": n("integer"), "tool_calls": n("integer"), "compactions": n("integer"), "subagents": n("integer"),
    "cost_usd": n("number"), "cost_source": {"enum": ["provider", "omp", "local", None]},
    "requests": n("integer"),
    "per_model": arr(model_usage),
    "auxiliary": arr(obj({"purpose": {"type": "string"}, "model": n("string"), "requests": n("integer"), **tok},
                         nullable=False), desc="model calls omp made for its own purposes (title, ...)"),
    "prepare_usage": obj({"requests": n("integer"), **tok,
                          "purposes": arr({"type": "string"})},
                         desc="model calls before t0 (warm-up); excluded from every other usage field"),
    "warmup_requests_in_run": n("integer", description="model requests inside [t0, t_end] seen in the warm-up "
                                                        "session; must be 0"),
}, desc="From session.jsonl of the main session and every subagent session.", nullable=False)

served_by = arr(obj({"model": {"type": "string"}, "requests": n("integer"), "source": n("string")}, nullable=False),
                nullable=False)

counted = obj({"count": n("integer", minimum=0), "timestamps": arr(TS)})
telemetry = obj({
    "wall_split_s": obj({k: n("number", minimum=0) for k in ("prefill", "decode", "tool", "idle")}),
    "busy_s": obj({k: n("number", minimum=0) for k in ("prefill", "decode", "tool")}),
    "split_version": n("string"),
    "tokens": obj({**tok, "prefill_computed": n("integer"), "prefill_cached": n("integer")}),
    "cache_hit_rate": n("number", minimum=0, maximum=1),
    "requests": obj({"count": n("integer", minimum=0),
                     "items": arr(obj({"start": TS, "first_token": TS, "end": TS, "prompt_tokens": n("integer"),
                                       "output_tokens": n("integer")}, nullable=False))}),
    "turns": obj({"count": n("integer", minimum=0),
                  "items": arr(obj({"ttft_s": n("number"), "prefill_computed": n("integer"),
                                    "prefill_cached": n("integer"), "decode_tok_s": n("number")}, nullable=False))}),
    "peak_context_tokens": n("integer"),
    "compactions": counted,
    "subagents": obj({"count": n("integer", minimum=0),
                      "items": arr(obj({"role": n("string"), "start": TS, "end": TS, "tokens": n("integer")},
                                       nullable=False))}),
    "preemptions": n("integer", minimum=0),
    "kv_peak_fraction": n("number", minimum=0, maximum=1),
    "engine_restarts": counted,
    "oom_events": n("integer", minimum=0),
    "relay_drops": n("integer", minimum=0),
    "energy": obj({"card_j": obj({"total": n("number"), "per_card": arr(obj({"index": n("integer"),
                                                                             "j": n("number")}, nullable=False))}),
                   "card_kwh": n("number"),
                   "idle_w": arr(obj({"index": n("integer"), "w": n("number")}, nullable=False)),
                   "scope": n("string")}),
    "exclusive": n("boolean"),
    "sources": pmap({"type": "string"}, pattern=r"^[a-z_][a-z0-9_.]*$",
                    desc="dotted telemetry field -> source, e.g. tokens.prefill_computed: vllm"),
    "cross_checks": arr(obj({"field": {"type": "string"}, "values": pmap(n("number")),
                             "difference": n("number"), "note": n("string")}, nullable=False)),
}, desc="Process and serving telemetry (RFC-0006 sections 2-7). Every field nullable; a null has a missing entry.",
    nullable=False)

schema = {
    "$schema": "https://json-schema.org/draft/2020-12/schema",
    "$id": "https://lmark.automagik.si/schemas/measurements-1.schema.json",
    "title": "lmark run record, measurements/1 (RFC-0002)",
    "description": "Raw measurements of one run. Written once, then read-only. Null rule: a value that could not "
                   "be measured is null and has a `missing` entry {field, reason}; unknown is never 0.",
    **obj({
        "versions": versions, "run": run, "harness": harness, "serving": serving, "hosts": hosts,
        "environment": environment, "prompt": prompt, "times": times, "usage": usage, "served_by": served_by,
        "telemetry": telemetry,
        "preview": {"type": "null", "description": "owner preview result (RFC-0007); defined by an additive change"},
        "gate": {"type": "null", "description": "null until RFC-0008"},
        "manifest_sha256": {"type": "string", "pattern": SHA},
        "missing": arr(obj({"field": {"type": "string"}, "reason": {"type": "string"}}, nullable=False),
                       nullable=False),
    }, nullable=False),
}

if __name__ == "__main__":
    out = Path(__file__).resolve().parent / "measurements-1.schema.json"
    out.write_text(json.dumps(schema, indent=1) + "\n")
    print(out, file=sys.stderr)
