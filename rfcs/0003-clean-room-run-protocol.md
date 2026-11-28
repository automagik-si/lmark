# RFC-0003: Clean-room run protocol

- **Status:** Accepted (2026-11-28, lmark Lead under the owner's delegation; the owner can veto)
- **Version:** lmark/0.1 "First light"
- **Prerequisites:** RFC-0002
- **Decisions:** [2 and 6 · Launch mode and paid-build cap](README.md#decisions-2026-11-28). Open question 1 concerns the scripted runner.

## Summary

A scripted runner, reused from `agentbench.py`, runs each task the same way. It copies a fresh omp profile from a
pinned template, does all startup work before the timer, starts omp under `hc` with pinned flags, delivers the
prompt byte-identical, and times the run from prompt delivery to the first idle turn end with no background jobs.
Every run ends in one of six states. A stall watchdog ends only a run that makes no progress at all; it is not a
time limit.

## Motivation

- The stage-1 command at DESIGN.md:50 (`omp --profile <system> --model <model>`) leaves out flags the working
  driver needs. `agentbench.py:271` runs `hc run --no-parent --no-notify ... omp --profile inkling --offline
  --auto-approve`. Without `--auto-approve` the first tool approval blocks a run that gets no human input. The
  thinking level is part of the system and is not in the command either (delivery).
- A run has no defined end. `hc wait` checks in after 180 s by default and also ends on blocked or error.
  `agentbench.py:106-129` waits in 60 s slices and counts done, blocked, error, or idle after the turn advanced as
  the end (delivery, product).
- The prompt is not sent unchanged. `hc send` wraps the text in `<hc from="t…">…</hc>` while herdr notes are on,
  and no herdr-core `config.toml` exists, so notes are at their default. The sender id changes per run, so runs get
  different bytes (all five lenses).
- omp does model work of its own. A profile's first start asks a setup question, runs an "Optimizing skills 27"
  pass through the model and shows a splash. Sessions get auto-generated titles. The system prompt is about 13k
  tokens (architecture, delivery).
- The profile carries state from run to run and loads host inputs: `agent.db`, `history.db` (`history_fts`,
  `session_recaps`), 2.1 MB of earlier sessions, and `skill-descriptions.db` with 28 cached host skills, one of
  them a brand skill ("Before logo/mark, colour, type/fonts, UI surfaces, pages..."). A brand skill favours the
  "fidelity to the brand" criterion (PROMPT.md:67) (dissent, product).
- The inkling profile is not local-only: `models.offline=false`, `models.noSpotlight=false`, a cloud spotlight URL,
  `web_search.enabled=true`, `providers.webKeyless=true`, `telemetry.otlpExportEnabled=true`. `omp --help` says
  `--offline` "is not a network firewall" (security).
- An LLM orchestrator makes the pipeline itself nondeterministic. The state file records driver bugs: `--json`
  placed after the program, and a loop because `hc get` returns status as `{app, state}` (architecture).
- The relay opens one `incus exec` pump per connection, and Incus has stalled for over 60 s under IO pressure on
  the build host before. With no liveness rule and no infra class, a vLLM crash or a relay drop is charged to the
  model (architecture, delivery, dissent).
- AA measures agent wall time without environment startup or the verifier (prior art §1b). Harness wrappers
  distort results: a structured-output wrapper cost +12.98 to +88.76 Arena points (prior art §6, pitfall 8).

## Specification

### 1. The runner

- `runner/lmark.py`, Python 3 standard library, derived from `agentbench.py`. It makes no model calls and takes no
  decision from model output except end-state detection.
- Commands:

| Command | Does |
|---|---|
| `lmark prepare --task 01-viewer --system <system-id>` | Creates the run directory, the sandbox (RFC-0005), the workspace from the starter files, and a fresh profile; runs the warm-up |
| `lmark run <run-id>` | Build: starts omp, delivers the prompt, waits, ends the run |
| `lmark record <run-id>` | Collects artifacts, writes `measurements.json` and `manifest.json`, runs `lmark validate` (RFC-0002) |
| `lmark go --task 01-viewer --system <system-id>` | `prepare`, `run` and `record` in order |

- `--system null` runs the null agent (section 10).
- `systems/<system-id>.json` names the model, the thinking level, the profile template and the serving setup.

### 2. Profile template

- `profiles/<template-id>/` in the lmark repo holds `models.yml` and `config.yml`. Its git commit is recorded as
  `harness.profile_template`.
- All 12 roles are pinned to the system's model.
- Settings (key names as the security lens read them with `omp config get`; confirm on the pinned binary):
  `models.offline: true`, `models.noSpotlight: true`, `web_search.enabled: false`, `providers.webKeyless: false`,
  `telemetry.otlpExportEnabled: false`, `tools.approvalMode: yolo`.
- No skill directories, MCP servers, extensions or rules.
- Each run copies the template into a new, empty profile directory inside the sandbox. No `agent.db`, `history.db`,
  sessions or `skill-descriptions.db` from any earlier run exist in it.

### 3. Prepare and warm-up (outside the timer)

1. Copy the template into the run profile.
2. Start omp with the run flags (section 4) and no message.
3. Wait until the splash and any first-start work end and omp is idle.
4. If a setup question appears, stop: the template is wrong. Fix the template so that no question appears; do not
   answer it per run.
5. Any model request made during warm-up is recorded as `usage.prepare_usage` and excluded from usage and time.
6. Hash the profile (`harness.profile_sha256`, `harness.profile_files`).

### 4. Flags

The exact argv inside the sandbox:

```
omp --profile <run-profile> --model <model> --thinking <pinned level>
    --offline --no-spotlight --no-judge
    --auto-approve --approval-mode yolo
    --no-skills --no-context-files --no-extensions --no-rules
    --no-title --no-prewalk
    --session-dir <session dir>
    "<prompt text>"
```

- All of these flags exist in omp 19.2.1 (`omp --help`). `--no-spotlight` and `--no-judge` come from the security
  lens; the synthesis lists spotlight off.
- Not passed: `--advisor` (off), `--max-time` (no time limits), `--max-cost` (local Inkling only; paid builds apply RFC-0028),
  `--no-lsp` (LSP stays as omp ships it).
- The `hc` launch, from the host:
  `hc run --bg --no-parent --no-notify --name lm-<run> --label lmark=<run-id> --json -- <sandbox exec> omp …`.
  `--json` goes before the program, not after it. RFC-0005 defines the bubblewrap prefix for first light and the disposable-container prefix for official runs.

### 5. Prompt delivery

The prompt must reach the model byte-identical to `tasks/01-viewer/PROMPT.md`. Two paths, tried in this order:

| Path | `prompt.delivery` | How |
|---|---|---|
| A | `initial-message` | After warm-up, omp exits and starts again with the prompt text as the positional message argument (passed as one argv element, not as `@file`) |
| B | `hc-send-notes-off` | The warm-up session stays open; herdr notes are off for the bench terminal; `hc send --if idle <terminal> "<prompt text>"` |

- Check: the sha256 of the text of the first user message in `session.jsonl` must equal `prompt.source_sha256`.
  No normalisation is applied.
- If it does not match, the runner stops omp within seconds of delivery and ends the run as `infra-fail` with
  `end_reason: "prompt-mismatch"`.
- Which path works is tested in 0.1 (Open questions 2 and 3). The record states the path used.

### 6. Timing

| Point | Definition |
|---|---|
| `t_prepare_start` | The runner starts Prepare |
| `t0` | The timestamp of the first user message in `session.jsonl`; the runner's own delivery time and the clock skew are recorded beside it |
| `t_end` | The end of the first assistant turn after which omp is idle (hc reports idle and the turn advanced) and no background job is running. An idle turn end with background jobs running does not end the run |
| `wall_s` | `t_end - t0` |

Prepare, warm-up, record, preview and any scoring are outside `wall_s`.

### 7. End states

| `end_state` | Meaning | Detected by | `charged_to` |
|---|---|---|---|
| `done` | Idle turn end, no background jobs, no open question | hc status and `session.jsonl` | system |
| `blocked` | omp waits for human input (a question or dialog) | hc status `blocked` | system |
| `error` | omp reports an error and stops | hc status `error`, omp error event | system, or infra if infra evidence exists |
| `exited` | The omp process exited | hc status, exit code | system, or infra if infra evidence exists |
| `stalled` | The watchdog fired (section 8) | runner | system, or infra if infra evidence exists |
| `infra-fail` | Engine crash or restart, OOM, relay drop, container or host failure, prompt mismatch | RFC-0006 telemetry, relay and engine logs, runner | infra |

Infra evidence is mechanical. Within the 120 s before the end, any of these holds: the engine restarted, the engine
health check failed, the relay logged a connection dropped mid-stream, or the sandbox or host reported a failure.
The evidence lines are copied into `times.end_reason`. The 120 s window is a proposal.

### 8. Stall watchdog

Progress is any of:

1. an output token generated for this run (engine generation counter, or stream bytes at the relay);
2. prefill tokens processed for this run (engine prompt-token counter rising, or a request in prefill);
3. a new event in `session.jsonl`;
4. new tool output bytes;
5. a file change in the workspace.

CPU use alone is not progress. The watchdog fires when none of 1-5 happens for `stall_window_s`. It then saves the
terminal screen (`hc read`), stops omp and sets `end_state: stalled`.

- Proposed starting value: `stall_window_s = 1800`. A cold prefill of 262,144 tokens at the measured 214 tok/s
  average would take about 20 minutes (inference from the state file), but prefill counts as progress (item 2), so
  the window only has to cover gaps with no activity at all.
- After the first runs, the window is set to at least three times the longest no-progress gap seen in `done` runs.
- The window is recorded per run and changes only between speed series.

### 9. Waiting

- The runner waits with `hc wait <terminal> --timeout 60 --json` in a loop and reads status as `{app, state}`.
- This loop is the runner's own process. It is not an agent and not a person polling.

### 10. Subagents (proposal)

- omp subagents run as omp ships them (let agents run natively, prior art pitfall 8). Their roles are pinned to
  the system's model by the template.
- Every subagent session is recorded in `usage.subagents` and in RFC-0006 telemetry. Their requests count in the
  run's wall time.
- No cap. At 256k the engine fits 1.06 full-context requests, so subagent requests may queue or be preempted;
  RFC-0006 records preemptions.
- Changing this policy starts a new speed series.

### 11. Infra failures and reruns

- An `infra-fail` run keeps its run number and record and is listed with the system's runs.
- It does not count toward the system's N.
- The rerun gets the next `n` and `rerun_of`. Every infra failure and rerun is listed in the release note
  (RFC-0001).

### 12. Null agent

`--system null` runs the same Prepare, sandbox and launch, but starts a null program instead of omp. The null
program writes the message it received to a file (for the byte check), writes nothing to the workspace, and exits
0. Expected record: `end_state: exited`, `charged_to: system`, a complete record that validates, and a failed
preview or gate because `lmark.json` is missing (RFC-0007, RFC-0008).

## What ships it

- The null-agent dry run gives a complete, valid record that fails the gate (0.1 ship test).
- One Inkling-2-Mini run of task 1 ends in a defined end state with a valid record and `prompt.match: true`.
- No model request between Prepare and `t0` is counted in `usage`.
- Watchdog tests on a small task, never task 1: an agent paused with `SIGSTOP` ends as `stalled` under a short test
  window; a long cold prefill does not.
- Infra test on a small task: stopping the relay mid-stream ends the run as `infra-fail`.
- Both delivery paths are tried, and the record names the one used.

## Comparability note

The protocol is part of the `time_key` through the harness block (argv, switches) and the runner commit. A change
to the flags, the delivery path, the definitions of `t0` or `t_end`, the stall window or the subagent policy starts
a new speed series. Times from different series do not compare. The agentbench small-task runs used another
protocol and compare with nothing here.

## Clarifications at acceptance (2026-11-28)

- **Runner language: Go, not Python.** The owner, 2026-11-28: "tava pensando em go, mas so se valer a pena, n gosto
  de python". The lmark Lead judged it worth it before first light: the runner, record, validator, jail checks,
  telemetry and relay become one Go module (`automagik.si/lmark`, Go 1.26) built as static binaries
  (`CGO_ENABLED=0`), so the same `lmark` binary runs on the build host and inside the jail (sandbox-check, null agent)
  with no runtime mounted. Section 1's `runner/lmark.py` reads as `cmd/lmark`. It stays derived from `agentbench.py`
  in behaviour. Switching now keeps the runner commit stable for the 0.2 speed series. The task-1 fixture tools and
  `lmark_reference.py` stay Python for now; the 0.3 scorer (RFC-0014) decides the reference implementation's language.

## Dissent

- **architecture** treats the runner as something other than the harness the owner ruled out, and says so as an
  assumption: "Stages need a scripted runner, which is not an agent harness." And: "Unverified: whether the owner
  counts a scripted benchmark runner that drives hc as the 'custom agent harness' he ruled out. This assessment
  treats a runner and a harness as different things." The synthesis records this as architecture's position; the
  owner has not confirmed it.
- **dissent** accepts a recorded wrapper instead of byte-identical delivery: "herdr notes are off, or the wrapper is
  recorded as part of the prompt." The synthesis requires byte-identical delivery.
- **dissent** puts the hidden assets in this step: "The workspace, hidden set and probes sit outside any path the
  agent can read." In this roadmap that is RFC-0004 (hidden set off the build host) and RFC-0005 (sandbox).

## Open questions

1. Does the owner count this runner as the "custom agent harness" he ruled out? Not one of the eight decisions;
   the roadmap follows architecture's reading until he says otherwise.
2. Does `omp "<text>"` store the text byte-identical as the first user message, and does a restart after warm-up
   trigger any model call before `t0`?
3. Can herdr notes be turned off per send, and under which config key? Does a multi-line PROMPT.md paste cleanly
   through `hc send`? Only single-line tasks have been tested.
4. How the runner reads "no background jobs" from an interactive omp session.
5. Does `--offline` also stop spotlight, web search and OTLP export? The template turns them off. The official container’s egress log can check their behavior. First light uses shared networking.
6. The stall window value, and whether CPU-only tool activity should count as progress.
7. Whether subagents need a cap at 256k.
8. Reasoning effort per model (DESIGN.md open question 5) stays with the owner; the template takes it as input.

## References

- Synthesis: Consensus, items (c), (d), (e), (f); Conditions, 0.1 RFC-0003; Dissent (architecture); Evidence gaps
  (herdr wrapper, multi-line paste, what enters omp's context).
- Lenses: architecture (Key evidence on omp startup work and the wrapper; RFC-0004 Run protocol in herdr of its
  numbering); delivery (Key evidence on flags and `hc wait`; RFC-003 herdr run protocol); product (RFC-0003 Clean
  benchmark profile; RFC-0004 Byte-identical prompt delivery; RFC-0007 Completion-time and stability record);
  security (profile defaults; required omp flags); dissent (RFC-0002 Clean-room run).
- Prior art: §1b "Time"; §1a "Run settings" (API retries); §5 row 7; §6 pitfall 8.
