# W2 telemetry (RFC-0006): stopped for the Go port

The Python work stops here, as the lead asked. It stays on branch `feat/telemetry` as a reference:

| Commit | Content |
|---|---|
| `c4a9a56` | serving/inkling-relay.py |
| `2675737` | runner/telemetry |
| `fd02ca7` | tests |
| `aecdec0` | `wip(python):` READMEs, progress kv |

The first three commits predate the stop, so they lack the `wip(python):` prefix.

Current state:
- The worktree is clean.
- Nothing of mine is running, on bench-host or in gpu-workbench, and the GPU is idle.
- I started no hc terminals.
- I sent no model requests.
- The `inkling-relay` unit was not touched; the old relay is still the one running.

Read `runner/telemetry/README.md` first. It holds the interface, the fields, the sources, split v1, the exclusivity
rule and the artifacts. `serving/README.md` has the relay options and the command that switches the unit.

## 1. Where the RFC text and reality disagree

### Engine: vLLM 0.34.1rc1.dev230+g54b5e7fa6, unit serve-agent

- **RFC-0006 §2: there is no per-request timing.** `/metrics` has only histograms (TTFT, e2e and so on).
  Request phases have to come from the relay stream (open question 1).
- **What "first byte" means.** uvicorn sends the response headers as soon as the request arrives, before prefill.
  The end of prefill is therefore the **first body byte** (the first SSE chunk), not the first response byte.
- **RFC-0003 §8 item 2: the prompt-token counter does not rise during prefill.** This build counts prompt tokens,
  and `iteration_tokens_total`, only when a request's first output token comes out
  (`v1/metrics/stats.py: update_from_output`, `is_prefilling`). During a long chunked prefill no token counter
  moves. Progress has to be read from `num_requests_running >= 1`, or from `kv_cache_usage_perc` rising.
- **Metric names.** After dropping the `engine` and `model_name` labels:
  - `vllm:prompt_tokens_total` and `vllm:prompt_tokens_cached_total`;
  - `vllm:prompt_tokens_by_source_total{source=local_compute|local_cache_hit|external_kv_transfer}`;
  - `vllm:generation_tokens_total`;
  - `vllm:iteration_tokens_total` (a histogram; use `_sum`, which is computed prefill plus generation);
  - `vllm:num_preemptions_total`;
  - `vllm:kv_cache_usage_perc`, which is a **0-1 fraction** despite its name;
  - `vllm:num_requests_running` and `vllm:num_requests_waiting`;
  - `vllm:request_success_total{finished_reason}`;
  - `http_requests_total{handler,method,status="2xx"}`;
  - `process_start_time_seconds`;
  - `vllm:cache_config_info` (labels hold `kv_cache_size_tokens=277692`).
  - Every vllm series also has a `_created` twin, which should be dropped.
- **`request_success_total` undercounts.** It showed 172 against 185 chat-completion POSTs and 185 TTFT
  observations, with `finished_reason=abort` at 0. Exclusivity must therefore count `http_requests_total` POSTs.
  That counter counts a request when its response completes.
- **Scrape cost.** Every `/metrics` scrape adds one uvicorn access line to `/models/logs/serve-agent.log`
  (~60 B/s at 1 s).
- **Engine log format.** uvicorn access lines carry no timestamp. vLLM lines read `INFO MM-DD HH:MM:SS`: UTC, no
  year, 1 s resolution. The host has to stamp each line when it receives it.
- **Restart markers.** Each start prints `non-default args:` and `vLLM API server version`.
- **Keep-alive.** uvicorn's keep-alive is ~5 s (`VLLM_HTTP_TIMEOUT_KEEP_ALIVE`), so omp probably reconnects
  after every tool gap. This was not confirmed with real omp traffic.

### Restarts and OOM

- **The brief names `ActiveEnterTimestampMonotonic`.** With systemd 255 in the container, `systemctl show
  --timestamp=unix` gives `@epoch` values, so I read `ActiveEnterTimestamp` instead, along with `InvocationID`,
  `ExecMainPID`, `NRestarts`, `Result` and `LoadState`.
- **`NRestarts`** counts only systemd's own automatic restarts, not manual ones. A restart is detected from
  `process_start_time_seconds`, `InvocationID` or `ExecMainPID` instead.
- **RFC-0006 §4, the kernel log for OOM.** `dmesg` in the container is denied (`dmesg_restrict=1`), and the gpu-host
  host is off-limits. Only bench-host's `journalctl -k` is readable, because the user is in group `adm`. That covers
  OOM kills of omp, the relay or the jail, but not of the engine host.

### Tokens

- **RFC-0006 §3 makes session.jsonl the source and the engine a cross-check; the brief says the engine wins.** I
  followed the brief: the engine wins when `exclusive`, and session.jsonl is used otherwise. The lead should
  settle this in the RFC.
- **`cacheWrite` is always 0 in omp**, because the OpenAI-compatible API reports no cache writes.
  `tokens.cache_write` is therefore null with a reason, not 0.
- **Reasoning tokens (open question 4): yes, they are reported.** vLLM puts
  `usage.completion_tokens_details.reasoning_tokens` in the stream, since a reasoning parser is set. omp's
  `reasoningTokens` appears only when it is non-zero, so an absent field means 0.

### The split

- The RFC has the split come from engine timing, else the relay. I used relay, then session.jsonl (omp's
  `timestamp`/`ttft`/`completedAt`, ms precision, but agent-writable), then 1 s counter deltas.
- The RFC allows the parts to miss `wall_s` by up to one tick per class. My last tick is partial instead, so they
  sum to `wall_s` exactly.
- **KV peak (open question 3).** With 1 s sampling of the gauge, a spike shorter than 1 s can be missed.

### session.jsonl format, omp 19.2.1

- **Request timing.** On an assistant message, `timestamp` is the request start (ms). `ttft` and `duration` are in
  ms, and `completedAt` is in ms. `responseId` equals vLLM's SSE `id` (`chatcmpl-…`), which is how relay records
  join to turns.
- **Usage.** It reads `{input, output, cacheRead, cacheWrite, cost, reasoningTokens?}`. `input + cacheRead` equals
  `contextSnapshot.promptTokens`, which held for 93 of 93 real requests.
- **`model_usage` entries** (the title call and other side calls) are model requests too. They must be counted,
  or exclusivity fails.
- **Tool intervals** run from `tool_execution_start` to `toolResult`. Compactions are `compaction` entries.
- **Subagents.** A subagent's session is at `<session path without .jsonl>/<AgentId>.jsonl`, and nesting repeats
  that pattern. `session_init.agent` is the subagent's role. `__advisor*.jsonl` are advisor transcripts.
- **Files in the session directory that are not sessions:** `changes.jsonl`, `*.bak` and
  `.<name>.jsonl.lock.os`. A file counts as a session only when it has a `session` header line.
- **Directory names** are the encoded cwd and start with `-`. Shell globs and `cat` need `--`, or use `find`.
- **Stop reasons** seen in real data: `toolUse`, `stop`, `aborted`.

### Not in my scope

I did not exercise omp flags, omp config keys, bwrap mounts or `hc send`, so I have no findings there. One `hc`
detail: `hc ls` prints JSON, `{terminals:[{address, name, parent, state, status, …}]}`, and `parent` is the
reliable way to find your own children.

## 2. Tested, and what worked

| Test | Result |
|---|---|
| Unit suite: `cd runner/telemetry/tests && python3 -W error::ResourceWarning -m unittest` | **34 tests OK.** Split and energy, readers, the session parser on a sanitized real session, `summarize`/`infra_evidence` on synthetic runs (clean, foreign client, restart + OOM + failed health check + relay drop, engine-wins disagreement, no relay log, no collectors), the relay against a fake engine (SSE timing, usage, id, drop vs abort, stats file, SIGTERM), and the collector lifecycle in local mode with a fake `/metrics` server and a fake nvidia-smi. Every block was validated against W1's `measurements-1` telemetry schema, and every null had a `missing` entry. |
| Live probe over `incus exec` | Clock offset 4.5 ms, RTT 1.4 ms (fastest of 6 pings), 85 series per scrape. |
| Live `baseline()` | 60 s, 60 samples per card. Card 0 at 7.51 W, card 1 at 9.90 W, utilisation 0%, `idle: true`. |
| Live collectors, idle, 138 s | 140 scrapes with 0 errors on one kept-alive connection. 276 nvidia-smi rows. The engine log stream gave backlog plus live tail. Counters stayed flat (generation 54653, prompt 2392579, preemptions 0, KV 0), so no W1 smoke activity was visible in that window. |
| Collector cleanup | When the parent was killed mid-run, nothing was left on the host or in the container: each remote command exits when its stdin closes. Keep this design: no files and no units in the container. |
| Relay v2 on spare port 18011, over the real `incus exec` path, GET only | The first request took 101 ms (incus exec pump start). Keep-alive requests took ~1.3 ms. `req`/`close` records were correct, and SIGTERM produced `relay_stopping` and then `relay_stop`. |
| Session parser on all 13 real inkling sessions | 123 requests, 85 tools, 0 malformed lines, 0 failures, 0.01 s. The real data has **no subagent sessions and no compactions**, so those paths are tested on synthetic fixtures only. |
| `summarize` on a real session (a10) | Split: prefill 7.7, decode 94.73, tool 11.3, idle 0.1, summing to 113.83 s = `wall_s`. |

## 3. Left unfinished

- **The live end-to-end test (d) was stopped by this STOP.** `baseline` and `start` ran live, but `stop()` and
  `summarize()` never ran on live collector data; only the local-mode lifecycle test covers them.
- **The relay has never carried a real streaming completion** (no model requests were allowed). The usage and id
  capture and the first-body-byte timing are tested only against the fake engine.
- **The `inkling-relay` unit was not switched.** The command is in `serving/README.md`. Until the switch,
  `relay_drops` is null and the split falls back to session.jsonl.
- **No integration with W1's runner**, and no relay-drop infra test inside a real run.
- **Never observed:** a real engine restart, an OOM, or a foreign client during a window.
- **Not confirmed:** omp's reconnect behaviour against the ~5 s keep-alive.
- **Not done:** I never sent W1 the null-path convention (`telemetry.requests.items[3].first_token`, with indices).
  It is in the README.
