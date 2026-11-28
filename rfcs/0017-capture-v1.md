# RFC-0017: Capture v1

- **Status:** Draft (stub)
- **Version:** lmark/0.4 "Record and privacy" (no score change)
- **Prerequisites:** RFC-0013

## Summary

The watchable part of a run: a video of a scripted flow, screenshots at fixed times, a build time-lapse and the
session export. It also fixes the media formats the task-1 fixtures hold as placeholders.

## Scope (council)

"Video of a scripted flow, screenshots at fixed times, a time-lapse from changes.jsonl or turn snapshots, the
session export." (Synthesis, 0.4.)

Lens detail to carry into the full RFC:

- Delivery: omp keeps a `changes.jsonl` per session, so the time-lapse and the public replay can come from it
  instead of DESIGN.md's 10-minute workspace snapshots; replays pass through `omp anonymize` first.
- Product: "workspace snapshots (node_modules excluded) for the time-lapse".
- DESIGN.md stage 5 puts capture on the reference machine; the M5 Pro protocol is RFC-0024 in 0.7. Where v1 capture
  runs is open.
- RFC-0004 fixtures use placeholder media until this RFC fixes formats.

## Dissent

- **architecture** wants a metric from the snapshots: "time to first working version computed offline from shadow
  snapshots". The synthesis lists it as architecture's dissent. AA-3D's "first complete page at 6 min vs nothing
  until minute 42" is the prior art (§1c).
- **delivery** placed capture last in 0.x: "0.9 Watchable: RFC-025 Capture, with the scored-pass video, a
  time-lapse from changes.jsonl or turn snapshots, replays passed through omp anonymize, and the demo."

## To be specified

The scripted flows, the video and image formats, the time-lapse source and cadence, the capture host, whether time
to first working version is measured, ship evidence and the comparability note.

## References

- Synthesis: Conditions, 0.4 RFC-0017; Dissent (architecture).
- Lenses: product (RFC-0030 Capture v1), delivery (RFC-025), architecture (RFC-0007 telemetry), dissent (Key
  evidence on fixture media formats).
- Prior art: §1c AA-3D watchable time metric and replays; §2 3DMark demo vs scored test; §5 row 6.
