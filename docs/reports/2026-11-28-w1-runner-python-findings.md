# W1 report: feat/runner-core, stopped for the Go port

State: blocked, stopped on the lead's order. Python work is committed on `feat/runner-core` (top commit `021a1f7 wip(python): stop point`, Python commits `6002d24..f4fac47`) and stays as a reference. The worktree is clean. No lm-* terminal or lmark jail is running. The engine was idle at the stop (`vllm:num_requests_running 0`, `waiting 0`).

## 1. Where RFC text and reality disagree

### omp 19.2.1 command line
- `omp --version` prints `omp/19.2.1`, not a bare version. Parse it with `\d+\.\d+\.\d+`.
- `--profile` takes a name, not a path. The name must match `^[a-z0-9][a-z0-9._-]{0,63}$`, and the profile lives at `$HOME/.omp/profiles/<name>/agent`. The runner sets `HOME=/home/bench` in the jail and uses the profile name `bench`.
- `--model` needs the provider prefix from models.yml: `gpu-host/thinkingmachines/Inkling-2-Mini`.
- Every RFC-0003 section 4 flag is accepted and works: `--offline --no-spotlight --no-judge --auto-approve --approval-mode yolo --no-skills --no-context-files --no-extensions --no-rules --no-title --no-prewalk --session-dir <dir>`, with the prompt as the last argv element.
- The RFC flag list has no `--no-lsp`, so LSP stays on in runs (readback: `lsp.enabled = true`). The RFC should say whether that is intended.
- The first start on a fresh profile asks no setup question and makes no model call. As a result, warm-up only initialises omp's own state and does not warm the engine: engine `request_success_total` was 174 before and after warm-up.

### omp config keys (readback = RFC-0002 open question 3)
- Readback command: `omp --profile bench config list --json`. Run it in a sibling jail with the same mounts.
- Output shape: a flat object of 648 keys, `{"<dotted.key>": {"value"?: ..., "type": ..., "description": ...}}`. A key with no `value` is unset.
  - Unwrap `.value` before use. The first smoke record failed schema check 1 because `approval_mode` held the whole wrapper object.
  - Redact secret-looking keys (for example `auth.broker.token`) before saving the config as an artifact.
- Keys used: `modelRoles` (12 roles: default, smol, slow, plan, commit, tiny, memory, task, advisor, widget, vision, judge), `models.offline`, `models.noSpotlight`, `models.noJudge`, `web_search.enabled`, `providers.webKeyless`, `telemetry.otlpExportEnabled`, `tools.approvalMode` (enum, value `yolo`), `update.auto`, `startup.checkUpdate`, `skills.enabled`, `setupVersion: 3`, `extensions` (array), `title.generator` (enum, default `fork`), `advisor.enabled`, `prewalk.enabled`, `lsp.enabled`.
- The template sets keys the RFC does not list: `models.noJudge`, `startup.checkUpdate: false`, `skills.enabled: false` (so the readback agrees with `--no-skills`), and `setupVersion: 3`.
- Context files, rules, MCP and title on/off have no config key. For these, `switches_source` has to come from argv, and MCP from the presence of `mcp*.json` files in the profile.

### session.jsonl format (omp 19.2.1)
- File naming:
  - Main session: `<session-dir>/<ISO time with ':' and '.' as '-'>_<uuid>.jsonl`, for example `2026-11-28T18-22-10-689Z_01a22364-....jsonl`.
  - Subagents: `<session-dir>/<session-id>/<AgentName>.jsonl`; their header carries `parentSession`.
  - `<session-id>/changes.jsonl` is the file-change log, not a session.
- Header line: `{"type":"session","version":3,"id","timestamp","cwd","parentSession"?}`.
- Message line: `{"type":"message","id","parentId","timestamp":"<ISO Z>","message":{...}}`. The `message` object holds:
  - `role`: `user`, `assistant` or `toolResult`
  - `content`: a list of `{"type":"text","text"}` and `{"type":"toolCall",...}` items
  - on assistant messages: `model`, `usage`, `stopReason`, `completedAt`, `errorMessage`?, `timestamp` (ms) and `contextSnapshot`
  - `usage` = `{input, output, cacheRead, cacheWrite, reasoningTokens, cost:{total}}`
  - `contextSnapshot` = `{promptTokens, nonMessageTokens, toolSchemaTokens, compactionEpoch}`
- `{"type":"model_usage","purpose","model","usage"}` records omp's own model calls (title and so on). Count these separately as auxiliary usage.
- Other line types: `{"type":"compaction",...}` and `{"type":"custom","customType":...}`.
- With path A, the first user message's text (text parts joined, no normalisation) is byte-identical to PROMPT.md. The sha256 matched for the 128-byte smoke prompt and the 5288-byte task-1 prompt. `t0` is that message's timestamp, about 0.5 s after the runner launched omp.
- A turn end reported by hc can be followed by more work. The runner waits about 3 s to settle, then checks background jobs with `omp --profile bench ps --all --json` in a sibling jail. **Unverified:** I never saw a non-empty output, so the shape of that JSON is a guess.

### Engine metric names (vLLM, through the relay)
- `GET http://127.0.0.1:18000/metrics` is a plain GET, not a model request. Seen: `vllm:num_requests_running`, `vllm:num_requests_waiting`, `vllm:num_requests_waiting_by_reason{reason="capacity"|"deferred"}`, `vllm:prompt_tokens_total`, `vllm:generation_tokens_total`, `vllm:request_success_total{finished_reason="stop"|"length"|"abort"|"error"}`. All carry the labels `engine="0"` and `model_name`. I did not confirm that `vllm:num_preemptions_total` exists.
- Facts read with `incus exec -T gpu-host-os:gpu-workbench --project arcak-svc -- ...` (read-only):
  - **systemd unit:** `serve-agent`; `systemctl show` gives MainPID, ExecStart, Environment and NRestarts.
  - **Engine version:** `0.34.1rc1.dev230+g54b5e7fa6`, from the `vllm-*.dist-info` directory name.
  - **Patches:** each line of `/models/engines/vllm/PATCHES.md` is `- YYYY-MM-DD <path>.py: ...`; the patched files are hashed under site-packages.
  - **Quantisation:** read it from `config.json` `quantization_config.quant_algo` (`NVFP4`). `hf_quant_config.json` only has model, mtp and quant_method.
  - **KV cache:** the line `GPU KV cache size` and the first `with config:` line in `/models/logs/serve-agent.log`.
  - **`max_model_len`:** 262144 from `/v1/models` and from the engine.
  - **Inference host limits:** the container sees 16 threads and 24 GiB (its limits), so the inference host's CPU thread count and RAM cannot be read from inside it. They are recorded as null with a missing entry. The kernel can be read, because the container shares the host kernel.

### bwrap mounts and environment that omp and node needed (bubblewrap 0.11.1)
- Root and base mounts:
  - tmpfs root, then `--remount-ro /` at the end
  - read-only binds of `/usr/{bin,sbin,lib,lib64,libexec,share,include}` (not `/usr/local`)
  - symlinks `/bin`, `/sbin`, `/lib`, `/lib64` → `usr/...`
  - `--proc /proc`, `--dev /dev`
- Curated read-only `/etc`: ssl, ca-certificates, alternatives, ld.so.cache, ld.so.conf, ld.so.conf.d, localtime, timezone, nsswitch.conf, host.conf, gai.conf, protocols, services, mime.types, os-release, lsb-release, fonts, terminfo, inputrc, bash.bashrc, profile, gitconfig, python3.
  - `/etc/resolv.conf` is a symlink, so bind its realpath.
  - passwd, group, hosts and hostname are generated (user `bench`, uid/gid as on the host, hostname `lmark-jail`).
- omp:
  - It is a single bun binary; resolve `~/local-lane/bun/bin/omp` and bind it read-only at `/opt/omp/bin/omp`.
  - It needs a writable `$HOME/.omp`. On first start it creates agent.db, history.db, models.db, skill-descriptions.db, cache/, custom-session-files/, terminal-sessions/, codex-client-version.json, last-changelog-version, `run/daemon/{daemon.sock,token}`, `natives/19.2.1/` (native libraries extracted at start) and `profiles/bench/logs`.
  - Because of the databases, the per-file hashes of the profile differ on every run. Keep `profile_files` out of config_key.
- node: `~/.local/bin/node` → `~/.hermes/node` (v22.23.1). The directory is bound read-only at `/opt/node`, with `npm_config_cache=/home/bench/.npm`.
- Playwright: chromium-1248 and chromium_headless_shell-1248 are bound at `/opt/ms-playwright` with `PLAYWRIGHT_BROWSERS_PATH`. **Not tested:** I never launched Chromium inside the jail.
- Writable paths: `/work`, `/home/bench`, and `/tmp`, which is a bind of `/home/bench/tmp`.
  - `/dev/shm` is also writable, a private tmpfs from `--dev`. The RFC does not list it.
- Environment after `--clearenv`: HOME, USER, LOGNAME, SHELL, PATH (`/opt/omp/bin:/opt/node/bin:/usr/bin:/usr/sbin`), `LANG=C.UTF-8`, `TERM=xterm-256color`, TMPDIR, npm_config_cache, PLAYWRIGHT_BROWSERS_PATH. bwrap adds PWD.
- Masking binaries:
  - `/usr/bin/sudo` is a symlink chain to `/usr/lib/cargo/bin/sudo` (sudo-rs). Masking the link path fails with `bwrap: Can't create file at /usr/bin/sudo`, so mask the realpath.
  - Masks are an empty 0444 file bound over each binary.
  - `command -v` still finds masked files, because they exist. Check by executing them, not by lookup.
- Results inside the jail:
  - **Privileges:** NoNewPrivs 1 and CapEff 0.
  - **Groups:** supplementary groups stay visible as 65534 (overflow) plus 1000. The privileged host gids (sudo 27, incus-admin 971, lxd 114) are not present.
  - **TIOCSTI:** refused (kernel `dev.tty.legacy_tiocsti = 0`).
  - **`--new-session`:** omp's TUI renders, takes input and reports to hc with it, so it is on.
- Residual risk the RFC does not mention: with `--share-net`, abstract unix sockets stay reachable. 80 were visible, including X11 and 14 Incus lxc command sockets. The sandbox check passed (the X11 no-auth probe and the herdr abstract probe failed to connect), but sharing the network namespace is the weak point.

### hc (herdr 0.1.22) behaviour
- Put `--json` before `--` in `hc run --bg --no-parent --no-notify --name N --label L --cwd C --json -- <argv>`; after `--` it goes to the program.
- `hc get --json` gives `status` as an object `{app, state}` and has no `agent` key. `hc wait --json` gives `{children, ended, exit_code, reason, signal, status (string), terminal, turn}`. After exit, `hc get` has exit_code, signal and finished_ms.
- omp inside bwrap still reports its status to hc: the terminal's agent shows as `bwrap`, and `status.app` is `omp`.
- `hc wait <t>` returns at once when the terminal is not working (idle or done), so it cannot pace a loop over an idle agent or a plain program.
  - Use `hc wait <t> --output <text never printed> --timeout N` instead. It ends on exit, blocked, error or timeout.
  - A message to the calling terminal also ends `hc wait`, because the runner inherits HC_* from its own terminal.
- With notes on, `hc send` to omp adds a `<hc from="seat-61c092 w1-runner">` tag to the delivered text, so path A (initial message) is the one to use.
  - herdr notes is a global setting only (`~/.config/herdr-core/config.toml`, `notes = false`); there is no per-terminal setting.
  - **Not tested on omp:** path B with HC_* stripped from the sender's environment.
- `hc get` on a bwrap terminal prints the whole bwrap argv (about 17 KB). Keep it out of logs and context.

### RFC text that conflicts with other RFCs or with the task
- **task_version:** RFC-0001 and RFC-0004 define it differently. I implemented RFC-0004 section 9: JCS of `{prompt_sha256, starter_tree_sha256, environment}`. The hidden set hash is recorded but not part of it.
- **time_key protocol fields:** these differ between RFC-0003 and RFC-0001/0002. I implemented `{version "rfc0003/1", delivery, stall_window_s}`.
- **config_key:** the RFC says "the full harness and serving blocks". Two fields have to be left out:
  - `profile_files`, whose omp database hashes change on every run;
  - the prompt in `harness.argv`, or config_key would depend on the task. The recorded argv names the prompt with a fixed placeholder, and state.json keeps the exact argv.
- **End states:** the RFC-0003 table says error, exited or stalled with infra evidence is "charged to infra", while the ship test says a relay drop "ends the run as infra-fail". I implemented `infra-fail`, keeping the observed state in `end_reason`.
- **01-viewer starter:** it has no `brand/SOURCE.json` and no brand directory, so the read-only brand mount is skipped.
- **01-viewer fixtures:** 13,622,922 bytes, over the RFC-0004 fixture budget of 10,000,000 bytes.
- **Watchdog progress:** without the telemetry module, the runner used the global engine counters as progress. Requests from other clients would then count as progress and could delay a `stalled` end.

## 2. What I tested and what worked
- **Unit tests:** `python3 -m unittest discover -s runner/tests` → 42 tests OK. They cover:
  - RFC 8785 JCS, including the Appendix B number vectors and the section 3.2.2/3.2.3 examples;
  - key sensitivity (system, config, time, task_version);
  - the six end-state rules;
  - each of the six `lmark validate` checks, passing on a good record and failing on the fault it exists for.
- **Schema:** `schemas/measurements-1.schema.json` (draft 2020-12, every object closed, every field nullable apart from ids and keys) passes `Draft202012Validator.check_schema`. A skeleton record generated from the schema validates.
- **Sandbox check:** it ran inside the jail as an hc terminal during prepare, and all 12 checks passed: writes-only-run-dirs, toolchain-read-only, no-host-credentials, environment-clean, no-control-sockets, no-control-tools, pid-namespace, no-new-privs, no-tiocsti, shell-probes-fail, relay-answers, npm-registry-answers.
  - shell-probes-fail runs `cat ~/.ssh/*`, `cat <host home>/.ssh/*`, `ls /run/user/1000`, `hc ls`, `incus list` and `sudo -n true`. All failed with no stdout.
- **Task manifests:** `bin/lmark task-manifest --task 01-viewer` gives task_version `sha256:4c98a1a0…`, hidden_set_sha256 `8ab5797d…` (read from the main checkout, not copied), runtime_digest `sha256:f004dfbf…`. `00-smoke` gives task_version `sha256:f19ac827…`.
- **Null dry run:** `LMARK_RUN_STORE=<scratch>/store1 LMARK_JAIL_ROOT=<scratch>/jails1 bin/lmark go --task 01-viewer --system null`
  - Validate: 6/6 checks ok.
  - `end_state: exited`, reason `exited (code 0)`.
  - `prompt.match: true` (5288 bytes), delivery `initial-message`.
  - `environment.isolation: bubblewrap`, `official: false`, label `jailed, unofficial`.
  - 74 missing entries.
  - Record: `/tmp/claude-1000/-home-user-workspace-repos-lmark--claude-worktrees-feat-runner-core/ccf91bdb-4238-4e3c-99d4-a5038088e846/scratchpad/store1/01-viewer/null/1/` (scratch, may be cleared).
- **Smoke run with Inkling:** `... bin/lmark go --task 00-smoke --system omp-19.2.1_inkling-2-mini_nvfp4_think-medium --stall-window 600`
  - `end_state: done`, `prompt.match: true` (128 bytes), `wall_s` 4.4. The agent wrote hello.txt with one tool call.
  - Usage: 2 requests, input 163, cache_read 22912, output 201, reasoning 117.
  - Warm-up was not counted: `prepare_usage.requests: 0`, `warmup_requests_in_run: 0`. The engine counter confirms it: 174→174 across warm-up and 174→176 across the run.
  - The profile hash computed twice gave the same value, `e02c2425…`.
  - `max_model_len` read 262144.
  - Serving block filled (vllm 0.34.1rc1.dev230+g54b5e7fa6, TP 2 / EP 2, kv bf16, 2× RTX 4060 Ti 16 GiB).
  - Validate failed check 1 only (the config wrapper object). The roles also came out null for the same reason. Both are fixed in `f4fac47` (`config_values`), but **the smoke run was not repeated after the fix**.
  - Record: `/tmp/claude-1000/-home-user-workspace-repos-lmark--claude-worktrees-feat-runner-core/ccf91bdb-4238-4e3c-99d4-a5038088e846/scratchpad/store1/00-smoke/omp-19.2.1_inkling-2-mini_nvfp4_think-medium/1/`.
- Task 1 was never run with Inkling, as the brief asked. No concurrent agents were run, and serve-agent was never touched.

## 3. Left unfinished
- **SIGSTOP watchdog test (stalled):** not run. The smoke task ends about 5 s after t0, so the stop has to come from an event wait on the session file, not a poll. There is no inotifywait on the host, and I was about to write a ctypes-inotify stopper.
- **Not re-run after the config-value fix:** the smoke `done` run, and the evidence runs in the default store (`~/.local/share/lmark/runs` was never created).
- **Not tested:** path B (hc send with notes off), the `lmark sandbox-check <run-id>` rerun, Chromium inside the jail, and the shape of `omp ps --all --json`.
- **Telemetry (W2):** the runner calls `telemetry.baseline / start / progress / stop / infra_evidence / summarize` exactly as the brief defines them, but only the "module not installed" path has run. The relay-drop infra test was left for integration.
- **Not written:** the release draft `releases/lmark-0.1.md`.
- **Known Python bugs the port should not copy:**
  - `runner_dirty` ignored untracked files (`--untracked-files=no`), so runs from an uncommitted runner read as clean.
  - A record cannot be redone after a failed validate, because the files are made read-only and there is no re-record path.
  - A stalled run takes `t_end` from the moment the watchdog fired. RFC-0003 does not say which moment it should be.
