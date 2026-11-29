# RFC-0041: Load ramps and stability loops

- **Status:** Accepted (2026-11-29)
- **Version:** lmark/2.0 "Game task"
- **Prerequisites:** RFC-0039
- **Owner decisions:** RFC-0024 governs each use of the reference Mac. Decisions 2 and 8 govern container provenance and hardware-role aliases. [Decision register](README.md#decisions-2026-11-28)

## Summary

Report the first load step at which *Dusk Regatta* exceeds 16.7 ms per presented frame. Then replay the same course 20 times to measure how much frame rate falls between the best and worst loop. Report headroom and stability separately. A consistently slow game can be stable.

## Motivation

The synthesis calls for “Load ramps and stability loops.” On AA-3D's CPU-only machine with light scenes, “speed does not separate models”. Delivery requested “the GPU performance harness with load ramps and stability loops ≥97%”. Prior-art row 5 proposes scripted camera and input timelines, increasing entities, lights and resolution against a 16.7 ms budget, and a 20-loop stress test. [Council, architecture, delivery and product](../docs/council/2026-11-28-v0-council.md) · [Prior art §§1c, 2, 5 row 5 and 6](../docs/research/2026-11-28-prior-art.md)

## Specification

### Freeze the replay

Use a sealed, gated RFC-0039 static game. Each pass begins with the same seed and benchmark reset. Play the same tick-indexed camera keyframes over ticks 0–5760 at 60 simulation ticks/s. Preserve all eight 12-second levels, including their sea, cloud and rain progression. Record the entire driver timeline: arm observers before reset, set the registered load at reset, issue zero keyboard, pointer or step events, and stop at tick 5760. The boat follows the benchmark trajectory. The scripted input timeline is empty by design. Check the observed input log, poses and the eight route checkpoints against the plan. Play mode, the demo and the explorer use separate pass IDs.

Pin the task, starter, seed/route digests, load plan, game and static digests, viewport, DPR, render dimensions, refresh, browser, adapter, capture policy and observer version. Use a real GPU for a reference result. Apply RFC-0024 to each reference window, including owner authorization, mains, idle thermals, anchor check and interruption rules. A build-host replay is a **build-host rehearsal, not reference-machine**. A software renderer can exercise the driver. Its timings identify that renderer alone.

### Increase one dimension at a time

The following pilot steps apply to separate 96-second passes. The baseline is the ordinary seeded scene at a fixed 1440 × 900 viewport and DPR 1. Keep the other axes at baseline. Each workload must still render the boat, course and weather at every level.

| Axis | Steps, in order | Verifier check |
|---|---|---|
| Entities | Add 0, 16, 32, 64, 128 visible procedural marker buoys to the ordinary scene. Use a fixed seed and the same placements for the first N markers at each step. These markers do not affect race targets or physics. | Check the instance count and drawing evidence at a registered wide view. Check marker coverage on the scene image as the count rises. |
| Lights | Add 0, 1, 2, 4, 8 active local lights at registered course positions, with fixed radius, colour and intensity. | Check the active lights in the submitted rendering work and their contribution to visible water or hull pixels, including a same-tick lights-off control. |
| Resolution | Render the same view at 720 × 450, 1440 × 900, 2160 × 1350 and 2880 × 1800, then present at the fixed viewport. | Verify physical colour/depth target dimensions and presentation. Hold camera, CSS size and quality fixed. Disable dynamic resolution for the pass. |

Freeze the marker mesh and placement rule, light definitions, render targets and verifier controls in a versioned public starter contract before a comparative cohort. The stress settings are optional arguments to benchmark reset in that revision. Calling the original two-argument reset selects the unmodified baseline. An accepted RFC-0039 build may implement only the original interface. Record an unsupported step as unavailable on that build. Any change to the delivered interface opens a new task version under RFC-0039. Never patch an archived submission to make it support a ramp. A claimed count without verified work yields no headroom figure.

For each axis start at its first step. At each step take a predeclared block of five consecutive identical passes (or the larger RFC-0024 repeat count registered for the batch). Keep every pass. In each level omit its first and last second for steady-scene timing. Within the central half-open ten seconds count distinct scene frames from independent browser presentations joined to the RFC-0039 frame ledger. Record actual presentation gaps, stalls and GPU-stage availability for the full pass. Count a frame once at its presentation time. A complete observation with no new frame has rate zero. A broken observer leaves the rate unknown.

For each level compute fps = counted frames / 10 s and effective ms/frame = 1000 / fps (unbounded at zero). Report the median effective time over the repeats at each level. A step breaks the budget when **any level's median exceeds 16.7 ms**. Compare before rounding. Show the level, repeats, last passing step and first breaking step, including a break at the first step. Stop that axis at the first measured break. If all steps pass, report “at least” the last tested step. If evidence is incomplete, show where the ramp ended and leave its crossing unresolved. A broken gate or invalid workload cannot establish a timing crossing.

### Repeat the course under sustained load

Register one block of **20 consecutive baseline passes**, including all eight built-in load levels on every pass. Warm up once with the same full route, then reset the scene between loops with no deliberate cool-down, browser relaunch or settings change. Preserve the clock across resets and report the elapsed gaps. This fixed workload gives every build the same stress exposure, even when two builds break the budget at different steps.

For each loop compute the **harmonic mean** of its eight trimmed scene rates, `8 / Σ(1 / scene_fps)`. A measured zero in any scene yields loop fps zero. Use RFC-0010's series method: predeclare the block, keep the attempts in order, compute sample CV over loop rates and compare worst to best. For positive best fps, **Frame Rate Stability = 100 × min(loop fps) / max(loop fps)**. If all rates are zero, report no rendered throughput and a failed block. Report CV as undefined for an all-zero mean. Pass requires a complete error-free block and **at least 97%**, inclusive before rounding. For example, a best loop of 60 fps and a worst of 58.2 fps meet the pilot threshold exactly. Publish CV as a diagnostic. RFC-0010's task-1 wall-time limits and inference soak apply to serving runs.

A witnessed game crash, device loss or rendering failure fails the series. A lost observer, failed calibration or interrupted authorized window leaves it inconclusive unless an observed failure already settles it. Preserve all evidence, including the failing loop and any unfinished exposure. A retry begins a new block. A second verifier must be able to recover the verdict from pass IDs, ordered timestamps, frame counts and the event log.

## What ships it

- Retain the ramp manifest, controls and pass ledgers for a gated RFC-0005 disposable-container game in an owner-authorized reference batch. Verify each axis changed only the stated workload. Demonstrate a crossing, a capped ramp and an unsupported or ignored setting on calibrated controls.
- Recompute per-level rates, one boundary verdict, all 20 loop rates, CV and the worst/best percentage. Include a threshold equality, a measured failure and an observer gap. Link any RFC-0047 measured capture to its own pass. A complete, reproducible failing stress result is valid evidence for the method.
- Label the host role and preserve every attempt. Jailed results and derivatives stay private and unofficial. Only the official container and cleared evidence qualify for release.

## Comparability note

These diagnostics add no points or new gate failure to an existing task score. Compare the same stimulus, route, dimensions, scene trim, repeat count, batch and environment. Preserve capped and missing results. A changed load schedule, budget or stability threshold needs a new measurement revision. A changed task interface also needs a new task version. Existing per-task snapshots retain their pins.

## Dissent

No lens disagreed with this scope.

## Open questions

Do the pilot maxima reach a budget crossing on representative games? Can independent controls verify added lights and markers in different renderers? Record censored ramps and failed checks before changing the schedule. The 97% threshold remains a pilot until reference evidence shows the spread.

## References

- [Council, architecture RFC-0029, delivery RFC-031 and product RFC-0102](../docs/council/2026-11-28-v0-council.md) · [Design, game performance](../DESIGN.md) · [3DMark and AA-3D](../docs/research/2026-11-28-prior-art.md)
- [Stability method](0010-stability-bar.md) · [Reference measurements](0024-m5-pro-protocol.md) · [Benchmark route and levels](0039-task-02-game.md) · [Capture modes](0047-demo-explorer-and-first-working-build.md)


## Clarifications at acceptance (2026-11-29)

Accepted by the lmark Lead under the owner's delegation (owner veto stands).

- **Task-2 interface.** The stress controls (marker buoys, lights, render scale) are folded into the task-2 prompt
  and kit before its first comparative run, as a new prompt hash under RFC-0039's clarification; games built
  without them show the ramps as unavailable. The 97% loop limit and the steps are pilot values.
