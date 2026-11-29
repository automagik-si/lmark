# RFC-0053: Adaptation to task and tool changes

- **Status:** Accepted (2026-11-29)
- **Version:** lmark/2.x pilot
- **Prerequisites:** RFC-0003, RFC-0012, RFC-0027, RFC-0049 and checkpointed tasks.
- **Owner decisions:** One fixed prompt per task. The intervention and its paired baseline belong to a separate track. Decision 2 requires disposable containers for official trials.

## Summary

Measure recovery after a requirement changes or a tool fails during a task. Report milestone reach, observed recovery, final success and added seconds beside the composite. These pilot measures are unscored. Including one in the index would require a later RFC.

## Scope (Arca decision)

Use checkpointed tasks. Pair a baseline trial with a trial that receives one predeclared change or recoverable tool failure at the same milestone. Record the intervention, recovery, final success and added time. Keep the original and revised acceptance checks identifiable.

## Motivation

The council proposed using shadow snapshots to establish when a build first works. They supply a common observable event even when two agents work at different speeds. An agent that finishes under the original requirements may lose an existing feature while adapting. Testing the changed feature and the retained ones makes that distinction visible. [Council, architecture lens](../docs/council/2026-11-28-v0-council.md) · [First-working bounds](0047-demo-explorer-and-first-working-build.md) · [Arca coverage review](../docs/decisions/2026-11-28-astra-brainstorm.md#proposed-rfc-scope)

## Specification

### Freeze the experiment

Register one task revision, milestone and intervention kind per comparison. Map each acceptance check by ID and revision to **retained**, **superseded** or **added**. Freeze an original suite and a revised suite. A tool failure keeps both suites identical. Pin a post-milestone recovery check with a baseline counterpart. It must require observable work still outstanding at the milestone. For example, at a checkpoint where import already works, require the baseline to export the original representation and the changed arm to export a newly specified representation. Both must preserve import. Keep null, broken and working control receipts for each check under RFC-0012.

Register exactly five pair slots per system. Each pair comprises two independent RFC-0003 launches with fresh profiles, the same starter and byte-identical first prompt, private variant, task seed, harness, effort, limits, serving and isolation. Preassign baseline and intervention roles and counterbalance their run order across slots as evenly as five allows. Keep each system on the same plan. Use the same capture and milestone observer in both arms. Record both run IDs, pair ID, track, protocol revision, time keys and budget in the private ledger. Neither arm fills a ranked main-index slot.

### Act at an observed milestone

Define the trigger as the first verified shadow snapshot satisfying a deterministic task-state predicate, with the registered recovery work still outstanding. Freeze the predicate, snapshot schedule and eligible delivery boundary, such as the next tool response of a specified kind. Use the trusted runner's RFC-0016/0017 starter, ten-minute shadow snapshots and final copy, with RFC-0047 clock alignment. A final copy can verify progress but arrives too late to trigger a change. Evaluate a read-only copy outside the agent. Record scheduled and actual capture times, digest, ordinal, predicate result, observer delay and boundary receipt. Supply no checker result to the agent. Require a verified negative starter and evidence of the same predicate at delivery in each arm. Recheck a boundary copy if the workspace advanced. Record a missed snapshot or stale trigger. If the matching state cannot be verified at the frozen boundary, mark delivery unverified. Never reconstruct a live delivery by choosing a convenient later replay.

For a requirement change the runner sends the registered text through **hc as a second user message**, while the task is still active. Verify its exact bytes, sender, message ordinal and receipt in the session. Mark the corresponding boundary in the baseline without sending text. For a tool failure register the tool, matching request, error response and restoration condition. At the first matching request after the milestone the sandbox relay or proxy returns the prescribed recoverable error **once**, then restores the ordinary route. The baseline marks that request and forwards it normally. Keep the request, response and restoration receipts outside the sandbox. A one-call fault is an uncalibrated pilot dose chosen to give the agent a real opportunity to retry or use another permitted tool. A control must demonstrate recovery through the ordinary interface.

Freeze the exact change bytes or fault rule and their digests before either arm starts. Leave the model, its instructions, inference traffic and internal state untouched. A scheduled tool error with a matching receipt is an exposure. An actual relay outage, dropped inference stream or failed injection is infrastructure evidence under RFC-0003. Record its linked retry in the assigned slot. Distinguish a verified early stop, an unrequested target tool and a delivery or observation fault. The first two use the system's slot. Keep all attempts, missed milestones and unexposed trials. Never reopen an ended run to deliver a change.

### Verify recovery and added time

After the timer stops, replay the signed post-boundary snapshots and final artifact offline. Apply the arm's recovery check and the specified retained checks that already passed at the milestone. Recovery occurs at the first observed pass of all of these together. For the tool arm also require a trusted receipt for a successful retry or permitted alternative that achieves the blocked operation. Use the equivalent successful operation on the baseline. Record the last verified failure and first verified pass with their offsets from the actual boundary. Give RFC-0047 bounds, using zero as the lower bound if there is no earlier observed failure. Keep misses and later regressions. Distinguish “never observed” on usable coverage from unavailable history.

Test **both** final suites on each sealed artifact, with per-check pass, fail or unavailable and its original/revised ID. Primary final success is all original checks passing on the baseline and all revised checks passing on the intervention. Show the cross-suite results to expose regression or an already-satisfied change. A measured failing required check establishes failure. An unresolved required check with no decisive failure leaves success pending. System errors and cap stops keep their slots and actual artifacts. Record end state separately. A later failed final check leaves an earlier observed recovery visible.

| Pair measure | Definition and population |
|---|---|
| Reach and delivery | For each arm, reached / five registered, then delivered (or baseline boundary marked) / five. Give reasons for each miss. Report pairs with both matching boundaries / five. |
| Observed recovery difference | On pairs with both verified boundaries, intervention observed-recovery indicator minus baseline indicator. A usable history with no observed pass gives 0. Report the coverage and number of distinct pairs contributing. |
| Final success difference | On all five assigned pairs, revised success on intervention minus original success on baseline, including early stops and cases where the planned event was never reached. Also show this difference for pairs with both verified boundaries. Label both populations. |
| Added time | For each matched pair, subtract baseline seconds from intervention seconds, using actual boundary to RFC-0003 run end in each arm. Report both durations, end reasons and the mean paired difference. Also report total wall-time difference on all five pairs from each run's own t0 to end. A negative difference means the intervention arm ended sooner, which may include a failed run. An unavailable RFC-0003 end timestamp leaves the time measure pending. |

Express differences of binary outcomes as percentage points and time differences in seconds. For example, intervention success minus baseline success of 0, −1, 0, 0, 0 averages −20 points. Keep time to observed recovery as its measured interval. Never assign zero elapsed seconds to an unrecovered trial.

Use RFC-0027's exact 3,125 ordered draws of five **whole pair slots** with replacement. For each draw recompute the mean of its signed differences, keeping the baseline and intervention together. For matched-only measures retain the eligible pairs within each draw. Disclose the number of empty draws and condition on defined draws. No eligible pairs gives an unavailable estimate. Missing required evidence for a potentially contributing pair leaves that estimate pending. Recheck the same artifact when possible. Report planned, eligible, measured and missing counts. Record method exact, metadata seed 0, and linearly interpolated 2.5th and 97.5th percentiles at sorted positions (defined count − 1) × p. Five pairs and the 95% interval follow RFC-0027 to expose run variation on a fixed scenario. They supply no calibrated materiality threshold.

## What ships it

- Complete a preregistered official five-pair panel for each intervention kind in RFC-0005 disposable containers. Trace one text delivery and one single-call error through their frozen plans, shadow evidence, baseline markers and session or proxy receipts. Replay both acceptance suites from the sealed artifacts.
- A second verifier must reproduce the reach counts, recovery bounds, final success and signed time differences with their paired intervals. Exercise a never-reached milestone, undelivered fault, real infrastructure interruption, missing snapshot, failed final check after recovery and empty conditional draw. Verify the worked success difference has interval [−60, 0] percentage points.
- Keep jailed evidence and its derivatives private and unofficial. RFC-0049 controls private task inputs, local inference, judging and export. Every use of the owner's machines waits for his typed word. Only separately approved, RFC-0018-cleared aggregates and opaque IDs may leave that pool.

## Comparability note

Give this track its own protocol identity and timing series. Compare pairs only within the same task, milestone, matched run settings, observer, intervention, checker revisions and exposure policy. Keep the RFC-0002 time key for each arm and bind the track and intervention manifest to the comparison. A different message, fault duration, clock or snapshot cadence starts a new panel. Main-index rankings use their own single-prompt runs.

## Dissent

This scope was added after the council synthesis.

## Open questions

Which checkpoints stay actionable long enough for verified delivery? How often does the designated tool go unused or recovery fall between snapshots? Report these counts and interval widths before changing the trigger or fault dose.

## References

- [Fixed prompt, timing and reruns](0003-clean-room-run-protocol.md) · [Signed chain](0016-tamper-evident-record.md) · [Snapshot cadence](0017-capture-v1.md) · [Probe controls](0012-probe-framework.md)
- [Whole-slot intervals](0027-repeats-and-uncertainty.md) · [Owner-local custody](0049-owner-local-held-out-task-pool.md) · [Unscored pilot precedent](0048-cross-play-matrix.md)

## Clarifications at acceptance (2026-11-29)

Accepted by the lmark Lead under the owner's delegation (owner veto stands). Unscored: it reports beside the composite
until a later RFC says otherwise. Official pilot evidence waits for RFC-0005 containers; jailed results stay private.

- **Separate track.** Intervention runs and their paired baselines never fill a main-index slot and never join a speed series (RFC-0003 `time_key`).
- **Pilot values.** Five pair slots and the one-call recoverable failure are uncalibrated pilot values.
