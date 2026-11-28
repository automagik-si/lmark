# internal/telemetry: process and serving telemetry (RFC-0006)

This package produces the `telemetry` block of a run record. It runs the collectors around a run, outside the
agent's jail, and summarises what they wrote. Standard library only; the commands that run inside the inference
container are short Python and sh scripts embedded in `remote.go` (they use the container's `python3`, `sh`,
coreutils and `nvidia-smi`, and leave nothing behind there).

```go
c := telemetry.New(telemetry.DefaultConfig())  // value satisfies the runner's Telemetry interface

c.Baseline(runDir)                              // start of Prepare; blocks ~62 s
run, _ := c.Start(runDir, runID)                // right before prompt delivery
run.Progress()                                  // any time: cheap, non-blocking (stall watchdog)
run.Stop()                                      // right after t_end
lines, _ := c.InfraEvidence(runDir, tEnd, 120*time.Second)
block, missing, _ := c.Summarize(runDir, t0, tEnd, sessionPaths)
```

The package declares the runner's two interfaces (`Telemetry`, `TelemetryRun`) with the same method sets as
W1's runner package and asserts `*Collector` and `*Run` satisfy them. Go matches method signatures by type
identity, so `*Collector` alone does not satisfy `runner.Telemetry`: its `Start` returns
`telemetry.TelemetryRun`, not `runner.TelemetryRun`. `Bind` adapts it, and the wiring in `cmd/lmark` is one line:

```go
var tel runner.Telemetry = telemetry.Bind[runner.TelemetryRun](telemetry.New(telemetry.DefaultConfig()))
```

This was checked against `feat/runner-go` at 5a08350: the line builds and vets. The unadapted
`telemetry.New(...)` fails with `wrong type for method Start`.

## Interface

| Call | Does | Time |
|---|---|---|
| `Baseline(runDir)` | Probe snapshot, the GPU list, then `timeout 60.5 nvidia-smi --query-gpu=timestamp,index,power.draw,memory.used,utilization.gpu --format=csv -lms 1000` in the container, then a second snapshot. Writes `baseline.json` and `baseline-nvidia-smi.csv`. `idle` is false if a card goes above 10% utilisation or the engine moves a token or runs a request between the two snapshots. Returns an error only when it cannot write the run directory. | ~62 s |
| `Start(runDir, runID)` | Probe snapshot (clock offset, systemd state of `serve-agent`, one scrape written as the first sample), then starts three child processes owned by the returned `Run`: engine scraper, GPU sampler, engine log watcher. Notes the relay log's size and inode, so `Stop` copies only what came after. Returns an error only when it cannot write the run directory; a collector that fails to start is recorded in `collectors.json`, and its fields come out null with a reason. | ~0.5 s |
| `Run.Progress()` | Loads an atomic snapshot that the scraper goroutine updates on every sample, and preads the relay's 128-byte stats file. | µs |
| `Run.Stop()` | Closes the collectors' stdin, which makes their remote side exit; waits up to 8 s in total (`LMARK_STOP_TIMEOUT_S`), then kills the process group. Takes the closing probe snapshot (written as the last sample), copies the relay log written since `Start` to `artifacts/logs/relay.log`, saves `collectors.json`. A second call does nothing. | ~1 s |
| `InfraEvidence(runDir, tEnd, window)` | Evidence lines of RFC-0003 section 7 for `[tEnd - window, tEnd + 5 s]`; empty when there are none. Works before or after `Stop` (before, it takes a fresh systemd snapshot and reads the live relay log from the offset noted at `Start`). | < 1 s |
| `Summarize(runDir, t0, tEnd, sessionPaths)` | Returns `(block, missing)` as JSON. Writes `session-summary.json`, `telemetry-detail.json` and the `logs/engine.log` excerpt. `sessionPaths` may hold only the main session: subagent and advisor sessions next to it are found, and passing them too changes nothing. | < 1 s |

`Progress()` keys (every value is `nil` when unknown):

| Key | Kind | Meaning |
|---|---|---|
| `engine_prompt_tokens` | counter | `vllm:prompt_tokens_total`; a reset after an engine restart is folded in |
| `engine_generation_tokens` | counter | `vllm:generation_tokens_total`, folded the same way |
| `engine_requests_running` | gauge | `vllm:num_requests_running` |
| `engine_requests_waiting` | gauge | `vllm:num_requests_waiting` (added) |
| `engine_kv_usage_ppm` | gauge | `vllm:kv_cache_usage_perc` × 10⁶ (added) |
| `engine_kv_rise_ppm` | counter | Sum of every rise of the KV gauge, in ppm (added) |
| `relay_bytes` | counter | Bytes up plus bytes down through `cmd/lmark-relay`; folded across relay restarts. `nil` with the old relay |
| `relay_requests` | counter | HTTP requests the relay completed (added). `nil` with the old relay |

**Watchdog caveat.** This vLLM build counts prompt tokens (and `iteration_tokens_total`) only when a request's
first output token comes out, so during a long chunked prefill no token counter moves, and the relay sees no
response body bytes either. During that time the engine shows `engine_requests_running >= 1`, and each 1024-token
chunk allocates KV blocks, so `engine_kv_usage_ppm` and `engine_kv_rise_ppm` rise. A watchdog that counts "a
counter rose" should include `engine_kv_rise_ppm`; one that counts "a value changed" may use the gauges too. The MFU
counter `vllm:estimated_flops_per_gpu_total`, which would rise per prefill step, stays 0 on this build (MFU metrics
are off). No key changes when nothing happens: there is no timestamp or sample-age key on purpose.

## The block

Field names and shapes follow the telemetry part of `schemas/measurements-1.schema.json` as W1 wrote it on
`feat/runner-go` (copy at 5a08350 in `testdata/telemetry.schema.json`; every test validates the block against it).
**No field is added to the block.** Extra detail goes to `telemetry-detail.json` or into the `sources` strings.

| Field | Content | Source |
|---|---|---|
| `wall_split_s{prefill,decode,tool,idle}` | Split version 1 (below). The four sum to `wall_s` exactly. | relay stream, else 1 s engine counters, else session.jsonl; tool from session.jsonl |
| `busy_s{prefill,decode,tool}` | Per class, wall time with at least one interval open, ignoring priority (subagents and side calls overlap) | same intervals |
| `split_version` | `"1"` | |
| `tokens.input` | Prompt tokens the engine computed: `vllm:prompt_tokens_by_source_total{source=local_compute}` increase over the window. omp's `input` (uncached prompt) is the cross-check. | vllm when exclusive, else omp |
| `tokens.cache_read` | `vllm:prompt_tokens_cached_total` increase; omp's `cacheRead` cross-checks | vllm when exclusive, else omp |
| `tokens.cache_write` | `null`: the OpenAI-compatible API reports no cache writes, and omp writes 0 for every request. Filled from session.jsonl only if a request reports more than 0. | omp |
| `tokens.output` | `vllm:generation_tokens_total` increase; omp's `output` cross-checks | vllm when exclusive, else omp |
| `tokens.reasoning` | Sum of `usage.completion_tokens_details.reasoning_tokens` that vLLM puts in each stream, read at the relay; without a relay log, omp's `reasoningTokens` (absent on a message = 0). `null` if no request reports it. | vllm via relay, else omp |
| `tokens.prefill_computed`, `tokens.prefill_cached` | The same two engine increases as `input` and `cache_read` | vllm |
| `cache_hit_rate` | `prefill_cached / (prefill_cached + prefill_computed)` | vllm |
| `requests{count,items[{start,first_token,end,prompt_tokens,output_tokens}]}` | Model requests (POST) that started in `[t0 - 1 s, t_end]`; `{count: 0, items: []}` when the relay log or the session files were read and hold none. From the relay: request start, first body byte, end, the engine's usage. Otherwise session.jsonl: `timestamp`, `+ttft`, `completedAt`, `input + cacheRead`, `output`. Title and other `model_usage` calls are included. | relay, else omp |
| `turns{count,items[{ttft_s,prefill_computed,prefill_cached,decode_tok_s}]}` | One item per assistant message in the window; the relay record with the same response id supplies timing and tokens when there is one. `decode_tok_s` = output tokens / (end - first token), null under 50 ms. | relay + omp |
| `peak_context_tokens` | Largest `prompt_tokens` of any request | as `requests` |
| `compactions{count,timestamps}` | `compaction` entries in all of the run's sessions, in `[t0, t_end]` | omp |
| `subagents{count,items[{role,start,end,tokens}]}` | Subagent sessions at `<session>/<AgentId>.jsonl`, nested. `role` = `session_init.agent`; `tokens` = input + cache_read + cache_write + output. Advisor transcripts (`__advisor*`) count in requests, not as subagents. | omp |
| `preemptions` | `vllm:num_preemptions_total` increase | vllm |
| `kv_peak_fraction` | Max of `vllm:kv_cache_usage_perc` (a 0-1 fraction despite its name) over the 1 s samples; a spike shorter than 1 s can be missed | vllm |
| `engine_restarts{count,timestamps}` | Signals merged within 120 s: a change of `process_start_time_seconds`, an engine start line in the live log (`non-default args:` or `vLLM API server version`), a rewritten log, a changed systemd `InvocationID` or `ExecMainPID` between the start and stop snapshots. `NRestarts` is recorded but not used: it counts only systemd's own automatic restarts. | vllm + engine log + systemd |
| `oom_events` | CUDA OOM lines in the engine log (merged within 5 s), build-host kernel OOM kills (`journalctl -k`, readable because the user is in group `adm`), and `Result=oom-kill` of the unit. The inference host's kernel log is not readable (`dmesg_restrict=1` in the container; gpu-host itself is off-limits), and the `sources` string says so. | engine log + systemd + build-host kernel |
| `relay_drops` | Relay `drop` events in `[t0, t_end]`: a connection closed with a response in flight by the server, the pump or the relay side; a client abort is not a drop. Counts every relay client. `null` with the old relay. | relay log |
| `energy{card_j{total,per_card[{index,j}]},card_kwh,idle_w[{index,w}],scope}` | Trapezoid integral of `power.draw` per card over `[t0, t_end]`, edges interpolated. `null` if a gap between samples exceeds 10 s or the samples miss an end of the window by more than 3 s. `idle_w` from `baseline.json`. `scope` states that only card energy is measured (host CPU, memory, fans and PSU losses are not). | nvidia-smi |
| `exclusive` | The rule below | vllm + omp |
| `sources` | Dotted field → source text, including the split source and its resolution | |
| `cross_checks[{field,values,difference,note}]` | Each entry compares two or more numeric sources. The first value is the chosen one; `difference` is chosen minus the second; `note` starts with `agree` or `disagree`, followed by the tolerance when the comparison has one (tick vs exact split: half a tick per class change; decode vs 1 s counters: 2 s per decode stretch; relay vs omp timing: 50 ms per request; token counts: exact). The engine wins over omp. Entries: token totals, `requests.count` (engine, sessions, relay), the split's sum and its tick-vs-exact values, decode seconds against engine counter deltas and against omp's own timing, computed prefill against iteration tokens (recompute after preemption), relay usage totals against engine counters, reasoning tokens. | |

`missing` is a JSON array of `{"field": "telemetry.<dotted path>", "reason": "..."}`, one entry per null in the
block, in document order. A null inside a list item uses the item's index, e.g.
`telemetry.requests.items[3].first_token` or `telemetry.energy.card_j.per_card[1].j`. When a parent is null, only
the parent is listed. `sources` and `cross_checks` are not walked.

The engine-side values (`tokens.prefill_*`, `cache_hit_rate`, `preemptions`, `kv_peak_fraction`, the engine token
totals) and the card energy are used only when `exclusive` is true. When it is false or unknown they are `null`
with the reason (RFC-0006 section 1), token totals come from session.jsonl, and relay requests count only if their
response id appears in the run's sessions. `telemetry-detail.json` keeps the numbers that would have applied.
`engine_restarts`, `oom_events` and `relay_drops` are filled whenever their source was read, exclusive or not, and
are 0 when the source was read and showed none.

### Wall split, version 1

1. Cut `[t0, t_end]` into 100 ms ticks. The last tick is shorter, so the ticks sum to `wall_s` exactly.
2. Give each tick the class active at its centre, in priority order:
   - decode: between a request's first token and its end;
   - prefill: between a request's start and its first token (engine queue time and prompt rendering count as
     prefill: the request waits on the engine);
   - tool: from `tool_execution_start` to the `toolResult` in session.jsonl;
   - idle: none of these.
3. Each class boundary moves a class total by at most half a tick. `telemetry-detail.json` holds the exact,
   tickless split; `cross_checks` compares the two.

Request phases come from, in this order:

1. The relay stream, ms resolution. The first response **body** byte (the first SSE chunk) ends prefill. This
   vLLM build sends the response headers when the request arrives, before prefill, so the first response byte
   cannot mark the boundary.
2. 1 s engine counter deltas, only when the engine was exclusive: a scrape interval in which
   `generation_tokens_total` rose is decode; one in which a request was running (or the prompt counter rose) is
   prefill. 1 s resolution.
3. session.jsonl, ms resolution: omp's `ttft` ends prefill. Agent-writable, so used only when neither of the
   above is available.

The engine exposes no per-request timing on `/metrics` (only histograms), so the RFC's first choice does not
exist on this build. `sources["wall_split_s"]` names the source used.

### Exclusivity rule

`exclusive` is true when both hold:

- E ≤ S, where E is the increase of `http_requests_total{method=POST}` (all handlers, all statuses) between the
  last engine sample at or before t0 and the first sample at or after t_end + 1 s, and S is the number of model
  requests (assistant messages and `model_usage` entries) that start in `[t0 - 1 s, t_end]` across the run's
  session files;
- no request was running or waiting at the t0 sample.

It is false when either fails (the reason states E and S), and null when E or the session files are missing.
`http_requests_total` is counted rather than `vllm:request_success_total` because the latter undercounts: it showed
176 against 190 chat-completion POSTs and 190 TTFT observations, with `finished_reason=abort` at 0. The engine's
counter is incremented when a response completes; scrapes of `/metrics` itself are not counted in it.

## Artifacts (under the run directory)

| Path | Written by | Content |
|---|---|---|
| `artifacts/telemetry/vllm-metrics.jsonl` | engine scraper | One line per 1 s scrape on one kept-alive connection. A full line every 60 samples and after every error; between them only the series that changed. Header lines carry the `*_info` labels (`vllm:cache_config_info` has `kv_cache_size_tokens`). Error lines read `{"t","err"}`. The first and last lines are the start and stop probe samples. Keys are metric names with their labels except `engine` and `model_name`; every `vllm:` series is kept except `_bucket` and `_created`, plus `http_requests_total` and `process_start_time_seconds`. `t` is the container clock. |
| `artifacts/telemetry/nvidia-smi.csv` | GPU sampler | Raw output of `nvidia-smi --query-gpu=timestamp,index,power.draw,memory.used,utilization.gpu --format=csv -lms 1000`; timestamps in container local time. |
| `artifacts/logs/relay.log` | `Stop` | Relay JSONL lines written after `Start`. Absent when the relay does not log; `relay_drops` is then null with the reason. |
| `artifacts/logs/engine.log` | `Summarize` | Excerpt from t0 - 120 s to t_end + 5 s, each line prefixed with its host receive time; backlog lines are prefixed `~` and carry the time of the last vLLM stamp. |
| `artifacts/telemetry/session-summary.json` | `Summarize` | Per session: path, sha256, kind (main, subagent, advisor), role, first user message (time, text sha256 and bytes), run totals, warm-up totals before t0, stop reasons, tool calls, compactions. |
| `artifacts/telemetry/baseline.json`, `baseline-nvidia-smi.csv` | `Baseline` | Idle power per card, the GPU list, the idle check. Added artifact. |
| `artifacts/telemetry/engine-log-stream.txt` | engine log watcher | Raw stream `<host epoch> <line>`: a backlog marker, the last 64 KiB before `Start`, a live marker, the live tail, an end marker. Added artifact. |
| `artifacts/telemetry/collectors.json` | `Start`, `Stop` | Configuration, probe snapshots (clock offset, systemd state), process ids, exit codes, line counts, relay offsets. Added artifact. |
| `artifacts/telemetry/collectors.log` | collectors | stderr of the collectors; usually empty. Added artifact. |
| `artifacts/telemetry/telemetry-detail.json` | `Summarize` | Exclusivity inputs, per-request list with session and response id, split source and exact split, energy above idle, restart, OOM and relay details, the missing list. Added artifact. |

All times in the block are RFC 3339 UTC with milliseconds on the build host's clock. Container times are moved onto
it with the probe's offset: the mean of the start and stop offsets, each from the fastest of 6 pings over one exec
channel (measured live: a few ms offset, ~1.5 ms round trip).

## How the collectors run, and what they cost

- **Engine scraper**: `incus exec -T gpu-host-os:gpu-workbench --project arcak-svc -- python3 -u -c <scraper> 127.0.0.1
  8000 1 60`. Inside the container it keeps one HTTP connection to the engine and reads `/metrics` every second;
  its stdout streams into `vllm-metrics.jsonl` through a host goroutine that also feeds `Progress`. Each scrape adds
  one uvicorn access line to `serve-agent.log` (~60 B/s), the same kind of line the 5 s `agent-metrics` sampler
  already causes. A scrape takes ~6 ms in the container (the `d` field). Measured in two live runs: a 36 B line per idle second plus a ~5 KB full line every 60 s, ~200 B/s over a 156 s idle window counting the start and stop probe lines; ~410 B/s over 246 s while another client used the engine. `nvidia-smi.csv` grows by ~100 B/s and the live part of `engine-log-stream.txt` by ~90-115 B/s.
- **GPU sampler**: nvidia-smi's own `-lms 1000` loop under a `sh` guard that stops it when stdin closes.
- **Engine log watcher**: `tail -c +N -F serve-agent.log` behind the same guard; the host stamps each line with its
  receive time, because uvicorn access lines carry no timestamp and vLLM lines carry no year and only seconds.
- **Probe**: a short Python session over one exec (`ping`, `info`, `scrape`, `quit`) for the clock offset, the
  systemd state (`systemctl show serve-agent --timestamp=unix`, read-only) and one scrape.
- Nothing is written in the container and no unit is created. Each collector exits when its stdin closes: at
  `Stop`, or when the process that called `Start` dies. The collectors run in their own process group, so a
  Ctrl-C to the runner does not kill them before `Stop` flushes.

## Configuration (environment, all optional)

| Variable | Default |
|---|---|
| `LMARK_TELEMETRY_REMOTE` | `incus` (`local` runs the same commands on this host; the tests use it) |
| `LMARK_INCUS_TARGET`, `LMARK_INCUS_PROJECT` | `gpu-host-os:gpu-workbench`, `arcak-svc` |
| `LMARK_ENGINE_HOST`, `LMARK_ENGINE_PORT` | `127.0.0.1`, `8000` (inside the container) |
| `LMARK_ENGINE_LOG`, `LMARK_ENGINE_UNIT` | `/models/logs/serve-agent.log`, `serve-agent` |
| `LMARK_REMOTE_PYTHON`, `LMARK_NVIDIA_SMI` | `python3`, `nvidia-smi` |
| `LMARK_SCRAPE_EVERY_S`, `LMARK_SCRAPE_FULL_EVERY` | `1`, `60` |
| `LMARK_GPU_EVERY_MS`, `LMARK_BASELINE_S` | `1000`, `60` |
| `LMARK_RELAY_LOG`, `LMARK_RELAY_STATS` | `$XDG_STATE_HOME/inkling-relay/relay.jsonl`, `…/relay.stats` (default `~/.local/state/inkling-relay/`) |
| `LMARK_HOST_KERNEL_LOG` | `journalctl` (`off` disables it) |
| `LMARK_STOP_TIMEOUT_S` | `8` |

## The relay

`cmd/lmark-relay` is the logging relay; its own README has the options, the log events and the command that
switches the `inkling-relay` unit. Until the switch:

- `relay_drops` is null, with the reason;
- the split uses 1 s engine counters (exclusive runs) or session.jsonl timing;
- `Progress()` returns `relay_bytes: nil`.

The stats file layout (`relaystats.go`) is shared by the relay (writer, shared memory map) and `Progress`
(reader): 16 little-endian uint64 slots, magic `LMRELAY1`.

## Tests

`go test ./internal/telemetry` (add `-race` for the race detector):

- split, intervals and energy on synthetic intervals and power series; metric series decoding with deltas, gaps
  and a counter reset; the CSV, engine-log and relay-stats readers;
- the session parser on every real omp session on this host (inkling profile and agentbench copies), and on
  synthetic subagent, advisor and compaction fixtures;
- `Summarize` and `InfraEvidence` on synthetic 60 s runs: exclusive with relay, a foreign client (not exclusive),
  restart + OOM + failed scrapes + relay drop, session only without collectors, no data at all, subagents and
  compactions. Every block is validated against the schema copy, and every null must have exactly one `missing`
  entry with a specific reason;
- the whole lifecycle in local mode (`Baseline`, `Start`, `Progress`, `Stop`, `Summarize`, `InfraEvidence`) with a
  fake `/metrics` server and a fake `nvidia-smi`, running the real container-side scripts with the host's python3;
- `TestLiveIdleWindow`, opt-in with `LMARK_TELEMETRY_LIVE=1`: the real collectors against the inference container
  around an idle window; it sends no model request.
