# Engine tests P1-P4 (lead, 2026-11-29)

Run by the lmark Lead from a clean detached worktree of main at `500838b` (`git status --porcelain` empty, built with
the pinned Go 1.26.9), after seat-8f5c69 reported the engine free (the owner's game build seat-0e3257 ended at 03:54 UTC; seat-235ed3
idle). Each run used its own lmark-relay on 127.0.0.1:18010, never the shared relay. W19's calibration matrix
(terminal seat-6db176) was running on the CPU at the same time; these are untimed functional tests, so that is noted, not a
problem. Commands are the ones in `docs/reports/2026-11-28-w1-runner-go-report.md`, "Pending engine tests".

| # | Run id (`00-smoke/omp-19.2.1_inkling-2-mini_nvfp4_think-medium/N`) | Result | Matches the expectation |
|---|---|---|---|
| P1 normal smoke | 9 | `done`, 11.0 s wall; prompt match true; `hello.txt` = `hi`; `warmup_requests_in_run` 0; telemetry present, `exclusive: true`; route names the run's own relay on 18010; labels only `foreign_load: none seen`; validate 6/6 | yes |
| P2 SIGSTOP watchdog | 10 | `stalled`; SIGSTOP of omp and its worker daemon right after t0; `t_end` = last session progress 03:58:55.288Z; watchdog fired 60 s later; label `test: sigstop`; validate 6/6; no omp left running | yes |
| P3 relay drop | 11 | `infra-fail`, charged to infra; relay SIGTERMed 0.05 s after t0 (`test_actions` in `artifacts/runner/state.json`); end reason "error; infra evidence: GET /v1/models through the run relay failed at the end ... connection refused"; label `test: relay-drop`; validate 6/6. omp kept retrying for 6.5 min before it reported the error | yes, with finding F1 |
| P4 `--new-session` | 12 | warm-up idle in 3.2 s, run `done`, `hello.txt` = `hi`, validate 6/6: omp's TUI works without a controlling terminal | yes: it works (finding F2) |

## Findings for a worker

- **F1 (bug): the system key depends on an end-of-run read.** `internal/runner/record.go` builds the serving block
  from `artifacts/serving/models.json`, which is fetched through the run relay only at the end of the run. When the
  relay is gone, `max_model_len` becomes null in `serving` and `serving.models_endpoint`, so `system_key` changes and
  the registry refuses the run: "system ... is registered with system_key sha256:7763caf7..., this run has
  sha256:6ba5cb81...: a changed system needs a new id". Fix: fetch `/v1/models` at prepare too (after the warm-up,
  `models-prepare.json`), build the key from the prepare copy, keep the end copy as evidence and flag a mismatch as
  infra evidence. Add a test that a relay drop leaves `system_key` unchanged.
- **F2 (decision, lead): `--new-session` becomes the default.** P4 shows omp works under bubblewrap's
  `--new-session`, which closes the TIOCSTI path to the host terminal for good (the sandbox check's `no-tiocsti` already
  passes without it). Set `NewSessionTested` in `internal/runner/record.go` to the result, make `--new-session` the
  default (keep a flag to turn it off for diagnosis), commit, and rerun P1 under the new default.
- **F3 (note): omp retries a dead relay for minutes.** In P3 the agent spent 6.5 min retrying before ending in error.
  The 120 s stall window did not fire, because omp's retries count as session progress. That is acceptable for an infra
  failure (it is charged to infra and rerun), but RFC-0003 teardown should record the retry count.
- P3's run id (11) goes into `releases/lmark-0.1.md`, "Infra failures and reruns", as a labelled test.
