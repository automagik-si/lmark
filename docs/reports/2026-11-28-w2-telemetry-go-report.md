# W2 report: telemetry in Go (branch feat/telemetry-go)

State: **done**. There are 9 commits on `feat/telemetry-go` (`main..fb2de23`); nothing is pushed and the worktree is clean. The work uses the standard library only and adds no dependencies. I edited only `internal/telemetry/` and `cmd/lmark-relay/`.

## Wiring needs `Bind`: the planned one line does not compile

Go matches method signatures by type identity. `*Collector.Start` returns `telemetry.TelemetryRun`, while `runner.Telemetry` wants `runner.TelemetryRun`. So `var tel runner.Telemetry = telemetry.New(...)` fails with:

```
*telemetry.Collector does not implement runner.Telemetry (wrong type for method Start)
    have Start(string, string) (telemetry.TelemetryRun, error)
    want Start(string, string) (runner.TelemetryRun, error)
```

The generic adapter `telemetry.Bind[R]` fixes this, and the wiring stays one line in `cmd/lmark/main.go`, plus the import:

```go
var tel runner.Telemetry = telemetry.Bind[runner.TelemetryRun](telemetry.New(telemetry.DefaultConfig()))
```

I checked this against `feat/runner-go` at 5a08350, in a scratch copy of W1's tree with my `internal/telemetry` overlaid. With the `Bind` line, `CGO_ENABLED=0 go build ./cmd/lmark` and `go vet` pass. Without it, the build fails as shown above.

## What was built

**`internal/telemetry`**: the collectors and summariser of RFC-0006. The README documents the interface, the progress keys, every field with its source, split v1, the exclusivity rule, the artifacts, collector costs and configuration.
- **`Baseline`**: about 62 s of idle card power, written to `baseline.json` and `baseline-nvidia-smi.csv`, with an idle check.
- **`Start`** runs three long-lived `incus exec` streams; nothing is left in the container and no unit is created:
  - a Python scraper on one kept-alive connection to `/metrics`, every 1 s, writing delta-encoded JSONL;
  - `nvidia-smi … -lms 1000`;
  - `tail -F` of the engine log, with each line stamped on the host.

  All three exit when their stdin closes. A probe measures the clock offset (fastest of 6 pings) and reads `systemctl show serve-agent`.
- **`Progress`**: an atomic snapshot plus a read of the relay's stats file, in microseconds. Keys:
  - `engine_prompt_tokens`, `engine_generation_tokens`: counters, folded across engine restarts.
  - `engine_requests_running`.
  - `relay_bytes`.
  - Added: `engine_requests_waiting`, `engine_kv_usage_ppm`, `engine_kv_rise_ppm`, `relay_requests`.
- **`Stop`**: idempotent, and takes about 1 s. It closes the collectors' stdin, kills the process group after 8 s, copies the relay log written since `Start`, and writes `collectors.json`.
- **`InfraEvidence`** produces RFC-0003 section 7 lines:
  - engine restart: a change in `process_start_time_seconds`, `InvocationID` or `ExecMainPID`, or a start line in the log;
  - unit not active;
  - failed `/metrics` scrapes;
  - fatal engine log lines;
  - relay drop, relay restart or pump error;
  - CUDA OOM, `Result=oom-kill`, or a kernel OOM kill on the build host;
  - container unreachable.
- **`Summarize`**: the block with the exact RFC field names, and a `missing` entry with a specific reason for every null (`telemetry.requests.items[3].first_token` style). It writes:
  - `session-summary.json`;
  - `telemetry-detail.json`;
  - `logs/engine.log` (t0 - 120 s to t_end + 5 s).
- **Exclusivity rule**: exclusive when the increase of POSTs in `http_requests_total` over [last sample ≤ t0, first sample ≥ t_end + 1 s] is no more than the session requests starting in [t0 - 1 s, t_end], and nothing was running or waiting at t0.
  - When exclusive, engine values win and session.jsonl is the cross-check.
  - Otherwise, engine-side values and energy are null with the reason, and tokens come from session.jsonl.
- **Split v1**:
  - 100 ms ticks, priority decode > prefill > tool > idle; the last tick is partial, so the four parts sum exactly to wall_s.
  - Phases come from the relay's `t_first_body` (ms resolution), else from 1 s engine counters (exclusive runs only), else from session.jsonl. Tool time comes from session.jsonl.
  - Cross-checks compare the tick split with an exact split and carry stated tolerances.
- **Energy**: trapezoid integral per card with interpolated edges. It is null when there is a gap over 10 s or the samples miss an end of the window by more than 3 s. `idle_w` comes from the baseline. Card energy only, and `energy.scope` says so.
- **`Bind[R]`**: the adapter described above.

**`cmd/lmark-relay`**: the Go port of `inkling-relay.py`, written by a subagent and reviewed by me.
- Same address (127.0.0.1:18000), and the same per-connection `incus exec` pump: the PUMP string is byte for byte the same, pinned by a SHA-256 test.
- JSONL log of these events:
  - `relay_start`, `open`;
  - `req`, with `t_start`, `t_sent`, `t_resp`, `t_first_body`, `t_end`, the response id, usage, `finish_reason` and `sse_done`;
  - `close`, `drop`, `abort`, `unparsed`, `pump_error`, `relay_stopping`, `relay_stop`.
- A 128-byte stats file (`LMRELAY1`) that `Progress` reads.
- It reopens its log if the log is moved aside.
- `cmd/lmark-relay/README.md` has the options, the events and the switch procedure.

## Test evidence

Toolchain: `export GOTOOLCHAIN=local PATH=$HOME/go/pkg/mod/golang.org/toolchain@v0.0.1-go1.26.9.linux-amd64/bin:$PATH`, run from the worktree.

```
$ gofmt -l cmd internal                      -> (nothing)
$ go vet ./...                               -> clean
$ go test -race -count=1 ./...
ok  automagik.si/lmark/cmd/lmark-relay      8.433s
ok  automagik.si/lmark/internal/telemetry   7.109s
$ CGO_ENABLED=0 go build -o bin/ ./cmd/...   -> bin/lmark-relay, statically linked
```

The `internal/telemetry` tests are 19 passing tests plus the opt-in live test, which is skipped by default:
- **(b) Real omp sessions:** `TestRealSessions` covers every session in `~/.omp/profiles/inkling/agent/sessions/` and the agentbench copies. Result: `14 session files, 145 requests (37 model_usage), 98 tool calls, prompt snapshot match 107/107`. The count grew from 13 files during the day because the owner's hand session arrived.
- **(c) Synthetic runs (60 s each).** Every block is validated against the telemetry schema copied from `feat/runner-go` 5a08350, and every null must have exactly one specific reason. The scenarios:
  - exclusive with a relay log: split, engine-wins tokens, reasoning cross-check disagreement, energy 6600 J, KV peak;
  - a foreign client (not exclusive);
  - restart, OOM, two failed scrapes and a relay drop, found by `InfraEvidence` (and nothing outside the window);
  - session only, with no collectors;
  - no data at all;
  - subagents and compactions.

  Units cover the split (including the exact sum at epoch scale), energy, metric deltas and resets, the CSV, engine-log and stats readers, and the relay log format. `TestRelayLogFromGoRelay` parses a log written by `bin/lmark-relay` itself against a fake SSE engine: a complete stream, a server cut and a refused upstream.
- **Lifecycle, local mode** (`TestLifecycleLocal`): the real container-side scripts run with the host's python3, against a fake `/metrics` and a fake `nvidia-smi`. It calls Baseline, Start (through `Bind`), Progress (relay stats included), Stop twice, Summarize and InfraEvidence. It leaves no collector killed or still running.
- **`cmd/lmark-relay`**: 20 top-level tests (plus subtests) pass under `-race`. They cover:
  - streamed SSE timing, keep-alive and framing variants;
  - server drop, client abort and shutdown, over TCP and over the real PUMP;
  - garbage traffic, a pump killed after 3 s, a pump that cannot start, and a real SIGTERM with `prev` taken from the stats file.

  The subagent also ran a live GET-only check on port 18011 through the real `incus exec`: three single-request connections and one keep-alive connection, 5 requests in all, 434 B up and 2072 B down, matching the stats file; SIGTERM gave exit 0.

**(a) and (d) Live, against gpu-workbench, sending no model request myself.** The command was `LMARK_TELEMETRY_LIVE=1 LMARK_TELEMETRY_LIVE_DIR=<dir> LMARK_TELEMETRY_LIVE_WINDOW_S=<s> go test -run TestLiveIdleWindow -v -timeout 15m ./internal/telemetry`.

Run 1: 150 s idle, 18:50:17 to 18:52:47 UTC.
```
baseline took 61.6 s
progress start/end: engine_prompt_tokens=2392579 engine_generation_tokens=54653 running=0 kv=0 relay_bytes=nil
exclusive=true restarts=0 oom=0 drops=<nil> preemptions=0 kv=0 kwh=0.000719499; 6 missing; evidence []; stop 0.8 s
```
- Energy: 1109.1 + 1481.1 J, about 17.3 W in total, matching the baseline idle of 7.46 + 9.80 W.
- Every field is filled or null with a reason. The six nulls:
  - `tokens.cache_write`: not reported by the API;
  - `tokens.reasoning`: no request;
  - `cache_hit_rate`: no prompt tokens;
  - `requests`;
  - `peak_context_tokens`;
  - `relay_drops`: the old relay does not log.

  Of these, `requests` became `{count: 0, items: []}` in a fix found by this run. Two other fixes came from it: the tick durations were 0.14 ms short over 150 s, and cross-check tolerances were added.

Run 2: 240 s window. This was the free foreign-client test, because the owner was using seat-235ed3 at the time.
```
progress start: engine_prompt_tokens=2472172 engine_generation_tokens=55667 ... engine_kv_rise_ppm=0
progress end:   engine_prompt_tokens=2726784 engine_generation_tokens=58932 ... engine_kv_rise_ppm=1294812
exclusive=false restarts=0 oom=0 drops=<nil> preemptions=<nil> kv=<nil> kwh=<nil>; 14 missing; evidence []; stop 0.9 s
```
- Missing reasons read, for example, `engine not exclusive during the run: the engine served 16 requests in the window, the run's sessions made 0`.
- Energy reads `card energy includes another workload`.
- The cross-check `requests.count` has `{'omp': 0, 'vllm': 16}`, marked disagree.
- The split sum agrees exactly: 240.001059 against 240.001059.

**W1 activity:** W1 smoke requests were in the engine log at 18:22 UTC. Between my two live runs, the counters moved by +79 593 prompt and +1014 generation tokens, from W1 or the owner. I depended on neither.

**Measured collector cost:**
- Engine scrape: about 6 ms per scrape in the container. `vllm-metrics.jsonl` writes 36 B per idle second plus a 5 KB full line every 60 s, about 200 B/s idle and about 410 B/s with traffic.
- `nvidia-smi.csv`: about 100 B/s.
- One uvicorn access line per scrape is added to `serve-agent.log`, about 60 B/s.

## Relay switch (for the lead, between runs; I did not run it)

```sh
cd ~/lmark && CGO_ENABLED=0 go build -o bin/lmark-relay ./cmd/lmark-relay   # after the merge
systemctl --user stop inkling-relay
systemctl --user reset-failed inkling-relay 2>/dev/null || true
systemd-run --user --unit=inkling-relay -p Restart=on-failure -p KillMode=mixed \
  ~/lmark/bin/lmark-relay 18000 8000 \
  --log /home/user/.local/state/inkling-relay/relay.jsonl \
  --stats /home/user/.local/state/inkling-relay/relay.stats
curl -s 127.0.0.1:18000/v1/models   # then a relay_start line with "version":"go-1" followed by open/req/close
```

- `KillMode=mixed` makes SIGTERM reach only the relay, so connections in flight are logged as relay-side drops rather than server drops.
- Rollback: the same stop and reset-failed, then `systemd-run --user --unit=inkling-relay -p Restart=on-failure /usr/bin/python3 ~/ops-notes/gpu-workbench/inkling-relay.py 18000 8000`.
- The log and stats paths are the telemetry defaults, so no configuration is needed.

## Open issues

1. **Wiring needs `Bind`** (above). This is the only change at merge.
2. **Until the relay is switched:**
   - `relay_drops` is null with a reason;
   - the split comes from 1 s engine counters (exclusive runs) or from session.jsonl timing;
   - `Progress().relay_bytes` is nil.

   Task 1 should run after the switch.
3. **Watchdog during a long prefill.** This vLLM build moves no token counter until a request's first token comes out, and the relay sees no body bytes during prefill either. W1's watchdog should count a rise of `engine_kv_rise_ppm`, or `engine_requests_running >= 1`, as progress. Run 2 shows `engine_kv_rise_ppm` moving.
4. **Kernel OOM on the inference host is not observable** (`dmesg_restrict=1` in the container; gpu-host is off-limits). The engine log, systemd and the build-host journal cover the rest.
5. `kv_peak_fraction` is sampled at 1 s, so shorter spikes can be missed.
6. **Relay log moved aside during a run.** The relay reopens the path, and `Stop` copies from the offset noted at `Start` with an inode check. That path is not live-tested, so rotate between runs only.
7. **Relay choices the lead may want to overrule:**
   - the 3 s pump kill timer starts when the down direction ends, as in Python;
   - an unparsed response direction gives no drop or abort;
   - the framer is stricter than Python's (it rejects garbage, accepts bare LF, stops parsing after a 101);
   - `pump_rc` is minus the signal number;
   - `relay_start.target` reads `incus:gpu-host-os:gpu-workbench:8000`.
8. **`Baseline` blocks for about 62 s.** `Start` and `Baseline` return errors only on filesystem failure. A collector that fails to start is recorded in `collectors.json`, and its fields come out null with a reason.

## RFC and engine disagreements

The RFC files are unchanged. The engine is vLLM 0.34.1rc1.dev230+g54b5e7fa6 in gpu-workbench. Where the RFC and the engine disagree, the code follows the engine.

1. **No per-request timing from the engine** (RFC-0006 §2, open question 1). `/metrics` has only histograms (TTFT, e2e, prefill, decode, queue), and the access log has no timestamps. Request phases therefore come from the relay stream (ms), else from 1 s counter deltas, else from session.jsonl.
2. **"First byte ends prefill" has to mean the first body byte** (RFC-0006 §2). uvicorn sends the response headers when the request arrives, before prefill. The relay records `t_resp` for the headers and `t_first_body` for the first SSE chunk, and the split uses `t_first_body`.
3. **Prompt counters do not move during prefill** (RFC-0003 §8 item 2, progress from the engine).
   - `vllm:prompt_tokens_total`, `prompt_tokens_by_source_total` and `iteration_tokens_total` rise only at the first output token.
   - `vllm:estimated_flops_per_gpu_total` exists, but it is 0 because MFU metrics are off.
   - During a long prefill the signals are therefore `num_requests_running`, the KV gauge and the added `engine_kv_rise_ppm`.
4. **Token source** (RFC-0006 §3 source column). The RFC lists session.jsonl as the primary source. The brief and the lead say the engine wins when the run was exclusive. The code follows the brief and the lead, keeps session.jsonl as the cross-check, and falls back to it when the run was not exclusive.
5. **`vllm:request_success_total` undercounts.** It read 176 against 190 chat-completion POSTs and 190 TTFT observations, with abort at 0. Exclusivity therefore counts `http_requests_total{method=POST}`.
6. **`ActiveEnterTimestampMonotonic`** (named in the brief). The probe captures it, but restart detection uses `InvocationID`, `ExecMainPID` and `ActiveEnterTimestamp` (`--timestamp=unix`, epoch). These need no conversion; the monotonic value is relative to the container's boot.
7. **`NRestarts`** counts only systemd's own automatic restarts. A manual `systemctl restart` leaves it at 0, so it is recorded but not counted.
8. **The inference host's kernel log is not readable** (see open issue 4).
9. **`tokens.cache_write`** is always null. The OpenAI-compatible API reports no cache writes, and omp writes 0 for every request.
10. **`tokens.reasoning`** (open question 4): reported. vLLM puts `completion_tokens_details.reasoning_tokens` in the final stream chunk, and the relay reads it there. omp's `reasoningTokens` is the cross-check.
11. **"Within one tick per class"**: the split sums exactly to wall_s, because the last tick is partial. Against the tick-free split, each class is within half a tick per class change; `cross_checks` states the tolerance.
12. **Split fallback order**: the RFC has engine, then relay, then counters. The code adds session.jsonl as a fourth source, used when there is neither a relay log nor exclusivity.
13. **`kv_peak_fraction`** is the max over 1 s samples. `vllm:kv_cache_usage_perc` is a 0-1 fraction despite its name.
14. **Schema**: W1's `feat/runner-go` telemetry schema equals the `feat/runner-core` one, except that `sources` keys may also contain `[` and `]`. No field was added to the block. Extra detail goes to `telemetry-detail.json` and into the `sources` strings.

## Dependencies

None. Standard library only, so `go.mod` and `go.sum` are unchanged.
