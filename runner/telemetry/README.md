# runner/telemetry: process and serving telemetry (RFC-0006)

This module produces the `telemetry` block of a run record. It runs the collectors around a run and summarises what
they wrote. It uses only the Python 3 standard library. Run the tests with
`cd runner/telemetry/tests && python3 -m unittest`.

```python
import telemetry                       # with runner/ on sys.path

telemetry.baseline(run_dir)            # start of Prepare; blocks ~62 s
h = telemetry.start(run_dir, run_id)   # right before prompt delivery
telemetry.progress(h)                  # any time, cheap, non-blocking (stall watchdog)
telemetry.stop(h)                      # right after t_end
lines = telemetry.infra_evidence(run_dir, t_end_iso, window_s=120)
block, missing = telemetry.summarize(run_dir, t0_iso, t_end_iso, session_paths)
```

## Interface

| Call | Does | Time |
|---|---|---|
| `baseline(run_dir)` | Runs `nvidia-smi ... -lms 1000` under `timeout 60.5` in the container, plus one engine scrape before and one after. Writes `baseline.json` and `baseline-nvidia-smi.csv`. `idle` is false if any card goes above 10% utilisation or the engine moves a token in the window. | ~62 s, bounded |
| `start(run_dir, run_id) -> Handle` | Runs a probe (clock offset, systemd state of `serve-agent`, one scrape written as the first sample). Then starts three background processes owned by the Handle: the engine scraper, the GPU sampler and the engine log watcher. Notes the relay log's size, so `stop` copies only what came after. | ~0.5 s |
| `progress(h) -> dict` | Reads only the scraper lines added since the last call, plus the relay's 128-byte stats file. | < 5 ms |
| `stop(h)` | Closes the collectors' stdin, which makes their remote side exit. Waits at most 8 s in total, then kills. Takes the closing probe snapshot, written as the last sample, and copies the relay log. `stop(run_dir)` also works from another process. | ~1 s |
| `infra_evidence(run_dir, t_end_iso, window_s=120)` | Evidence lines from RFC-0003 section 7 for `[t_end - window_s, t_end + 5 s]`. Returns `[]` when there are none. Takes a fresh systemd snapshot if `stop` did not record one. | < 1 s |
| `summarize(run_dir, t0_iso, t_end_iso, session_paths)` | Returns `(block, missing)`. Writes `session-summary.json`, `telemetry-detail.json` and the `logs/engine.log` excerpt. `session_paths` may hold only the main session: subagent sessions next to it are found automatically, and passing them too changes nothing. | < 1 s |

`progress(h)` keys:

| Key | Meaning |
|---|---|
| `engine_prompt_tokens` | `vllm:prompt_tokens_total`. Monotonic: a reset after an engine restart is folded in. |
| `engine_generation_tokens` | `vllm:generation_tokens_total`. Monotonic. |
| `engine_requests_running` | Gauge. |
| `engine_requests_waiting` | Gauge. |
| `engine_kv_usage` | Gauge, 0 to 1. Not monotonic. |
| `engine_sample_age_s` | Age of the newest engine sample. |
| `relay_bytes` | Bytes up plus bytes down through the relay. Monotonic across relay restarts. `None` with the old relay. |
| `relay_requests` | Requests the relay has completed. `None` with the old relay. |
| `t` | Host time of the call. |

The watchdog needs one caveat. This vLLM build counts prompt tokens only when a request's first token comes out,
and `iteration_tokens_total` is counted at the same point. While a long prompt is being prefilled in chunks, no
token counter moves. During that time a request in prefill shows as `engine_requests_running >= 1`, with
`engine_kv_usage` rising as chunks are allocated. RFC-0003 section 8 item 2 assumes that the prompt counter rises.

All times in the block are ISO 8601 UTC with milliseconds. Container times are moved onto the build host's clock
using the probe's offset: the mean of the start and stop offsets, each taken from the fastest of 6 pings over one
exec channel (measured: 4 ms offset, 1.4 ms RTT).

## The block

Field names and shapes follow `schemas/measurements-1.schema.json` on feat/runner-core. A copy of its telemetry
part is at `tests/fixtures/telemetry.schema.json`, and every test validates against it. No field is added to the
block. Extra detail goes to `telemetry-detail.json` or into the `sources` strings.

| Field | Content | Source |
|---|---|---|
| `wall_split_s{prefill,decode,tool,idle}` | Split version 1, described below. The four parts sum to wall_s. | relay, else session.jsonl, else engine counters; tool from session.jsonl |
| `busy_s{prefill,decode,tool}` | Per class, the wall time with at least one interval open, ignoring priority | same intervals |
| `split_version` | `"1"` | |
| `tokens.input`, `tokens.cache_read`, `tokens.output` | Engine deltas over the window: `prompt_tokens_by_source_total{source=local_compute}`, `prompt_tokens_cached_total`, `generation_tokens_total`. The session.jsonl sums are cross-checks. When the engine is not exclusive or has no samples, the session sums are used and labelled `omp`. | vllm, else omp |
| `tokens.cache_write` | `null`: the OpenAI-compatible API reports no cache writes, and omp writes 0 for every request. Filled from the session only if a request reports more than 0. | omp |
| `tokens.reasoning` | Sum of `usage.completion_tokens_details.reasoning_tokens` that vLLM puts in each stream, read at the relay. Without the relay log, omp's `reasoningTokens` is used, where an absent field means 0. `null` if no request reports it. | vllm via relay, else omp |
| `tokens.prefill_computed`, `tokens.prefill_cached` | Engine deltas, as above | vllm |
| `cache_hit_rate` | `prefill_cached / (prefill_cached + prefill_computed)` | vllm |
| `requests{count,items[{start,first_token,end,prompt_tokens,output_tokens}]}` | Model requests that started in `[t0 - 1 s, t_end]`. From the relay: request start, first body byte, end, and the engine's usage. Otherwise from session.jsonl: `timestamp`, `+ttft`, `completedAt`, `input+cacheRead`, `output`. Title and other `model_usage` calls are included. | relay, else omp |
| `turns{count,items[{ttft_s,prefill_computed,prefill_cached,decode_tok_s}]}` | One item per assistant message. A turn uses the relay record with the same response id when there is one. `decode_tok_s` is output tokens over (end - first token), and is null when that phase is under 50 ms. | relay + omp |
| `peak_context_tokens` | The largest `prompt_tokens` of any request | as `requests` |
| `compactions{count,timestamps}` | `compaction` entries in all of the run's sessions | omp |
| `subagents{count,items[{role,start,end,tokens}]}` | Subagent sessions at `<session>/<AgentId>.jsonl`, nested. `role` is `session_init.agent`; `tokens` is input + cache_read + cache_write + output. Advisor transcripts (`__advisor*`) are counted in the request totals but not as subagents. | omp |
| `preemptions` | `num_preemptions_total` delta | vllm |
| `kv_peak_fraction` | Maximum of `kv_cache_usage_perc` (a fraction despite its name) over the 1 s samples. A spike shorter than 1 s can be missed. | vllm |
| `engine_restarts{count,timestamps}` | Three signals, merged when they fall within 120 s of each other: a change in `process_start_time_seconds`, an engine start line in the log (`non-default args:` or `vLLM API server version`), and a changed systemd `InvocationID` or `ExecMainPID` between the start and stop snapshots | vllm + engine log + systemd |
| `oom_events` | Count of CUDA OOM lines in the engine log (merged within 5 s), build-host kernel OOM kills (`journalctl -k`), and `Result=oom-kill` of the unit. The inference host's kernel log cannot be read (`dmesg_restrict=1` in the container), and the `sources` string says so. | engine log + systemd + bench-host kernel |
| `relay_drops` | Relay `drop` events in `[t0, t_end]`: a connection closed with a response in flight, by the server, the pump or the relay. A client abort is not a drop. `null` with the old relay. | relay log |
| `energy{card_j{total,per_card[{index,j}]},card_kwh,idle_w[{index,w}],scope}` | Trapezoid integral of `power.draw` per card over `[t0, t_end]`, with edges interpolated. `null` if a gap exceeds 10 s or the samples miss an end of the window by more than 3 s. `idle_w` comes from `baseline.json`. `scope` states that only card energy is measured. | nvidia-smi |
| `exclusive` | The rule below | vllm + omp |
| `sources` | Dotted field to source text. Resolution and method are stated here, for example the split source and tick size. | |
| `cross_checks[{field,values,difference,note}]` | Each entry compares two or more numeric sources. `difference` is the chosen source minus the other, and `note` starts with `agree` or `disagree`. The engine wins. Entries cover token totals, request counts, the split's sum and its tick-vs-exact values, decode seconds against engine counter deltas, and prefill against iteration tokens (recompute after preemption). | |

The `missing` entries are `{"field": "telemetry.<dotted path>", "reason": "..."}`, one for every null in the block.
A null inside a list item uses the item's index, for example `telemetry.requests.items[3].first_token` or
`telemetry.energy.card_j.per_card[1].j`. When a parent is null, only the parent is listed.

### Wall split, version 1

1. Cut `[t0, t_end]` into 100 ms ticks. The last tick is shorter, so the ticks sum to wall_s exactly.
2. Give each tick the class active at its centre, in this priority order:
   - decode: between a request's first token and its end;
   - prefill: between a request's start and its first token, so engine queue time and prompt rendering count as
     prefill;
   - tool: from `tool_execution_start` to the `toolResult` in session.jsonl;
   - idle: none of these.
3. Expect each class boundary to move a total by at most 50 ms. `telemetry-detail.json` also holds the exact,
   tickless split, which serves as a check of the resolution.

Request phases come from these sources, in this order:

1. The relay stream, at ms resolution. The first body byte ends prefill. This vLLM build sends response headers at
   request start, before prefill, so headers cannot mark the boundary.
2. session.jsonl, at ms resolution. omp's `ttft` ends prefill. These timings are agent-writable, so they are used
   only without a relay log.
3. 1 s engine counter deltas: a second in which `generation_tokens_total` rose is decode. A second in which a
   request was running or the prompt counter rose is prefill.

The engine itself exposes no per-request timing on `/metrics`, only histograms. The `sources["wall_split_s"]`
string names the source used.

### Exclusivity rule

`exclusive` is true when both hold:

- E <= S, where:
  - E is the increase of `http_requests_total{method=POST}` between the last engine sample at or before t0 and the
    first sample at or after t_end + 1 s;
  - S is the number of model requests that start in `[t0 - 1 s, t_end]` across the run's session files.
- No request was running or waiting at the t0 sample.

`exclusive` is false when either fails, and the reason states E and S. It is null when E or the session files are
missing.

The rule counts `http_requests_total` rather than `request_success_total` because the engine counts some requests
in the first but not the second. In the live counters, chat completions show 185 HTTP requests and 185 TTFT
observations, but `request_success_total` counts 172 with `abort` at 0.

When `exclusive` is false:

- every engine-side value and the card energy is null, with the reason;
- token totals come from session.jsonl;
- relay requests count only if their response id appears in the run's sessions.

`telemetry-detail.json` keeps the numbers that would have applied.

## Artifacts (under the run directory)

| Path | Written by | Content |
|---|---|---|
| `artifacts/telemetry/vllm-metrics.jsonl` | engine scraper | One line per 1 s scrape on a kept-alive connection. A full line every 60 samples and after every error; between those, only the series that changed. Header lines carry the `*_info` labels. Error lines read `{"t","err"}`. The first and last lines are the start and stop probe samples. Keys are metric names with their labels, except `engine` and `model_name`. All `vllm:` series are kept except `_bucket` and `_created`, plus `http_requests_total` and `process_start_time_seconds`. |
| `artifacts/telemetry/nvidia-smi.csv` | GPU sampler | The raw output of `nvidia-smi --query-gpu=timestamp,index,power.draw,memory.used,utilization.gpu --format=csv -lms 1000`. Timestamps are in container local time; the offset is in `collectors.json`. |
| `artifacts/logs/relay.log` | `stop` | Relay JSONL lines written after `start`. Not created when the relay does not log; `relay_drops` is then null, with the reason. |
| `artifacts/logs/engine.log` | `summarize` | Excerpt from t0 - 120 s to t_end + 5 s. Each line is prefixed with its host receive time; backlog lines are prefixed `~` and carry the time of the last vLLM timestamp. |
| `artifacts/telemetry/session-summary.json` | `summarize` | Per session: path, sha256, kind, role, first user message (time and text sha256). Also run totals, warm-up totals before t0, stop reasons, tool calls and compactions. |
| `artifacts/telemetry/baseline.json`, `baseline-nvidia-smi.csv` | `baseline` | Idle power per card, the GPU list, the idle check. Added artifact. |
| `artifacts/telemetry/engine-log-stream.txt` | engine log watcher | The raw stream: `<host epoch> <line>`, then a backlog marker, the last 64 KiB before start, and the live tail. Added artifact. |
| `artifacts/telemetry/collectors.json` | `start`, `stop` | Configuration, probe snapshots (clock offset, systemd state), process ids, exit codes, relay offsets. Added artifact. |
| `artifacts/telemetry/collectors.log` | collectors | stderr of the collectors. Usually empty. Added artifact. |
| `artifacts/telemetry/telemetry-detail.json` | `summarize` | The exclusivity inputs, per-request list with session and response id, split source and exact split, energy above idle, restart, OOM and relay details, and the missing list. Added artifact. |

## How the collectors run, and what they cost

- The engine scraper is `incus exec ... python3 -u -c <SCRAPER>`. Inside the container it makes one HTTP
  connection to `127.0.0.1:8000` and reads `/metrics` every 1 s; its stdout streams into
  `vllm-metrics.jsonl`. Each scrape adds one access-log line to `serve-agent.log` (about 60 B/s), the same kind of
  line the 5 s `agent-metrics` sampler already causes. In the container it costs one Python process and about 1 ms
  of parse time per second. It writes about 40 B per idle second and about 1 kB per busy second. A connection the
  server closed is retried once before the scrape counts as failed.
- The GPU sampler is nvidia-smi's own `-lms 1000` loop under `sh`. A `cat` guard stops it when stdin closes.
- The engine log watcher is `tail -c +N -F serve-agent.log` behind the same guard. The host-side `stamp.py`
  prefixes each line with its receive time. uvicorn access lines carry no timestamp, and vLLM lines carry no year
  and are only accurate to the second.
- Nothing is written in the container, and no unit is created. Each collector exits when its stdin closes: at
  `stop`, or when the process that called `start` dies.

## Configuration (environment, all optional)

| Variable | Default |
|---|---|
| `LMARK_TELEMETRY_REMOTE` | `incus` (`local` runs the same commands on this host; the tests use it) |
| `LMARK_INCUS_TARGET` | `gpu-host-os:gpu-workbench` |
| `LMARK_INCUS_PROJECT` | `arcak-svc` |
| `LMARK_ENGINE_HOST` | `127.0.0.1` |
| `LMARK_ENGINE_PORT` | `8000` |
| `LMARK_ENGINE_LOG` | `/models/logs/serve-agent.log` |
| `LMARK_ENGINE_UNIT` | `serve-agent` |
| `LMARK_NVIDIA_SMI` | `nvidia-smi` |
| `LMARK_SCRAPE_EVERY_S` | `1.0` |
| `LMARK_GPU_EVERY_MS` | `1000` |
| `LMARK_BASELINE_S` | `60` |
| `LMARK_RELAY_LOG` | `~/.local/state/inkling-relay/relay.jsonl` |
| `LMARK_RELAY_STATS` | `~/.local/state/inkling-relay/relay.stats` |
| `LMARK_HOST_KERNEL_LOG` | `journalctl` (`off` disables it) |

## The relay

`serving/inkling-relay.py` is the logging relay: see `serving/README.md`, which also has the command that switches
the `inkling-relay` unit. Until the switch:

- `relay_drops` is null, with a reason;
- the split falls back to session.jsonl timing;
- `progress()` returns `relay_bytes: None`.
