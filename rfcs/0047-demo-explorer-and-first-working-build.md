# RFC-0047: Demo, explorer and first working build

- **Status:** Accepted (2026-11-29)
- **Version:** lmark/0.4 capture, lmark/2.0 game modes
- **Prerequisites:** RFC-0002, RFC-0008, RFC-0016, RFC-0017. Game modes also require RFC-0039.
- **Decisions:** [2 (sandbox), 3 (brand clearance), 8 (host aliases)](README.md#decisions-2026-11-28)

## Summary

Show the measured pass, let a viewer explore the output and show how it evolved during the run. Report the time between the last observed gate failure and the first observed pass as an unscored interval.

## Motivation

Architecture asked for “time to first working version computed offline from shadow snapshots”. A final build cannot show when the viewer first loaded the right data. AA-3D illustrated the difference with early and late first complete pages. 3DMark distinguishes the measured test from the demo and free explorer. The Arca coverage review found that DESIGN.md lacked a checkable contract linking these views to a run. [Council](../docs/council/2026-11-28-v0-council.md) · [Prior art §§1c, 2 and 5](../docs/research/2026-11-28-prior-art.md) · [Decision brief](../docs/decisions/2026-11-28-astra-brainstorm.md#proposed-rfc-scope)

## Specification

### What opens from a run

| View | Evidence and behavior |
|---|---|
| Measured pass | Link the RFC-0017 video, its timed PNGs and input timeline to the measured pass ID, run ID, submission digest and score snapshot when scored. Seeking a still opens that moment in that pass. If no measured recording exists, give its missing reason. |
| Unscored demo | Link a separately labelled, scripted presentation using public fixtures. A replay or edited clip has its own ID and playback clock. |
| Explorer | Open the same archived public-fixture output for free navigation, isolated as untrusted content. Record its digest. Disable the link with a reason when there is no working output. Never link a hidden build or a private preview address from a public page. |
| Build history | Link the RFC-0017 snapshot PNG sequence, time-lapse MP4 and omp session replay. Display elapsed build time, coverage gaps and the gate receipt for each observed result. Publish only cleared derivatives under RFC-0018. |

For task 1, use RFC-0007's private owner preview for interactive access and RFC-0017's offline build-host capture. External serving also needs RFC-0021's isolation. Task 2's seeded measured route, unscored game demo, free explorer and step/play contract all wait for RFC-0039 in **2.0**.

### Clock and observations

Use RFC-0017's baseline, 600-second slots and final snapshot. At delivery, sample build-host UTC and monotonic time together. Record the pair, RFC-0003's signed delivery-to-`t0` offset (`t0 − delivery`), and the end pair. For monotonic observation M, elapsed build time is `(M − M_delivery) − (t0 − delivery)` in the same units. The trusted baseline represents the starter at elapsed zero. Align the frozen final submission to `t_end` only with evidence it is the same state. Use actual capture instants for periodic slots. Keep scheduled time, actual elapsed time and wall-clock samples. Do not use file mtimes, agent commits or the later replay clock. If clocks cannot be reconciled, a host restarts, or the available copy spans changes without a point-in-time view, mark the observation unverified. Never move a late frame back to its planned time.

After the run, verify the signed chain and each available archive. A broken signature or chain makes the history unavailable. If the chain verifies but a referenced snapshot blob is missing or corrupt, flag full-bundle verification as failed. A private diagnostic may use the intact observations, marked uncertified. In observation order, restore each into a fresh gate sandbox of the recorded mode. Apply all of `app-gate/1` with the same pinned task, two fixture sets, toolchain, image or jail, registry-only locked install, offline builds, browser widths and network checks. The official verifier supplies hidden material under RFC-0004 and RFC-0012. Capture for viewing uses only the public-fixture output. Preserve hash-linked verdicts and reasons separately from the original final gate. Keep replaying after the first pass to show later regressions.

- Take the first **observed pass** and the latest **measured fail before it**. Report both snapshot IDs, digests and offsets, with interval `(fail, pass]`. Without an earlier observed fail, use `[0, pass]` with “run start” as the lower-bound source. A verified baseline pass gives `[0, 0]`.
- Missing slots, damaged archives and unverified gate results contribute no endpoint. List each gap and show the actual interval width. An absent snapshot may widen it beyond ten minutes. A later regression leaves the first observed pass in place. An earlier unobserved transient pass is possible.
- With zero observed passes report **never observed**, the number of passes, measured fails, missing slots and unverified results, and the period actually covered. With no usable chain or observations, identify the coverage as unavailable. Keep the distinction between an unavailable history and a fully observed series of failures.

### Replayable example

The clock below is synthetic. The archive inputs and gate verdicts come from W10's private, reproducible task-1 controls. Pin its control index to SHA-256 `8ac0c87a6b6e3c63bb8f36a5d912563c5cdcbf4621e8f06ba1854bf85aba819f`. Use the indexed archive SHA-256 and the gate receipt's `checks` and `gate_exit` for each row. The receipt's outer status records successful *calibration*, including an expected gate failure. [W10 evidence and rebuild instructions](../docs/reports/2026-11-29-w10-controls-report.md)

| Slot | UTC on the same day | Input | Gate observation |
|---|---|---|---|
| Baseline | 10:00:00 | `starter-only` | Fail, both hidden entry data checks |
| 1 | 10:10:00 | `starter-only` | Fail, same archive |
| 2 | 10:20:00 | Missed snapshot | No verdict |
| 3 | 10:30:00 | `viewer-control/1` | Pass, all 31 checks |
| Final | 10:31:24 | `starter-only` | Fail, later regression |

For this example delivery and `t0` coincide at 10:00:00. To replay, restore the named control archives in row order, check each against its index digest, and apply W10's sealed-copy `lmark gate` procedure with its pinned verifier inputs. Retain the measured checks. To check the bounds independently, read the existing W10 verdicts for the two digests, order the table by UTC and subtract `t0` from the endpoints. The first pass at 10:30 is 1,800 seconds. The preceding measured failure at 10:10 is 600 seconds. The result is **(600, 1800] seconds**, width 1,200 seconds. Replacing the baseline with the passing control gives **[0, 0]**. Using only the failing control for all present rows gives **never observed**, four failures and one miss.

## What ships it

For 0.4, retain the snapshot archives and schedule, sealed source, pass inputs, gate receipts, capture index and derived interval for one chronological replay. A second verifier must reproduce both endpoints from those inputs without reading the derived interval. Exercise first-snapshot pass, no pass, a lost slot and a later regression. Open the measured-pass links against the same input ledger, then open the demo, explorer and build history independently. A missing or withheld artifact has a visible reason. Bubblewrap exercises these paths privately as **jailed, unofficial**. The release needs the RFC-0005 disposable-container repeat. The 2.0 milestone repeats the linkage and replay with RFC-0039's game gate and modes.

## Comparability note

0.4 keeps `score/0.3` and every 0.3 probe unchanged. First working build is a sampled, unscored observation. Compare intervals only with the gate revision, task version, sandbox, cadence and coverage visible. RFC-0003's completion time and the final gate retain their own meanings.

## Dissent

The orchestrator seat added this scope after synthesis. Architecture's “time to first working version computed offline from shadow snapshots” is adopted here with measured bounds. Delivery's later 0.9 placement of capture is recorded in RFC-0017.

## Open questions

How wide are the intervals on runs with missed or unverified snapshots? Record the distribution before proposing a different cadence.

## References

- [Arca decision and coverage review](../docs/decisions/2026-11-28-astra-brainstorm.md#proposed-rfc-scope) · [Council, architecture dissent](../docs/council/2026-11-28-v0-council.md)
- [Run clock](0003-clean-room-run-protocol.md) · [App gate](0008-app-gate-v1.md) · [Signed evidence](0016-tamper-evident-record.md) · [Capture formats](0017-capture-v1.md) · [Game milestone](0039-task-02-game.md)

## Clarifications at acceptance (2026-11-29)

Accepted by the lmark Lead under the owner's delegation (owner veto stands).

- **Scope.** Accepted for the 0.4 task-1 part. The 2.0 game modes stay Draft inside this RFC until RFC-0039 is
  written in full.

## 2.0 game milestone — Accepted (2026-11-29)

- **Version:** lmark/2.0 "Game task"
- **Prerequisites:** The Accepted 0.4 milestone above and RFC-0039. Use RFC-0024 for reference capture.

### Summary and motivation

A viewer can watch the exact Dusk Regatta pass behind a measurement, see a short presentation, or take the helm. The three views answer different questions. A race steered by a visitor cannot reproduce the fixed camera route. RFC-0017 supplies the capture formats and clock evidence. RFC-0039 supplies the game, route and rendered-scene gate.

### Specification

| Run-page link | Source and behavior |
|---|---|
| **Measured pass** | Attach the read-only observer before the timed reset of the public RFC-0039 benchmark route. Record the 96-second pass through its eight levels. Bind the run and seal, static output digest, seed, route digest, pass ID, gate, browser/adapter, host role, capture policy and any score snapshot to the same frame and GPU-stage ledger. Index the eight route-aligned PNGs with requested offset, actual tick/time, level and frame ID. Opening a still shows the source PNG and seeks to its time in the same pass. Show unavailable stage timings and capture gaps. |
| **Unscored game demo** | Use the same archived game and a public seed. Script a separate presentation of the boat at dusk, buoy rounding and storm at the harbour. Give it its own route or input ledger, pass ID and playback clock. Label edits and open the demo independently of the measured-pass link. |
| **Playable explorer** | Open the archived static game at its ordinary entry with a public course. Show keyboard and pointer controls and allow a fresh race. Verify the served digest and isolate the untrusted output under RFC-0021. The visitor's actions have no route to the verifier or the player's private step session. |
| **Build history** | Use the Accepted 0.4 snapshot clock, signed chain, missing-slot rules and bound calculation above. Restore each intact game snapshot in a fresh sandbox. Apply RFC-0039's whole game gate to that snapshot. Index public game stills, the time-lapse and session replay by the original run and elapsed build offsets. “First working” means first observed rendered-scene gate pass. A self-play win has its own later receipt. |

Use RFC-0017's time-stamped source frames, silent H.264 MP4, PNG stills, encoder pin and post-pass encoding. If an exact source frame would be lost in the 24 fps conversion, retain the source PNG and link its actual timestamp to the nearest playback frame. Label the preview accordingly. An absent recording of the measured pass has a missing reason. A later recording is a replay with a new ID. A failed gate can still have build history. Disable an unavailable explorer and explain why. A private seed, route or play transcript may have a private receipt. Only a cleared public-route pass can supply public measured media, and only for its own measurements.

Follow RFC-0024 for an authorized reference batch with constant observer policy. Label build-host captures at their source. Use the original build clock for history even when a static pass is later measured on the reference GPU. Only the verified static bundle and trusted recorder enter the approved reference window. Both builder and player stay off the owner's Mac. Keep all jailed results and derivatives private. External links also require eligible container provenance, RFC-0018 clearance and the existing release authorization.

### What ships the 2.0 milestone

- From one gated, container-built game, open the three views. Match the explorer digest to the archived static game. Show a visitor steering it. Compare the demo and measured-pass IDs. For each of the eight measured stills, recover the source frame, route tick and ledger row from the sealed inputs. Verify one stage marked unavailable and one missing-frame case without inventing a value or image.
- Supply an owner-authorized reference capture under RFC-0024. Record the observer overhead and its policy in the batch receipt. Demonstrate a separate replay cannot fill a missing measured-pass link and a private route never appears in a release inventory.
- Have a second verifier recover the first-working interval from snapshot digests, original build times and game gate receipts. Include a missed slot, a failure after a pass and a game that never passes. Preserve the individual attempts and label the coverage.

### Comparability, dissent and open questions

Demo, explorer and first-working bounds are unscored. Compare capture or intervals with their route, clock, gate, cadence and coverage visible. Changing the camera or observer changes the measurement series under RFC-0039 and RFC-0024. The 2.0 multi-task composite is not comparable with 1.x. Per-task scores stay comparable under their frozen contracts.

Architecture's “time to first working version computed offline from shadow snapshots” applies to the game gate. The original dissent on capture timing is recorded above and in RFC-0017. The open measurement question is how much the simultaneous observer costs on the reference GPU. Record that cost on calibration controls before comparing captures.

### References for 2.0

[Game and pass contract](0039-task-02-game.md) · [Capture formats](0017-capture-v1.md) · [Reference measurements](0024-m5-pro-protocol.md) · [Untrusted output](0021-bootstrap-site-and-untrusted-output-serving.md) · [Publication scrub](0018-publication-privacy-scrub.md)

- **Acceptance of the 2.0 part (2026-11-29).** Accepted by the lmark Lead under the owner's delegation (owner veto
  stands), with RFC-0039.
