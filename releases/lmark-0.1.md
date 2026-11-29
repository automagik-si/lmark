# lmark/0.1 "First light": comparability note

Drafted by the runner worker (W1, Go) on 2026-11-28; completed by the lmark Lead when the release shipped. Kept in
the repository; it is not published outside it until the owner says so.

Date: 2026-11-29
RFCs shipped: RFC-0001 (MAJOR: first version), RFC-0002 (MAJOR: measurements/1), RFC-0003 (MAJOR: protocol
rfc0003/1), RFC-0004 sections 8-9 (task manifest), RFC-0005 first-light jail (bubblewrap), RFC-0006 (telemetry, wired per run in
`cmd/lmark`), RFC-0007 (owner preview)
Class of this release: MAJOR
Comparable with: nothing earlier; lmark/0.1 is the first version. Within 0.1, wall times compare only between runs
with an identical `time_key`; system and configuration identity compare by `system_key` and `config_key`.
Not comparable with: agentbench numbers (no task_version, no jail, no protocol). No score exists in 0.1, so no
score is comparable with anything.
Rescored: 0 stored runs (no scorer in 0.1)
Not rescorable: none (no scorer)
Raw data: unchanged
Anchor: none
Judge: none
Arena snapshot: none
Infra failures and reruns: `00-smoke/omp-19.2.1_inkling-2-mini_nvfp4_think-medium/11` (`infra-fail`, the labelled
P3 relay-drop test; no rerun needed). No task-1 run failed on infrastructure.
Known gaps:
- No score: 0.1 records runs, it does not grade them.
- Every 0.1 record is jailed with bubblewrap and carries `official: false` and the label "jailed, unofficial";
  official runs need the disposable container sandbox of RFC-0005.
- The jail shares the host network namespace (decision 2): abstract unix sockets of the host stay visible, and
  their names are recorded in `environment.sandbox_check.abstract_sockets` as residual risk.
- Inside the jail, /proc/1/cmdline shows bubblewrap's argv, so host paths are visible to the agent as text.
- Fixtures of 01-viewer are 13,622,922 bytes, over the 10,000,000 byte budget of RFC-0004 (recorded, no change).
- Each run has its own lmark-relay on a spare port of the build host (`serving.relay.route`); the shared relay on
  127.0.0.1:18000 is not used for runs. The engine is shared with the owner's own clients: guard terminals are
  waited for before t0 and read during the run (`guard_busy` label, `telemetry.exclusive: false`), and
  engine-wide counters (`engine_*`) include other clients' load when one was active.
- Telemetry gaps: see the open issues in `docs/reports/2026-11-28-w2-telemetry-go-report.md` (RFC-0006).
- A relay drop nulls `max_model_len`, which changes `system_key` (finding F1 of
  `docs/reports/2026-11-29-engine-tests-p1-p4.md`; fix pending).
- Ship evidence (RFC-0007 section 6), run ids in the private run store:
  1. Null-agent dry run `01-viewer/null/5`: complete, `lmark validate` passes, preview-check/1 fails, as required.
  2. Inkling-2-Mini run of task 1 `01-viewer/omp-19.2.1_inkling-2-mini_nvfp4_think-medium/1`: `done`, validate 6/6,
     wall 4811.8 s (1 h 20 min 12 s), 119 turns, 145,270 output tokens, 1 compaction, engine exclusive; labels
     `nice=10` and `build_host_shared=w19-calibration-matrix` (the build host ran W19's calibration matrix at the
     same time; the engine was not shared).
  3. The owner opened its output and wrote "great it just need ux polishing" (relayed by the orchestrator seat seat-8f5c69,
     2026-11-29; `docs/owner-feedback.md`). The UX polish is a separate follow-up, RFC-0057.
  Engine tests P1-P4: `00-smoke/omp-19.2.1_inkling-2-mini_nvfp4_think-medium/9` to `12`
  (`docs/reports/2026-11-29-engine-tests-p1-p4.md`).
