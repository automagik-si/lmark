# RFC-0006: Process and serving telemetry

- **Status:** Accepted (2026-11-28, lmark Lead under the owner's delegation; the owner can veto)
- **Version:** lmark/0.1 "First light"
- **Prerequisites:** RFC-0002, RFC-0003
- **Owner decisions:** none

## Summary

Completion time is the number the owner wants to bring down. To act on it, the record must say where the time
went. This RFC splits wall time into prefill, decode, tool and idle; counts tokens by type, cache hits,
compactions, subagents, preemptions, KV peak, engine restarts and relay drops; and integrates card energy from
`nvidia-smi` power readings. Every value names its source, and a value that was not measured is `null`, never 0.

## Motivation

- The owner stopped the synthetic 4k/8k campaign on 2026-11-28 ("esse benchmark com numeros teoricos de 4k tokens
  sao ridiculos") and asked for 256k context with real omp agents on a real task. The first deliverable is an
  end-to-end completion-time record (product, delivery).
- The only real omp measurements are 10 small tasks: 10 of 10 done, median 64 s, max 117 s, largest context 47,269
  tokens, 40.4 tok/s generated, 214 tok/s computed prefill averaged over a 770 s window, prefix-cache hit rate
  91.3%, KV peak 28.7%, 0 preemptions (architecture, delivery, product).
- Completion time mostly follows output tokens: T09 wrote 732 tokens in 40 s, T10 wrote 4,912 tokens in 117 s, a
  6.7x spread, while async scheduling moved one-stream speed about 6% (51.3 vs 48.3 tok/s) (dissent). Without a
  split, a tuning change cannot be told apart from a model that wrote less.
- At 256k only 1.06 full requests fit, so subagents or compactions can cause preemption and recompute; at 214 tok/s
  of computed prefill a 50k-token cold prefill takes about 4 minutes (delivery, inference).
- `session.jsonl` already records per-message usage `{input, output, cacheRead, cacheWrite, cost}` (architecture).
- `run/agent-metrics.py:54` samples only `memory.used` and `utilization.gpu`, not `power.draw`. Inkling's
  `models.yml` sets cost 0, so its process ranking needs energy (delivery, product).
- AA reports cost stacked by token type and time per task as tokens over output speed plus tool time; it computes
  cost at API prices and excludes missing telemetry instead of counting it as 0 (prior art §1b, §1e).

## Specification

### 1. Collectors

| Collector | Runs on | Reads | Writes (artifacts) |
|---|---|---|---|
| Session parser | host, after the run | `session.jsonl` of the main session and every subagent session | `telemetry/session-summary.json` |
| Engine scraper | inference host, outside the sandbox | the engine's Prometheus `/metrics` endpoint, every 1 s | `telemetry/vllm-metrics.jsonl` |
| Engine log watcher | inference host | engine log | `logs/engine.log` excerpt, restart and OOM events |
| Relay log | build host | relay connection opens, closes, mid-stream drops | `logs/relay.log` |
| GPU sampler | inference host | `nvidia-smi --query-gpu=timestamp,index,power.draw,memory.used,utilization.gpu --format=csv -lms 1000` | `telemetry/nvidia-smi.csv` |

- The engine scraper and the GPU sampler run outside the sandbox, so the agent cannot change their output.
- The metric names the scraper reads (for example prompt-token, generation-token, preemption, KV-usage and
  prefix-cache counters) are recorded with their values, because names differ between engine builds.
- The engine must serve only this run during the run. `telemetry.exclusive` records whether that held. If another
  client used the engine, engine-side values are `null` with a `missing` reason.

### 2. Wall-time split

- The timeline from `t0` to `t_end` is cut into 100 ms ticks.
- Each tick gets one class, in this priority order: `decode` (a request of this run is generating), `prefill` (a
  request of this run is in prefill), `tool` (a tool call is open in `session.jsonl`), `idle` (none of these).
- Request phases come from the engine's per-request timing where the build exposes it; otherwise from the relay
  stream (first byte marks the end of prefill).
- `telemetry.wall_split_s = {prefill, decode, tool, idle}`. The four sum to `wall_s` within one tick per class.
- `telemetry.busy_s` gives the unprioritised totals as well, because subagents can overlap.
- The classifier has a version, `telemetry.split_version`, so a later classifier can recompute the split from the
  stored raw files.

### 3. Tokens and requests

| Field | Content | Source |
|---|---|---|
| `tokens.input`, `tokens.cache_read`, `tokens.cache_write`, `tokens.output`, `tokens.reasoning` | Totals, main session plus subagents | session.jsonl; engine counters as a cross-check |
| `tokens.prefill_computed` | Prompt tokens the engine actually computed | engine |
| `tokens.prefill_cached` | Prompt tokens served from the prefix cache | engine |
| `cache_hit_rate` | `prefill_cached / (prefill_cached + prefill_computed)` | engine |
| `requests` | Count, and per request: start, first token, end, prompt tokens, output tokens | engine or relay |
| `turns` | Per turn: TTFT, prefill tokens computed and cached, decode tok/s | derived from the above |
| `peak_context_tokens` | The largest prompt of any request | engine or session.jsonl |

### 4. Events

| Field | Content | Source |
|---|---|---|
| `compactions` | Count and timestamps | session.jsonl |
| `subagents` | Count, and per subagent: role, start, end, tokens | session.jsonl |
| `preemptions` | Count | engine counter |
| `kv_peak_fraction` | Peak KV cache use, 0 to 1 | engine gauge |
| `engine_restarts` | Count and timestamps | engine log watcher |
| `oom_events` | Count | engine log watcher, kernel log |
| `relay_drops` | Connections closed mid-stream | relay log |

`engine_restarts`, `oom_events` and `relay_drops` are the infra evidence RFC-0003 uses to charge an end to infra.

### 5. Energy

- `energy.card_j` per card and in total: the trapezoid integral of `power.draw` over `t0` to `t_end`.
- `energy.card_kwh`: the total in kWh.
- `energy.idle_w`: each card's mean power over 60 s before Prepare, so a reader can see the share above idle.
- This is card energy only. Host CPU, memory and fans are not measured, and the record says so.

### 6. Cost

- `cost_usd` comes from the provider's usage report for API systems, with `cost_source: "provider"`, or from omp's
  session usage with `cost_source: "omp"` when the provider gives none.
- For local systems `cost_usd` is `null` with `cost_source: "local"`. Never 0. Energy stands beside it. How cost
  and energy are shown is RFC-0030.

### 7. Sources and the null rule

- Every telemetry value carries its source in a parallel `sources` map, for example
  `"tokens.prefill_computed": "vllm"`.
- When two sources disagree, the engine or the provider wins over omp's own report (security). The disagreement is
  kept as `telemetry.cross_checks`.
- A value that was not measured is `null` with a `missing` entry (RFC-0002).

## What ships it

- The first Inkling-2-Mini record of task 1 has a full `telemetry` block with `sources`.
- `wall_split_s` sums to `wall_s`.
- `energy.card_kwh` is filled from `power.draw`.
- Token totals from `session.jsonl` and from the engine agree, or the difference is explained in `cross_checks`.
- `engine_restarts`, `oom_events`, `relay_drops` and `preemptions` are filled with a number, even when it is 0
  because the counter was read and showed none.

## Comparability note

Telemetry describes a run; it does not change its time. Adding a metric is a MINOR change and can be computed for
stored runs from the raw files in their manifest. A new split classifier is labelled by `split_version`; splits
from different classifier versions are not compared. Card energy compares only on the same inference hardware and
driver, which the `time_key` already requires.

## Dissent

- **architecture** wants one more measure here: "time to first working version computed offline from shadow
  snapshots". The synthesis does not put it in this RFC; DESIGN.md's `first_working_s` and the time-lapse move to
  RFC-0017 (capture). The synthesis lists the metric as architecture's dissent.
- **security** wants telemetry that the agent cannot write: "capture every model request and response at the relay
  or an omp auth-gateway outside the container". Here the engine scraper and GPU sampler are outside the sandbox,
  but `session.jsonl` is still agent-writable. The tamper-evident capture is RFC-0016 in 0.4.

## Open questions

1. Which per-request timing the pinned engine build exports, and whether the relay stream is precise enough as a
   fallback for the prefill/decode boundary.
2. Prefill and decode speed at 150k-256k context are unmeasured. The 214 tok/s figure is a whole-window average,
   not a peak rate.
3. Whether a 1 s scrape and a 1 s power sample are fine enough for multi-hour runs and short turns.
4. Whether `reasoning` tokens are reported separately for Inkling at all.

## References

- Synthesis: Conditions, 0.1 RFC-0006; Dissent (architecture); Evidence gaps (variance, prefill and decode at
  150k-256k).
- Lenses: architecture (RFC-0007 Process and serving telemetry of its numbering); delivery (RFC-005 Process and
  serving telemetry); product (RFC-0007 Completion-time and stability record); security (RFC-002 telemetry sources);
  dissent (Key evidence on output tokens and wall time).
- Prior art: §1b "Cost", "Time"; §1e "Charts", "Time per task"; §5 row 7.
