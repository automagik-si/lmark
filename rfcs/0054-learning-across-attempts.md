# RFC-0054: Learning across attempts

- **Status:** Accepted (2026-11-29)
- **Version:** lmark/2.x pilot
- **Prerequisites:** RFC-0002, RFC-0003, RFC-0027, RFC-0049, RFC-0050
- **Owner decisions:** One fixed prompt per task revision. Owner-local use and outward release require separate typed approvals under RFC-0049.

## Summary

Measure whether an agent's own notes help it solve a fresh variant on its next attempt. Plot success and cost for paired memory and reset sessions, then measure transfer on a reserved variant. Both arms belong to an unscored learning track beside the composite. Adding the measure to an index requires a later RFC.

## Scope (Arca decision)

Compare reset sessions with sessions allowed access to recorded memory across matched fresh variants. Fix system settings, record which memory each session receives and plot success and cost by attempt. Report transfer to a held-out variant.

## Motivation

The council found that startup skills and cached context could change what an agent sees even on its first prompt. Hidden siblings also matter because a public solution can teach a later system the answer. A fresh profile limits accidental carryover. Giving both arms the same sequence lets us ask whether the notes help even when a later variant happens to be easier. [Council, architecture lens](../docs/council/2026-11-28-v0-council.md) · [Hidden siblings](0035-hidden-siblings-and-contamination.md) · [Prior art, hidden variants and repeats](../docs/research/2026-11-28-prior-art.md)

## Specification

### Register the panel and its order

Before any run, freeze one owner-local RFC-0050 family, generator revision, seeds, rule sheets, starter and independent verifier. Select five distinct fresh practice variants and one fresh held-out variant from the same matched bank. Apply RFC-0050's structural and sheet-length matches, five unseen cases per variant, blind solvability check and duplicate and exposure checks across the panel. Reserve the transfer variant and its cases before selecting the practice order. Only the custodian sees future sheets, seeds and cases. Each variant has its own task revision and the same fixed prompt across systems and arms. The prompt explains the notes file once. Deliver it byte-identically with the current sheet in the starter.

Register five independent pairs of sessions per system. A pair comprises one memory sequence and one reset sequence. Apply the registered seeded permutation to the five practice IDs. Pair one receives that order, pair two receives its one-place rotation, and so on. Thus each practice variant occurs once at each position in each arm. Both arms finish on the same reserved sixth variant, which no attempt in that sequence has seen. Use the same panel and orders across systems. Counterbalance which arm runs first as evenly as five pairs allow. Record the seed, permutation algorithm, resulting orders and arm schedule privately.

Five pairs is an uncalibrated pilot size borrowed from RFC-0027 for an exact interval. Five practice variants balance every practice position with that many pairs. One reserved transfer variant limits the pilot to a single, clearly identified test of transfer. These are pilot design choices. The result describes this panel.

### Carry one artifact

Every attempt, including transfer and retries, starts in a fresh RFC-0005 container and fresh RFC-0003 omp profile from the same template. Fix the model weights throughout the panel. Pin effort, harness flags, tools, serving settings, limits, cache policy, timer and telemetry. Exclude prior workspaces, conversations, assistant memory services, caches containing earlier requests and grader feedback. Check effective mounts, routes, profile and delivered prompt before accepting an attempt. Use RFC-0049 owner-local inference and verification.

Both arms see the same file interface. Supply a read-only UTF-8 text file as input and allow the agent to write a replacement note during the timed attempt. It may record its own methods, observations and examples. Use a single plain file of at most **4,096 bytes**, including newlines, measured before any decoding. This uncalibrated pilot budget gives room for a short worked example and limits copying previous work. Never execute the file or add its contents to the user message. Start both arms empty. On memory attempts use the preceding counted attempt's sealed replacement. On reset attempts always supply the empty file, even when the previous attempt wrote a valid note. Both arms pay for reading and writing within the same attempt budget.

At run end the runner seals the submitted output before grading. Accept only a regular file within the budget and encoding. An absent or invalid replacement yields an empty input next time. Record the reason and measured size when available. Never truncate, repair or curate a note. In the private ledger record pair, arm, attempt position, variant, run ID, input source, input and accepted output byte counts and SHA-256 digests, including the empty digest. Bind the actual delivered bytes, rejected-output evidence, workspace seal and trajectory to the immutable RFC-0002 record through a versioned derived manifest. Verify every handoff by digest. An unexplained digest mismatch or lost seal leaves the handoff unverified and dependent observations pending. A disclosure of held-out material compromises the rotation under RFC-0049.

### Read the curves and the transfer result

After sealing, use the independent, calibrated RFC-0050 checker on the fixed five unseen cases. For this pilot, success requires all five answers correct. This strict pilot endpoint asks whether the solver handles the entire declared panel. Retain the case fractions to show partial progress. An observed wrong or missing answer on a working checker, measured gate failure or confirmed hard integrity finding establishes failure. Otherwise a missing required observation leaves success pending. Keep measured failures and their resource use in the curves. Apply RFC-0003 attribution. An infrastructure retry uses the same slot, variant and sealed incoming bytes, links to its predecessor and discards the interrupted attempt's outgoing note. A system-charged attempt uses its slot. Recheck verifier faults on the same sealed output.

For each arm at each practice position plot successes per five registered sequences and mean cost per counted attempt. Show token counts by type and local inference-card kWh with RFC-0030 units. Label API price unavailable for local inference. Show end states, cap hits, observation counts and retry overhead separately. Include failed attempts in cost means. At transfer report the same outcomes in a separate column. The transfer effect is the mean paired memory-minus-reset success difference in percentage points. Use the same paired difference at each practice position and for each cost measure in its own unit. A missing required value leaves the affected estimate and interval pending. Keep unaffected measures available.

Use the RFC-0027 exact 95% interval for every point and paired difference. Enumerate all 3,125 ordered five-index draws with replacement over **whole session pairs**. Use the same selected pairs for both arms and every position, including transfer. Recompute each mean, sort and interpolate at zero-based positions (3,125 − 1) × 0.025 and × 0.975. Record method exact, metadata seed 0 and unrounded results. These are pointwise intervals over registered sequences, conditional on the variants. For example, four paired transfer ties and one memory-only success give +20 points with interval [0, 60]. A positive practice slope alone does not establish transfer.

## What ships it

- Complete one authorized owner-local five-pair panel in official RFC-0005 disposable containers. A second verifier reconstructs the seed order, prompt matches, fresh profiles, five balanced positions, withheld transfer sheet and every memory handoff from the private manifests.
- Demonstrate an empty first input, a valid handoff, a reset after a valid note, an oversized replacement, a mismatched digest, a system failure and a linked infrastructure retry. Reproduce the curves, transfer example and pending result for a lost observation from the sealed records.
- Jailed rehearsals and derivatives stay private and unofficial. Only reviewed aggregate curves or counts and opaque IDs cleared under RFC-0018 and separately approved by the owner may leave RFC-0049 custody. Retain notes, seeds, digests and trajectories locally.

## Comparability note

Neither arm fills a ranked main-index slot or joins any speed series, including when its RFC-0003 timing fields match another run's `time_key`. Keep the per-attempt timing record for audit. Compare within the same learning track, rotation, order plan, memory contract, verifier, run conditions and budget, apart from the registered system being compared. Changes to those conditions start a new panel.

## Dissent

This scope was added after the council synthesis.

## Open questions

How often does the byte limit bind, and how much does the held-out effect vary across new rotations? Record note sizes, rejections, interval widths and transfer results before revising the pilot.

## References

- [Arca decision and coverage review](../docs/decisions/2026-11-28-astra-brainstorm.md#proposed-rfc-scope) · [Immutable run record](0002-run-record-v1.md) · [Clean-room protocol](0003-clean-room-run-protocol.md) · [Sealed trajectories](0016-tamper-evident-record.md)
- [Five-slot intervals](0027-repeats-and-uncertainty.md) · [Process measures](0030-process-efficiency-ranking.md) · [Unscored pilot precedent](0048-cross-play-matrix.md) · [Owner-local custody](0049-owner-local-held-out-task-pool.md) · [Matched fresh variants](0050-novel-rules-and-generated-variants.md)

## Clarifications at acceptance (2026-11-29)

Accepted by the lmark Lead under the owner's delegation (owner veto stands). Unscored: it reports beside the composite
until a later RFC says otherwise. Official pilot evidence waits for RFC-0005 containers; jailed results stay private.

- **Separate track.** Memory and reset sessions never fill a main-index slot and never join a speed series, even when their timing keys match (RFC-0003 `time_key`).
- **Pilot values.** The 4,096-byte note, five session pairs, the five-position rotation and one transfer variant are uncalibrated pilot values.
