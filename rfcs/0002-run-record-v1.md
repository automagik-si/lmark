# RFC-0002: Run record v1

- **Status:** Accepted (2026-11-28, lmark Lead under the owner's delegation; the owner can veto)
- **Version:** lmark/0.1 "First light"
- **Prerequisites:** RFC-0001
- **Decision:** [8 · Public host aliases](README.md#decisions-2026-11-28)

## Summary

Every run writes one immutable `measurements.json`, checked against a JSON Schema, and a `manifest.json` that lists
every artifact with its sha256. The record holds what was measured, never a score. It describes the system being
tuned in full: a harness block, a serving block, separate build and inference hosts, the sandbox, the delivered
prompt, times, end state and usage.

## Motivation

- The DESIGN.md sketch records only harness, model, provider, effort and fallbacks (DESIGN.md:115-116). It cannot
  record what the owner is tuning (all five lenses).
- The serving stack is a patched nightly, not "a provider". Stock vLLM refused the 4060 Ti ("Minimum capability:
  90. Current capability: 89."). Inkling runs as NVFP4 only after five local venv patches, on vLLM
  0.34.1rc1.dev230, TP2+EP2, BF16 KV, max_model_len 262144, a KV cache of 277,692 tokens ("Maximum concurrency for
  262,144 tokens per request: 1.06x"), max-num-batched-tokens 1024, async scheduling off, `--language-model-only`,
  reached through an incus-exec relay (architecture, delivery, product, dissent).
- The inkling `config.yml` pins 12 model roles: default, smol, slow, plan, commit, tiny, memory, task, advisor,
  widget, vision and judge (architecture, product).
- The omp package source says 18.16.0 while the binary reports 19.2.1, so the version must come from the binary
  (product).
- Build host and inference host share one field: `"build": "bench-host"`, though the model is served on another host
  (dissent).
- omp's `session.jsonl` already records the runtime version, the model and per-message usage
  `{input, output, cacheRead, cacheWrite, cost}` (architecture).
- AA treats a row as an agent variant, labels fallbacks ("Default Fallback"), and excludes missing telemetry
  instead of counting it as 0. AA publishes no CLI versions, which costs trust (prior art §1b, §5 row 1, §6
  pitfall 15).
- Rankings of fixed systems are reliable (0.935-0.994); rankings of bare models across scaffolds are not
  (0.148-0.841) (Hardy et al., prior art §4).

## Specification

### 1. Run directory

Runs live in a run store outside the lmark repo and outside any path a sandbox mounts (RFC-0005). Its root is set
by `LMARK_RUN_STORE`.

```
<run-store>/<task>/<system-id>/<n>/
  measurements.json   raw record (this RFC); read-only once written
  manifest.json       artifact manifest (this RFC)
  annotations.jsonl   corrections (RFC-0001); append-only; may be absent
  artifacts/          files listed in manifest.json
  preview.json        owner preview state (RFC-0007)
  scores/<spec>.json  derived scores, from 0.3 (RFC-0014)
```

- Run id: `<task>/<system-id>/<n>`. `n` starts at 1 and is never reused. A rerun gets the next `n` and sets
  `run.rerun_of`.
- `system-id` is a readable slug, for example `omp-19.2.1_inkling-2-mini_nvfp4_think-high`. A registry file
  `systems.json` maps each slug to exactly one `system_key` (section 5).

### 2. Schema

- File: `schemas/measurements-1.schema.json`, JSON Schema draft 2020-12.
- `additionalProperties: false` at every level, so a new field needs a schema change.
- Within `measurements/1`, changes are additive only: new optional fields. Removing a field or changing its meaning
  is `measurements/2`.
- **Null rule:** a value that could not be measured is `null`, and `missing` gets an entry
  `{"field": "<dotted path>", "reason": "<text>"}`. Unknown is never written as 0.

### 3. Blocks

| Block | Holds | Filled by |
|---|---|---|
| `versions` | `spec`, `record_schema`, `task`, `task_version`, `runner_commit` | runner |
| `run` | `id`, `n`, `system_id`, `system_key`, `config_key`, `time_key`, `rerun_of`, `official`, `labels` | runner |
| `harness` | the agent CLI as configured (table below) | RFC-0003 |
| `serving` | the model server or API (table below) | runner, from the launch script and the engine |
| `hosts` | `build` and `inference` as separate objects; `reference` is added in 0.7 | runner |
| `environment` | `isolation` (`bubblewrap` or container `sandbox` for new runs), `official`, `label`, jail version or image digest, toolchain identity, limits, shared network or egress allowlist, mounts | RFC-0005 |
| `prompt` | `source_path`, `source_sha256`, `delivered_sha256`, `delivery`, `match` | RFC-0003 |
| `times` | `t_prepare_start`, `t0`, `t_end`, `wall_s`, `end_state`, `end_reason`, `charged_to`, `watchdog` | RFC-0003 |
| `usage` | totals and per model: `input`, `cache_read`, `cache_write`, `output`, `reasoning`, `turns`, `tool_calls`, `compactions`, `subagents`, `cost_usd`, `cost_source`; plus `prepare_usage` for model calls before t0 | session.jsonl |
| `served_by` | every model id that answered a request, with request counts | session.jsonl; relay capture from RFC-0016 |
| `telemetry` | process and serving telemetry | RFC-0006 |
| `preview` | owner preview result | RFC-0007 |
| `gate` | gate checks and verdict; `null` until RFC-0008 | RFC-0008 |
| `missing` | null-rule entries | all |

#### Harness block

| Field | Content |
|---|---|
| `name` | `omp` |
| `version` | From the binary (`omp --version` prints `omp v19.2.1`), never from the package |
| `binary_sha256` | sha256 of the resolved omp executable |
| `profile_template` | Template id and git commit (RFC-0003) |
| `profile_sha256` | sha256 over `models.yml`, `config.yml` and the resolved role map, taken after warm-up |
| `profile_files` | `{path, sha256, bytes}` for every file in the profile after warm-up, so a stray `history.db` or `skill-descriptions.db` shows |
| `roles` | All 12 roles (`default`, `smol`, `slow`, `plan`, `commit`, `tiny`, `memory`, `task`, `advisor`, `widget`, `vision`, `judge`) mapped to the model id each resolves to |
| `thinking` | The `--thinking` level (`off`, `minimal`, `low`, `medium`, `high`, `xhigh`, `max`, `auto`) |
| `approval_mode` | Effective `tools.approvalMode` |
| `auto_approve` | `true` when `--auto-approve` is set |
| `argv` | The exact argv that started omp |
| `switches` | Booleans read back from the effective config, not assumed from flags: `offline`, `spotlight`, `judge_restricted`, `web_search`, `otlp_export`, `skills`, `context_files`, `extensions`, `rules`, `title`, `advisor`, `prewalk`, `lsp`, `mcp` |
| `skills_loaded` | Names of skills that entered the context (expected `[]`) |
| `context_files_loaded` | Context files that entered the context (expected `[]`) |
| `vision_input` | `true` if the model accepts images (Inkling: `models.yml` has `input: [text]`, so `false`) |
| `hc` | `{version, notes: "on" \| "off", wrapper_seen: bool}` |

#### Serving block

| Field | Content |
|---|---|
| `kind` | `local` or `api` |
| `engine`, `engine_version`, `engine_commit` | For example `vllm`, `0.34.1rc1.dev230`, the build commit |
| `patches`, `patch_set_sha256` | `[{name, sha256}]` and the sha256 over the patch files in sorted order |
| `launch_script_sha256` | sha256 of the script that started the engine |
| `checkpoint`, `checkpoint_sha256`, `quantisation` | Checkpoint id, hash of its config and index files, for example `nvfp4` |
| `tensor_parallel`, `expert_parallel`, `pipeline_parallel` | Integers |
| `kv_dtype`, `kv_cache_bytes`, `kv_cache_tokens` | For example `bf16`, `5.6e9`, `277692` |
| `max_model_len`, `max_num_seqs`, `max_num_batched_tokens` | As the engine reports them; `max_model_len` read back from `/v1/models` |
| `async_scheduling`, `cuda_graphs`, `prefix_caching` | Booleans |
| `speculative_decoding` | `null` or `{method, draft, num_tokens, lossless_shown}` |
| `language_model_only` | Boolean |
| `sampling` | What the harness sent and what the server defaulted: `temperature`, `top_p`, `top_k`, `min_p`, others |
| `reasoning_effort_map` | How `--thinking` maps to the server's reasoning parameter |
| `relay` | `{route, auth, hops}`, for example loopback relay to one `incus exec` pump per connection to the engine, `auth: none` |
| `gpus` | `[{model, vram_gib, driver}]` on the inference host |
| `api` | For `kind: api`: `{provider, endpoint_host, model_id_requested, model_ids_returned}` |

### 4. Output-changing fields

The schema documentation tags each serving and harness field as output-identical or output-changing. RFC-0009 owns
the list. It starts from the synthesis rule:

- Output-identical (the system row stays): `max_num_batched_tokens`, `async_scheduling`, `cuda_graphs`,
  `prefix_caching`, `relay`.
- Output-changing (a new row): `quantisation`, `kv_dtype`, `thinking` (reasoning effort), `speculative_decoding`
  until shown lossless with tool calls at 256k.
- Any field on neither list counts as output-changing until shown otherwise. That covers `engine_version`,
  `patches`, `checkpoint` and `sampling`. It is unverified whether the local SM89 patches change output quality.

### 5. Keys

- `system_key`: sha256 of the canonical JSON of the model, the harness block without run-specific fields (`argv`
  paths, timestamps), and the output-changing serving fields. This is the leaderboard row.
- `config_key`: sha256 of the full harness and serving blocks. Two runs with the same `system_key` and different
  `config_key` are the same row under different serving settings.
- `time_key`: defined in RFC-0001 from `task_version`, `config_key`, host hardware, isolation mode, toolchain or image digest and sandbox limits.
- Canonical JSON is RFC 8785.

### 6. Artifact manifest

`manifest.json`:

```json
{
  "run": "01-viewer/omp-19.2.1_inkling-2-mini_nvfp4_think-high/1",
  "files": [
    {"path": "artifacts/session/session.jsonl", "sha256": "…", "bytes": 0, "kind": "session"},
    {"path": "artifacts/session/changes.jsonl", "sha256": "…", "bytes": 0, "kind": "changes"},
    {"path": "artifacts/workspace-final.tar.zst", "sha256": "…", "bytes": 0, "kind": "workspace"},
    {"path": "artifacts/telemetry/vllm-metrics.jsonl", "sha256": "…", "bytes": 0, "kind": "telemetry"},
    {"path": "artifacts/telemetry/nvidia-smi.csv", "sha256": "…", "bytes": 0, "kind": "telemetry"},
    {"path": "artifacts/logs/relay.log", "sha256": "…", "bytes": 0, "kind": "relay-log"},
    {"path": "artifacts/logs/engine.log", "sha256": "…", "bytes": 0, "kind": "engine-log"}
  ]
}
```

`measurements.json` stores `manifest_sha256`, which binds the two files.

### 7. Example record (abbreviated)

```json
{
  "versions": {"spec": "lmark/0.1", "record_schema": "measurements/1", "task": "01-viewer",
               "task_version": "sha256:…", "runner_commit": "…"},
  "run": {"id": "01-viewer/omp-19.2.1_inkling-2-mini_nvfp4_think-high/1", "n": 1,
          "system_id": "omp-19.2.1_inkling-2-mini_nvfp4_think-high", "system_key": "sha256:…",
          "config_key": "sha256:…", "time_key": "sha256:…", "rerun_of": null, "official": false, "labels": {}},
  "harness": {"name": "omp", "version": "19.2.1", "binary_sha256": "…", "profile_template": "bench-local@…",
              "profile_sha256": "…", "roles": {"default": "inkling-2-mini", "task": "inkling-2-mini", "…": "…"},
              "thinking": "high", "approval_mode": "yolo", "auto_approve": true, "argv": ["omp", "…"],
              "switches": {"offline": true, "spotlight": false, "web_search": false, "otlp_export": false,
                           "skills": false, "context_files": false, "extensions": false, "rules": false,
                           "title": false, "advisor": false, "prewalk": false, "lsp": true, "mcp": false,
                           "judge_restricted": true},
              "skills_loaded": [], "context_files_loaded": [], "vision_input": false,
              "hc": {"version": "…", "notes": "off", "wrapper_seen": false}},
  "serving": {"kind": "local", "engine": "vllm", "engine_version": "0.34.1rc1.dev230", "patch_set_sha256": "…",
              "quantisation": "nvfp4", "tensor_parallel": 2, "expert_parallel": 2, "kv_dtype": "bf16",
              "kv_cache_tokens": 277692, "max_model_len": 262144, "max_num_batched_tokens": 1024,
              "async_scheduling": false, "prefix_caching": true, "speculative_decoding": null,
              "language_model_only": true, "sampling": {"temperature": 1.0},
              "relay": {"route": "loopback relay > incus exec > engine", "auth": "none"}},
  "hosts": {"build": {"name": "…", "cpu": "…", "ram_gib": 0},
            "inference": {"name": "…", "gpus": [{"model": "RTX 4060 Ti 16GB", "driver": "…"}]}},
  "environment": {"isolation": "bubblewrap", "official": false, "label": "jailed, unofficial"},
  "prompt": {"source_path": "tasks/01-viewer/PROMPT.md", "source_sha256": "…", "delivered_sha256": "…",
             "delivery": "initial-message", "match": true},
  "times": {"t0": "…", "t_end": "…", "wall_s": 0, "end_state": "done", "end_reason": null,
            "charged_to": "system", "watchdog": {"stall_window_s": 1800, "fired": false}},
  "usage": {"input": 0, "cache_read": 0, "cache_write": 0, "output": 0, "reasoning": null, "turns": 0,
            "tool_calls": 0, "compactions": 0, "subagents": 0, "cost_usd": null, "cost_source": "local",
            "prepare_usage": {"requests": 0}},
  "served_by": [{"model": "inkling-2-mini", "requests": 0}],
  "telemetry": {},
  "preview": null,
  "gate": null,
  "manifest_sha256": "…",
  "missing": [{"field": "usage.reasoning", "reason": "not reported separately by the engine"}]
}
```

### 8. Validator

`lmark validate <run-dir>` exits 0 only when:

1. `measurements.json` validates against the schema;
2. every manifest entry exists and its sha256 matches, and `manifest_sha256` matches;
3. `system_key`, `config_key` and `time_key` recompute to the stored values;
4. every `null` has a `missing` entry;
5. first-light bubblewrap records carry `official: false` and the label `jailed, unofficial`;
6. for a run with `official: true`, `prompt.match` is `true` and `environment.isolation` is `sandbox`.

It exits 1 otherwise and prints the failing checks.

## What ships it

- `schemas/measurements-1.schema.json` and `lmark validate` exist.
- The null-agent record and the first Inkling-2-Mini record of task 1 both pass `lmark validate`.
- `profile_sha256` computed twice on the same profile gives the same value.
- All 12 roles are filled, and `max_model_len` reads back as 262144 from `/v1/models`.

## Comparability note

Record v1 is the base for every later number. A record without a harness block or a serving block compares with
nothing. Optional fields added within `measurements/1` keep comparability. Records written before this RFC
(agentbench small-task runs) are not lmark records.

## Dissent

- **dissent** puts the record first, with no prerequisite: "RFC-0001 'Run record and system identity' (no
  prerequisite)." It asks for fields beyond the synthesis list: "omp version and flags, profile template hash,
  skills list, context files, herdr version, send wrapper", a "reasoning-effort mapping" and a "network route".
  They are included above as `skills_loaded`, `context_files_loaded`, `hc.wrapper_seen`, `reasoning_effort_map`
  and `relay`. No lens opposed the record itself.

## Open questions

1. Should the record store pseudonymous host ids from the start (`build-1`, `inference-1`) instead of real names?
   Publication is owner decision 8 (RFC-0018); this question is about the internal record.
2. How to hash a checkpoint cheaply. A full sha256 of the weights is slow; hashing the config, the index and
   per-file sizes may be enough.
3. Which omp command reads back the effective switches (`omp config get` was used by the security lens).
4. How `served_by` is filled before the relay capture of RFC-0016 exists: session.jsonl reports the model per
   message, but it lives in an agent-writable path.

## References

- Synthesis: Consensus, item (b); Conditions, 0.1 RFC-0002; Conditions, DESIGN.md fixes (label scheme,
  task_version).
- Lenses: architecture (Key evidence on serving and roles; RFC-0002 and RFC-0003 of its numbering); delivery
  (RFC-002 Run record v1); product (RFC-0002 Run manifest v1); security (RFC-002 on telemetry sources); dissent
  (RFC-0001 Run record and system identity).
- Prior art: §1b "What a row is", "Cost", "Not published"; §4 HAL / Hardy et al.; §5 row 1; §6 pitfall 15.
