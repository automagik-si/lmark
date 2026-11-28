# lmark/0.1 "First light": comparability note

Draft written by the runner worker (W1, Go) on 2026-11-28. Fields marked TODO are the lead's to fill when the
release ships.

Date: TODO (release date)
RFCs shipped: RFC-0001 (MAJOR: first version), RFC-0002 (MAJOR: measurements/1), RFC-0003 (MAJOR: protocol
rfc0003/1), RFC-0004 sections 8-9 (task manifest), RFC-0005 first-light jail (bubblewrap), RFC-0006 (telemetry, wired per run in
`cmd/lmark`)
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
Infra failures and reruns: TODO (run ids of infra-fail runs and their reruns, RFC-0003 section 7)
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
- TODO: telemetry gaps listed by the telemetry worker (RFC-0006).
- Ship evidence: TODO (links to the null dry run and the smoke runs in the run store).
