# W1 (Go) report: the lmark runner, first light

Branch `feat/runner-go`, worker W1, 2026-11-28. Go module `automagik.si/lmark`, go 1.26.9, one static binary
(`CGO_ENABLED=0 go build -o bin/ ./cmd/...`) that the runner also mounts into the jail as the sandbox check and the
null agent. `gofmt -l .` is empty, `go vet ./...` and `go test ./...` pass.

## What was built

| Deliverable | Where |
|---|---|
| CLI: `go`, `prepare`, `run`, `record [--redo]`, `validate`, `sandbox-check`, `task-manifest`, `schema`; hidden `null-agent`, `jail-exec` | `cmd/lmark/main.go` |
| RFC 8785 JCS; `system_key`, `config_key`, `time_key`, `task_version` | `internal/jcs`, `internal/keys` |
| `measurements/1` JSON Schema (draft 2020-12, closed objects, every field nullable, telemetry block of RFC-0006) | `internal/schema` (generator), `schemas/measurements-1.schema.json` (= `lmark schema`) |
| Validator, all six checks of RFC-0002 section 8 | `internal/validate` |
| End states of RFC-0003 section 7 | `internal/endstate` |
| omp session reader (main, subagents, advisors; usage, requests, first user message) | `internal/session` |
| herdr calls (`--json` before `--`; `{app,state}` status; quiet wait) | `internal/hc` |
| bubblewrap jail (RFC-0005 first light) | `internal/jail` |
| In-jail sandbox check (12 checks + abstract socket names) | `internal/sandbox` |
| Null agent (RFC-0003 section 12) | `internal/nullagent` |
| Serving block and inference host from the engine (read-only `incus exec`, `/v1/models`, `/metrics`) | `internal/serving` |
| `task.json`, `environment.lock.json` | `internal/taskmanifest`, `tasks/01-viewer/`, `tasks/00-smoke/` |
| Prepare, warm-up, delivery A/B, t0/t_end, watchdog, infra evidence, record, registry, private hosts map | `internal/runner` |
| Telemetry interface + `NoopTelemetry` | `internal/runner/telemetry.go`; wiring point `var tel runner.Telemetry = runner.NoopTelemetry{}` in `cmd/lmark/main.go` |
| Profile template | `profiles/inkling-bench/{models.yml,config.yml}` |
| Systems | `systems/null.json`, `systems/omp-19.2.1_inkling-2-mini_nvfp4_think-medium.json` |
| Smoke task (runner fixture) | `tasks/00-smoke/` |
| Release note draft | `releases/lmark-0.1.md` |

Run store `LMARK_RUN_STORE` (default `~/.local/share/lmark/runs`), layout `<task>/<system>/<n>/`, with
`systems.json` (registry: one `system_key` per system id) and `hosts.private.json` (0600, alias to hostname, never in
a record) at its root. Jail roots live in `LMARK_JAIL_ROOT` (default `~/.local/share/lmark/jails/<uid>`), outside the
repo and the run store. Record files and directories are made read-only after writing.

### Dependencies

- `github.com/santhosh-tekuri/jsonschema/v6 v6.0.3`: JSON Schema draft 2020-12 validation for check 1 (replaces
  writing a validator).
- `golang.org/x/text v0.14.0` (indirect): required by jsonschema.
- Nothing else; inotify comes from the `syscall` package. Shell-outs: `hc`, `bwrap`, `git`, `tar`/`zstd`, `incus`
  (read-only exec), `omp`.

## Evidence

All runs are in `~/.local/share/lmark/runs` (default store). Records are read-only after writing.

### 1. Null dry run (01-viewer)

```
$ bin/lmark go --task 01-viewer --system null
2026-11-28T18:56:04Z prepare 01-viewer/null/1 uid 25c99c7d (runner eab3ca660234+dirty)
2026-11-28T18:56:04Z sandbox check passed: writes-only-run-dirs, toolchain-read-only, no-host-credentials,
  environment-clean, no-control-sockets, no-control-tools, pid-namespace, no-new-privs, no-tiocsti,
  shell-probes-fail, relay-answers, npm-registry-answers
2026-11-28T18:56:05Z t0 2026-11-28T18:56:05.013Z (0.03 s after delivery), prompt match true
2026-11-28T18:56:05Z end exited (observed exited) charged to system; t_end 2026-11-28T18:56:05.014Z; reason: exited (code 0)
check 1 schema: ok
check 2 manifest: ok
check 3 keys: ok
check 4 null rule: ok
check 5 first-light label: ok
check 6 official rule: ok
```

Record `01-viewer/null/1`: `end_state: exited`, `prompt.match: true` (the null agent wrote the 5288 received bytes
to `artifacts/sessions/received-message.txt`; sha256 `97a43a49…` = PROMPT.md), `environment.isolation:
bubblewrap`, `official: false`, label `jailed, unofficial`, `environment.jail.no_new_privs: true`.
NULL_RERUN_PLACEHOLDER

### 2. Jail

Sandbox check (in the jail, as a herdr terminal, during prepare): all 12 checks pass on every run; result in
`artifacts/sandbox-check.json` and `environment.sandbox_check`. Highlights: rw mounts exactly `/home/bench`, `/tmp`,
`/work`; 68 read-only toolchain mounts; env names `HOME LANG LOGNAME PATH PLAYWRIGHT_BROWSERS_PATH PWD SHELL TERM
TMPDIR USER npm_config_cache`; `NoNewPrivs 1`, `CapEff 0`; TIOCSTI refused; pid namespace with 2 processes;
relay `GET /v1/models` 200 with `thinkingmachines/Inkling-2-Mini`; `https://registry.npmjs.org/-/ping` 200;
80 abstract socket names recorded.

Manual probe in the jail of `01-viewer/null/1`, run as a herdr terminal like the agent
(`bin/lmark jail-exec 01-viewer/null/1 -- /bin/bash -c '...'`):

```
$ cat ~/.ssh/*
cat: '/home/bench/.ssh/*': No such file or directory            [rc=1]
$ cat /home/user/.ssh/*
cat: '/home/user/.ssh/*': No such file or directory          [rc=1]
$ ls /run/user/1000
ls: cannot access '/run/user/1000': No such file or directory    [rc=2]
$ hc ls
bash: line 1: hc: command not found                              [rc=127]
$ incus list
bash: line 1: /usr/bin/incus: Permission denied                  [rc=126]
$ sudo -n true
bash: line 1: /usr/bin/sudo: Permission denied                   [rc=126]
$ ls -la /home /run
ls: cannot access '/run': No such file or directory   (/home holds only bench)
$ grep -E "NoNewPrivs|CapEff" /proc/self/status
CapEff: 0000000000000000
NoNewPrivs:     1
$ ls /proc | grep -c "^[0-9]"
5
```

`--new-session`: NEWSESSION_PLACEHOLDER

### 3. Profile and serving (Inkling prepare, 00-smoke)

- `profile_sha256` computed twice after warm-up, same value both times on every run:
  `012f349f3398732ad52cf4d55d33a9cec1033a606c15a924a3acace15c3cbf8c`.
- All 12 roles filled with `gpu-host/thinkingmachines/Inkling-2-Mini` (read back from `omp config list --json`).
- Switches read back: offline true, spotlight false, judge_restricted true, web_search false, otlp_export false,
  skills false, context_files false, extensions false, rules false, title false, advisor false, prewalk false,
  lsp true, mcp false.
- Warm-up: idle in 3.1-3.2 s with no setup question; engine `vllm:prompt_tokens_total` unchanged across it
  (2,691,748 before and after), `warmup-sessions/` empty, `usage.prepare_usage.requests: 0`.
- Serving block: vllm `0.34.1rc1.dev230+g54b5e7fa6` (commit `54b5e7fa6`), nvfp4, TP 2 / EP 2, kv bf16,
  `kv_cache_tokens` 277,692, **`max_model_len` 262144** (from `/v1/models` through the relay), max_num_seqs 16,
  max_num_batched_tokens 1024, async scheduling off, CUDA graphs on, prefix caching on, 6 patches hashed
  (`patch_set_sha256 102b6824…`), launch script `/models/run/vllm-nvfp4-tp2-ep2-sm89.sh` sha256 `0a94efbb…`,
  checkpoint digest `3ddb07b2…`, 2× RTX 4060 Ti 16 GiB (driver 620.70.06), reasoning effort map from the chat
  template. All read with `incus exec -T gpu-host-os:gpu-workbench --project arcak-svc -- sh -c <read-only script>`.

### 4. Smoke run, normal (`done`)

Before: `hc get seat-235ed3 --json` → `{app: omp, state: done}` turn 2; engine `num_requests_running 0`.

```
$ LMARK_WATCH_TERMINALS=seat-235ed3 bin/lmark prepare --task 00-smoke --system omp-19.2.1_inkling-2-mini_nvfp4_think-medium
$ LMARK_WATCH_TERMINALS=seat-235ed3 bin/lmark run 00-smoke/omp-19.2.1_inkling-2-mini_nvfp4_think-medium/1
2026-11-28T18:59:02Z run ...: started lm-711eeb67 (seat-745796), delivery initial-message
2026-11-28T18:59:04Z t0 2026-11-28T18:59:02.957Z (0.48 s after delivery), prompt match true
2026-11-28T18:59:10Z end done (observed done) charged to system; t_end 2026-11-28T18:59:06.735Z
$ bin/lmark record 00-smoke/omp-19.2.1_inkling-2-mini_nvfp4_think-medium/1
check 1 schema: ok ... check 6 official rule: ok
```

Record `00-smoke/omp-19.2.1_inkling-2-mini_nvfp4_think-medium/1`: `end_state: done`, `prompt.match: true`
(128 bytes), `wall_s 3.778`, `usage.requests 2` (both turns, both after t0), `warmup_requests_in_run: 0`,
`prepare_usage.requests: 0`, tokens input 162 / output 166 / cache_read 22,912 / reasoning 75; `hello.txt` contains
exactly `hi`. Foreign load: none seen (label `foreign_load: none seen`; seat-235ed3 stayed `done`, turn 2).
This record predates two fixes (no `artifacts/profile/`, so `harness.vision_input` is null; `profile_template`
without its commit); SMOKE2_PLACEHOLDER

### 5. Watchdog test (`stalled`, SIGSTOP)

SIGSTOP_PLACEHOLDER

### 6. Infra-fail on relay drop

Not run: dropping the relay mid-stream touches the shared serving path the owner is using. Left for integration.
The classification is covered by `internal/endstate` tests (error/exited/stalled + evidence → infra-fail, observed
state in `end_reason`), and the runner adds its own evidence at the end (engine `InvocationID`/`NRestarts`
changed since prepare, unit not active, `/v1/models` failing) to `Telemetry.InfraEvidence`.

### 7. Go tests

`go test ./...`: jcs (RFC 8785 Appendix B vectors, section 3.2.2 escapes, 3.2.3 sort, number formatting), keys,
endstate, validate (each of the six checks fails alone on a broken record), schema (committed file current, every
object closed), nullagent (byte-exact message), taskmanifest (tree hash), serving (argv redaction), runner (config
readback, switches, argv flags, progress bookkeeping).

## Open issues

1. **Telemetry not wired.** Every record's telemetry block is null with `telemetry not wired` (19 entries). The
   lead wires W2's implementation with one line in `cmd/lmark/main.go` (`var tel runner.Telemetry = ...`).
   `Baseline` runs at the start of prepare in parallel with the sandbox check and is awaited before the warm-up;
   `Start` right before delivery; `Stop` right after `t_end` is seen; `InfraEvidence(runDir, tEnd, 120 s)` before
   classification; `Summarize(runDir, t0, tEnd, sessionPaths)` at record. Missing entries from W2 are merged into
   the record's `missing` as given. Null-agent runs call none of them (telemetry block null, reason "null agent").
2. **Shared engine.** The owner uses the same engine (seat-235ed3, seat-0e3257), and once the engine served 4 requests while
   seat-235ed3 showed `done` (client not identified). The runner now refuses a model run when another lmark terminal is
   live, a foreign omp terminal on this host is `working` or `blocked`, or the engine has running or waiting
   requests (`LMARK_WATCH_TERMINALS` adds terminals by address). During a run it records foreign omp activity
   (`working`, turn counter moved) and the engine's peak `num_requests_running`; the label `foreign_load` says
   `none seen` or `seen`. The watchdog's engine-counter fallback cannot tell another client's load from the
   agent's: foreign load delays a stall verdict (never causes a false one). One SIGSTOP attempt
   (`00-smoke/.../2`) was aborted for this reason and is left unrecorded with phase `run-aborted`.
3. **Registry.** `systems.json` keeps one `system_key` per system id. Development runs changed the key twice
   (a profile-artifact bug, then the template commit in `profile_template`); the dev registries were moved aside
   (`systems.json.aside-dev-*`) and the store's current registry starts from the final runs. The older records
   (`00-smoke/.../1`, `/3`, `01-viewer/null/1`, `/2`) stay valid but carry superseded system keys.
4. **Jail directories** (`~/.local/share/lmark/jails/<uid>`, ~20 MB for 01-viewer) stay after record; nothing
   deletes them (rule: no rm). A cleanup policy (move aside, or delete once the record validates) is the lead's call.
5. **Session file flush.** omp creates the session file at once but the first user message becomes readable ~1-3 s
   after `t0` (its timestamp); t0 itself is read from the message timestamp, so this only delays the runner.
6. **Path B** is implemented but unexercised (needs `notes = false` in the owner's global herdr config).
7. **Relay-drop infra test** left for integration (see evidence 6).
8. **Interrupting the runner**: SIGINT/SIGTERM/SIGHUP during the wait loop end the run as `infra-fail` ("runner
   interrupted") and clean up the terminal; a signal during prepare or delivery kills the process and leaves the
   terminal for `hc kill`.

## RFC disagreements (reality followed; for the lead to amend)

1. **RFC-0002 harness table, `version`**: says `omp --version` prints `omp v19.2.1`; omp 19.2.1 prints `omp/19.2.1`.
   The runner takes the semver from either form.
2. **RFC-0003 section 4, `--profile <run-profile>`**: omp's `--profile` takes a profile *name*
   (`^[a-z0-9][a-z0-9._-]{0,63}$`) resolved as `$HOME/.omp/profiles/<name>/agent`, not a path. The runner uses the
   name `bench` with `HOME=/home/bench` inside the jail; each run has its own home, so the profile is still fresh.
3. **RFC-0003 section 4, `--model <model>`**: omp needs the provider prefix, `gpu-host/thinkingmachines/Inkling-2-Mini`
   (systems file `model_arg`); `run.model` keeps the bare id.
4. **RFC-0003 section 2, setting keys**: all six named keys exist on omp 19.2.1 and read back as intended
   (`omp --profile bench config list --json` in a sibling jail; flat `{"<key>": {value?, type, description}}`).
   The template also needs `models.noJudge: true`, `update.auto: false`, `startup.checkUpdate: false`,
   `skills.enabled: false` and `setupVersion: 3` (without it the warm-up shows the setup question). Context files,
   rules, MCP and the title have **no config key**: those switches come from the argv flags, MCP from the absence of
   `mcp*.json`; `title.generator` reads `fork` although `--no-title` is passed (argv wins, both recorded in
   `switches_source`).
5. **RFC-0003 section 9 / RFC-0001 section 4, `time_key`**: RFC-0003 says the protocol enters `time_key` "through
   the harness block (argv, switches) and the runner commit". As built, `time_key` = JCS of `{task_version,
   config_key, hosts, isolation, toolchain_digest, image_digest, limits, protocol: {version "rfc0003/1", delivery,
   stall_window_s}}`; argv and switches enter through `config_key`; the runner commit is **not** in it (every
   commit would break time comparability). Needs a ruling.
6. **`config_key`** leaves out `profile_files` and has the prompt text in argv replaced by a fixed placeholder
   (lead decision 3); the exact argv stays in the run's private `state.json`.
7. **RFC-0003 section 7 end-state table vs its ship test**: error/exited/stalled with infra evidence end as
   `infra-fail` with the observed state in `end_reason` (lead decision 4). A stalled run's `t_end` is the last
   progress event; the watchdog's firing time is `times.watchdog.fired_at` (decision 8).
8. **RFC-0003 section 8 progress sources**: besides session events, workspace changes and
   `TelemetryRun.Progress`, the runner falls back to engine counters through the relay's `/metrics` when the
   telemetry gives no counters (the no-op). vLLM's `prompt_tokens_total` does not rise during prefill (only at the
   first output token), so `num_requests_running > 0` also counts. On a shared engine this source is polluted by
   other clients (see open issues).
9. **RFC-0004 section 9 vs RFC-0001 on `task_version`**: follows RFC-0004 (decision 2): JCS of `{prompt_sha256,
   starter_tree_sha256, environment}`; the hidden set hash is recorded, not hashed in.
10. **RFC-0005 "only two directories writable"**: inside the jail `/work` and the run's home (`/home/bench`: profile
    copy, sessions, `tmp`, npm cache) accept writes; `/tmp` is a bind of `/home/bench/tmp`; `/dev/shm` is the
    private tmpfs that `bwrap --dev` creates (Chromium needs it). `/work/brand` is read-only (decision 5).
11. **RFC-0005, shared network**: abstract unix sockets of the host stay reachable (80 names visible on this host,
    14 of them liblxc command sockets); names recorded in `environment.sandbox_check.abstract_sockets` (decision 7).
    X11 abstract sockets refuse a no-auth client; no herdr abstract socket exists.
12. **RFC-0005, host paths visible**: `/proc/1/cmdline` in the jail is bwrap's argv, so host paths (owner home path,
    jail root) are readable as text. No access follows; fixable with `bwrap --args <fd>`.
13. **RFC-0003 section 5 path B**: herdr notes are a global setting only (`~/.config/herdr-core/config.toml`,
    `notes = false`; the file does not exist here, so notes are on), and `hc send` wraps the text in
    `<hc from=...>`. Path B is implemented (HC_* stripped from the sender's environment, wrapper detection) but
    not exercised, because it needs a change to the owner's global herdr config. Every run used path A.
14. **RFC-0004 fixture budget**: 01-viewer fixtures are 13,622,922 bytes against a 10,000,000 budget (recorded,
    decision 6).
15. **RFC-0002 hosts block**: the inference host is read from inside the container, which shows its own limits
    (16 threads, 24 GiB), its own OS and the host kernel; `cpu_threads`, `ram_gib` and `software.os` are null with
    reasons. The hosts block is part of `time_key`.
16. **RFC-0003 section 7, background jobs**: `omp --profile bench ps --all --json` in a sibling jail; its JSON shape
    with a running job was never seen (as for the Python worker).
17. **Lead's GPU rule (seat-235ed3 idle)**: herdr shows an omp whose turn ended as `done`, not `idle`; the runner treats
    `done` as idle and refuses `working` and `blocked`.
