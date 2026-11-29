# RFC-0017: Capture v1

- **Status:** Accepted (2026-11-29)
- **Version:** lmark/0.4 "Record and privacy"
- **Prerequisites:** RFC-0013
- **Decisions:** [2 (sandbox), 3 (brand clearance), 8 (host aliases)](README.md#decisions-2026-11-28)

## Summary

Capture a task-1 viewer on the build host after the run. Keep the scripted pass, timed stills, build time-lapse and session replay linked to the run that produced them.

## Motivation

“Video of a scripted flow, screenshots at fixed times, a time-lapse from changes.jsonl or turn snapshots, the session export.” Delivery observed that omp already writes a per-session changes file and can anonymize a replay. Product asked for “workspace snapshots (node_modules excluded) for the time-lapse”. The starter already contains synthetic media that viewers must be able to open. DESIGN.md places capture on the reference machine. RFC-0024 introduces that machine in 0.7. [Council synthesis and lenses](../docs/council/2026-11-28-v0-council.md) · [Fixture layout](../tasks/01-viewer/starter/fixtures/README.md) · [Design, stage 5](../DESIGN.md)

## Specification

### Shadow snapshots during the run

Use the ten-minute cadence in DESIGN.md. The host runner takes a baseline of the starter tree at delivery, a point-in-time workspace view at each 600-second boundary from run start, and a final view of the submitted state at run end. Coalesce coincident boundaries. Bind the baseline to verified starter bytes before the agent's first write, and use the frozen final submission only if its identity at the end boundary is established. Record a missed observation if either boundary cannot be established. Store snapshots outside the workspace and all agent mounts. Include untracked workspace source, lockfiles and executable modes. Exclude all `node_modules` trees, VCS internals and the copied omp profile. Keep relative links confined to the tree. Capture a coherent read-only view and archive it on the host as `.tar.zst`. A tree changing beneath a multi-file copy is insufficient evidence of one instant.

Append the slot, actual observation time, archive length and SHA-256 or explicit gap to the RFC-0016 chain. An unchanged tree may reuse a blob but still has a distinct observation. Do compression and rendering off the timed path where possible. Where present, compare the paths and order in omp's `changes.jsonl` with differences between adjacent snapshots. Keep discrepancies and missing logs in the private ledger. The runner's snapshots supply the actual replay bytes. RFC-0047 defines clock alignment and gap handling.

### Scripted capture after the run

Run after RFC-0003's `t_end` in the build host's gate sandbox. Use RFC-0008's pinned Chromium, clean browser storage and offline build/serve isolation. Load the public-fixture build from the verified gate input. Reuse its verified installed tree or locked dependencies staged by the gate. The capture sandbox has no registry or model access. Keep hidden-fixture pixels, probe plans and reference data private on the verifier. Use the same policy in bubblewrap and in the disposable-container offline profile.

Use RFC-0013's calibrated semantic `navigation/1` plan, revision and input selection. Record its calibration receipt on all three known-good layouts. W12 is implementing this plan. Before calibration, an unreachable surface is unverified. Start at the declared entry, show the leaderboard, follow a run link, open compare with the plan's pair, visit the local arena and open methodology. Use the fixture's 60-second presentation track, starting those actions at 0, 12, 24, 36 and 48 seconds from navigation respectively. Record the target, actual input time, observed result and frame timestamp. Show the real state at a deadline, including a late or missing view. The presentation schedule sets no probe deadline or credit.

Record the desktop viewport at 1440 × 900 CSS pixels, scale 1. Identify run, sealed submission, fixture set, sandbox, browser, encoder, gate, score snapshot (when present), pass ID, viewport, plan digest and input ledger in a versioned `capture/1` index. To record a measured public pass, attach a read-only CDP frame observer to the public navigation traversal before its first input and close it after the last observation. Join its timestamped frames to the controller's actual input ledger and existing pass ID. Encode after the pass. Keep the fixed 60-second presentation schedule for the separate demo when measured inputs take a different path or duration. A scored-pass link requires frames from that same measured pass. If only a separate scripted traversal was recorded, label it a replay with its own pass ID. Retain any missing scored-pass reason. A failed gate has no scored-pass video. Keep its gate evidence and available build history.

| Artifact | Encoding and reason |
|---|---|
| Scripted video and optional unscored demo | Silent H.264 in MP4, yuv420p, 24 fps with fast-start headers. Encode timestamped browser frames with pinned ffmpeg. The fixture already uses this browser-playable codec and rate. Silence excludes host audio. Preserve wall-time playback and index source frame times and gaps. |
| Fixed stills | Lossless PNGs from the same viewport at 4, 14, 26, 38 and 50 seconds. These are the task-1 fixture offsets. Select the last observed frame at or before the offset and record its actual time. Mark a missing interval explicitly. PNG keeps small labels readable. |
| Build time-lapse | Keep one ordered PNG per observed snapshot that renders, using its public-fixture entry view. Link each to its build offset, snapshot digest and replay result. Assemble with ffmpeg as silent H.264 MP4, one second per slot with an elapsed-time caption. Use a labelled slate for missing or unrenderable slots so a failure never borrows a later image. PNG frames allow inspection and the MP4 plays the sequence without rebuilding. |
| Session replay | Keep the private omp session from the run. Use `omp --export` for offline HTML playback. For a release candidate, first run `omp anonymize` on a private working copy and export only its anonymized output. RFC-0018 scans the result. Record a reason when no session exists, as with the null agent. |

Write the index and checksums outside contestant mounts. Pre-seal artifacts can enter the original manifest. A post-seal capture gets a separate checksummed index linked to the RFC-0016 seal digest. Pin tool versions and effective ffmpeg arguments. A dropped frame, encoder failure or missing action stays visible in the index. Record capture errors independently from gate and probe results.

### Task-1 fixture contract

Retain the existing versioned fixture shape and relative paths. Fixture `video.mp4` is a condensed 640 × 360 H.264/yuv420p MP4 at 24 fps. `screenshots/tNNN.png` is 960 × 540. `timelapse/sNN.png` is an ordered array of 640 × 360 PNGs with snapshot IDs, build offsets and gate states. `session_replay` points to the schema's synthetic `session.json` timeline. These compact media support side-by-side viewer tests. Keep `demo` optional and use `video: null` plus `video_missing_reason` on a gate failure. The capture index may link the full time-lapse MP4 and exported HTML alongside the native frames and timeline. Fixture changes affecting the delivered task require RFC-0004's new task version. [Fixture schema](../tasks/01-viewer/starter/fixtures/schema.json)

## What ships it

Archive a known-good capture with the calibrated plan and verify each file hash, codec, dimensions, playback duration, five offsets and input-to-frame links. Open the MP4, PNGs, HTML and fixture timeline offline. Replay two different snapshot states and a missing slot in order. Provide a failed-gate control with a missing-video reason. Prove the agent cannot see snapshots and that capture did not enter build wall time. Keep bubblewrap evidence **jailed, unofficial** and private. The release needs the disposable-container repeat and RFC-0018 privacy decisions for each candidate artifact.

## Comparability note

0.4 keeps `score/0.3` and every 0.3 probe unchanged. Capture is descriptive. Record differences in plan, fixture version, cadence or encoder when comparing images or build histories. Reference-machine capture and efficiency measurements belong to RFC-0024 and RFC-0025 in 0.7.

## Dissent

- **Architecture** wanted “time to first working version computed offline from shadow snapshots”. The synthesis recorded the dissent. RFC-0047 adopts the observation as an unscored interval. AA-3D's “first complete page at 6 min vs nothing until minute 42” illustrates the distinction from completion time.
- **Delivery** placed capture last in 0.x: “0.9 Watchable: RFC-025 Capture, with the scored-pass video, a time-lapse from changes.jsonl or turn snapshots, replays passed through omp anonymize, and the demo.”

## Open questions

How often do the five fixed stills catch an action still in flight across the calibrated layouts? Report this with the first capture batch.

## References

- [Council synthesis, product, delivery, architecture and dissent](../docs/council/2026-11-28-v0-council.md) · [Prior art §§1c, 2 and 5, AA-3D and 3DMark](../docs/research/2026-11-28-prior-art.md)
- [Task-1 starter](0004-task-01-starter-kit-v1.md) · [Gate](0008-app-gate-v1.md) · [Navigation](0013-task-01-probes-v1.md) · [First working build](0047-demo-explorer-and-first-working-build.md)

## Clarifications at acceptance (2026-11-29)

Accepted by the lmark Lead under the owner's delegation (owner veto stands).

- **Point-in-time views in bubblewrap mode.** The builder picks the mechanism (a filesystem snapshot, a reflink or
  plain copy followed by a change check, or a brief recorded freeze of the contestant's process tree). The choice is
  written into the timing protocol and its pause or overhead is measured on the ship controls. A copy that the check
  cannot prove coherent is a gap, as the text says; it is never repaired from a later state.
