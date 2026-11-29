# RFC-0058 single-stream decode profile

Every output is provisional until gate A passes. W46's attempt ended during engine startup. See the
[W46 report](../../docs/reports/2026-11-29-w46-decode-profile-report.md) for the startup and restore evidence.

## Capture

The capture uses the private gate/1 manifest read-only. It verifies the fixture and both function-tracing
prompt ID digests, the serving argv, the effective engine configuration, and the ordered SM89 patch digests.
The collector runs inside `gpu-workbench` on container loopback. A private Python overlay adds scheduler,
token-ready, worker, sampler and communication markers. CUDA graph node tracing preserves the launch's
graph settings. Host collective ranges describe the calls made while building graphs. On replay, inspect the
CUDA graph nodes and their launches for device durations. Layer boundaries inside a replayed graph require
correlation with the pinned model's layer visits and graph nodes.

For the W52 retry, create a fresh mode-0700 `/models/results/w52-decode.*` directory,
copy this directory into it, and run the preflight in the workbench with the installed vLLM Python.
Give that process the W38 tools directory on `PYTHONPATH`
(`/models/results/w38-preflight.lhzNDQ/equivalence`). Use
`collect.py <private-directory> preflight`. Start the host wrapper with
`hc run -- nice -n 15 env PYTHONDONTWRITEBYTECODE=1 python3 tools/decodeprofile/run_window.py <private-directory>`
with the W52 authorization pinned in the wrapper. The diagnostic unit uses the serving launch script
with `GPU_UTIL=0.97` and holds KV allocation at 5,600,000,000 bytes. The restore uses the original 0.98.

The wrapper checks both owner terminals and scans for live lmark run terminals at step boundaries. It
subscribes to owner status changes before the entry checks. It checks for empty queues and restores the
original service even after a failed diagnostic. Allow the wrapper to finish the current step and restore.
Inside the window each context receives one warm-up followed by the untraced, traced and untraced passes.
The passes share a private, context-specific prefix-cache salt, use exact frozen IDs, and emit up to 65
tokens. The analyzer verifies equal reported prefix cache reuse across measured passes.

## Analysis

Export each `*.nsys-rep` with `nsys export -t sqlite -o <trace>.sqlite <trace>.nsys-rep`. Keep the
exports with their engine and HTTP event files. Run `python3 tools/decodeprofile/analyze.py <private-directory>`
to find matched output positions and compute the slowdown against the mean of the two untraced means.
The first token and prefill are excluded from the decode interval. Adjacent positions after that token
define the elapsed intervals. A divergence ends the matched prefix.

Review the scheduler, worker, CUDA, NCCL and OS-runtime records together. Supply `--path-evidence` with a
JSON object keyed by `8192` and `150000`. Each context may have `prefill_end_ns` and
`prefill_evidence` for the device completion of the last prefill forward. Engine admission to the first
token is also reported. The first worker sampler handoff is a host-side synchronization reference.

Each context's `positions` object uses one-based emitted token positions starting at `2`. Its entries can
include the following fields.

- `spans` contains absolute `start_ns` and `end_ns` on the exported timeline, a `category` from
  `analyze.CATEGORIES`, and an `evidence` reference to the events and dependency used. Follow the
  dependency that delays the token-ready boundary. Select one exposed activity for overlapping time.
  Record host waits only once. The analyzer rejects overlaps and puts uncovered time in `unresolved`.
- `layers` records the layer and loop pass with its range on that timeline and the correlated trace
  evidence. Keep uncertain boundaries in the evidence.
- `collectives` records `tp_attention_all_reduces`, `tp_other_all_reduces`,
  `tp_payload_bytes_per_rank`, `tp_exposed_ns`, `ep_payload_bytes_per_rank`, `ep_exposed_ns`, and
  `evidence`. State how payload bytes were obtained and distinguish them from transport bytes. Record
  additional copy or NCCL transport evidence when available. EP expert-output combine can use an
  all-reduce on the TP group. Count its exposed time and bytes once.

The output includes per-step raw summed activity and device busy unions. Named NCCL all-reduce kernel
counts are diagnostics. Correlate both ranks and operation records before reporting logical collectives.
Missing resolution or mismatched fixtures leave the result partial or unmeasured with exit status 2.
