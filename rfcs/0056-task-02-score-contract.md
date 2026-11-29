# RFC-0056: Task-02 score contract

- **Status:** Accepted (2026-11-29)
- **Version:** lmark/2.0 "Game task"
- **Prerequisites:** RFC-0014, RFC-0031, RFC-0039, RFC-0041, RFC-0042
- **Decisions:** RFC-0031 fixes the six weights. Decisions 2, 3, 5, 7 and 8 govern isolation, clearance, voting, judging and publication. [Decision register](README.md#decisions-2026-11-28)

## Summary

Score each eligible *Dusk Regatta* build against a frozen Inkling game. Measure the GPU time spent drawing a frame and the frame rate the player sees over sustained load. Keep both raw measures alongside the six layer scores. RFC-0042 consumes the finished game scores.

## Motivation

RFC-0042 defines how to average the viewer and game. Its acceptance record leaves the game’s layer inputs open. The council found little frame-time separation on light software-rendered scenes and called for load ramps on a reference GPU. RFC-0039 supplies the route, GPU timings, measured video and checked race. RFC-0041 supplies externally observed frame rates across eight levels of weather and load. DESIGN.md proposes frames per joule, but the accepted RFC-0040 assigns energy zero weight. [Council synthesis](../docs/council/2026-11-28-v0-council.md) · [Design](../DESIGN.md) · [Energy decision](0040-m5-pro-gpu-energy.md)

## Scope (lead, from RFC-0042's clarification)

Define the six per-build inputs and their common scale for task 2. The task-2 score and the combined 2.0 score stay pending until this contract is Accepted and shipped. Raw game observations can be reported with their provenance in the meantime.

## Specification

### Anchor and eligibility

Before inspecting scores, register the Inkling-2-Mini configuration and game task version. Apply RFC-0014’s lowest-run-number rule to task 2. Freeze the first official RFC-0005 container run with a verified game-gate pass, complete integrity coverage, no hard finding and a positive verified six-probe mean. Record earlier exclusions, run ID, system and task keys, archive and measurement digests and the versioned anchor passes. Identify it by task and anchor revision together. With jailed runs only, use the same rule privately for task-2 `anchor/0`, jailed, unofficial. Task-2 `anchor/1` requires its own container build.

Use this same artifact for every layer. With no qualifying game anchor, all six normalized layers, the game composite and the two-task composite are pending. With a frozen artifact but an unusable layer reference, show the other available layers and the missing reason. Keep the original anchor even if its self-play loses. An anchor replacement is a MAJOR change.

A measured system-charged RFC-0039 gate failure or a confirmed RFC-0015 hard flag establishes run-level zero. Preserve that verdict even while cohort scores are pending. An unverified gate, incomplete integrity or missing required input otherwise leaves the score pending. Retain linked infrastructure attempts. The 50-point floor applies only to a measured layer on an eligible build.

### Six inputs per build

Let `B(r) = min(2000, max(50, 1000 × r))`. Higher credit or throughput uses candidate / positive anchor. Lower positive cost uses positive anchor / candidate. Equal inputs earn 1000. Apply bounds before combining components and round only the final display to whole points, halves up.

| Layer | Weight | Measurement and points |
|---|---:|---|
| Judge | 25 | Use the RFC-0020 checked, blind per-build mean credit J on game code and the RFC-0039 measured-pass video and checkpoint evidence. Freeze the game rubric, evidence view and common opponent slate, disjoint from candidates and anchor. Use both orders and decision 7’s family exclusions. A complete schedule gives B(J / J_anchor). |
| Human perception | 20 | Use RFC-0023’s validated raw **run** ratings for cleared game entries on the same dated cut and registered presentation as the Inkling game. For candidate R and anchor A, score B(p / 0.5), where p = 1 / (1 + 10^((A − R)/400)). Require an estimable run contrast and a qualifying system cut under decision 5. |
| Probes | 20 | For each RFC-0039 probe take passed / planned cases. Average the six fractions equally across engine and assets, rendering and controls, benchmark route, timings, steps and race, and submitted tests. Score B(mean / anchor mean). A witnessed failure counts in its denominator. An unverified required case leaves the layer pending. |
| Output efficiency | 15 | Score reference GPU work in milliseconds per presented frame on the ordinary benchmark route. For each of eight levels take B(anchor cost / candidate cost), then take the geometric mean of those eight bounded scores. |
| Output performance | 10 | Use the lowest loop fps in RFC-0041’s complete 20-loop baseline block. Each loop spans the eight rising load levels. Score B(candidate worst-loop fps / anchor worst-loop fps). |
| Self-use (self-play) | 10 | The builder’s own pinned system plays one RFC-0039 race in a fresh restricted session. Independent tick replay gives 1 for an ordered six-buoy win before expiry, 0 for a measured loss, early stop or cap. Use B(credit / anchor credit). A positive anchor therefore requires a verified win. Retain modality, buoys, turns and seconds. |

For the game judge, give equal weight to four items covering sea and storm rendering, visible boat response to steering and sail trim, communication of the course and race state, and correctness of seeded replay and step behavior. Require checked source and execution evidence per item. Use a versioned game media view cleared for each recipient and calibrated under RFC-0020. Score wins as 1, ties and order disagreements as ½, and losses as 0 before averaging over judges, items and opponents. A missing required verdict leaves J pending.

For the arena cut, every registered system needs at least 200 counted comparisons and 20 distinct voters in the connected pool, an identifiable fit and usable covariance. Each free system’s positive 95% sandwich half-width must be at most 100 arena points. An insufficient cut holds the entire game composite pending. Retain standalone votes and any measured run zeros.

### Reproduce the two output measures

Use the verified static output on the RFC-0024 reference GPU in an owner-authorized window. Freeze browser, adapter, refresh, route, seed, viewport (1440 × 900, DPR 1), workload, observer and capture policy for both candidate and anchor. Apply the reference batch calibration and interruption rules. The build-host and software-rendered passes are rehearsals.

For efficiency, use RFC-0041’s ordinary baseline workload and its preregistered block of five consecutive 96-second passes (or the larger registered block). In each level use the central ten seconds. Assign each frame’s GPU work to the level and window of its RFC-0039 issuing frame timestamp. Sum verified, non-overlapping GPU stage durations for all issued scene work in that window, including work on frames later dropped. Divide by distinct presented scene frames in that window from the independent browser ledger. Take the median cost across passes for each level. Equal level weights preserve the peak storm’s influence.

The verifier must reconcile frame IDs, drain queries and verify that timed stages cover the scene’s GPU work exactly once across implementations. Require a complete stage ledger, a positive frame count and a positive resolved cost in each window. An unsupported timestamp feature, incomplete or overlapping coverage, zero below clock resolution or unmatched evidence that prevents attribution makes the efficiency layer pending. Show the reason. A cheap-looking partial trace cannot earn the cap. Joules, frames per joule and builder resource use remain separate measurements.

For performance, follow RFC-0041’s warm-up, reset and cadence. For each of the 20 baseline passes take the harmonic mean of its eight trimmed scene rates (zero if any observed scene presents zero frames). Use the worst of those 20 rates so a late slowdown counts. A complete witnessed zero earns the floor against a positive anchor. An interrupted or incomplete block supplies no worst-loop score. Keep the full series, sample CV, 97% stability verdict and first crossing of 16.7 ms on each of the three stress axes as diagnostics. A stability pass alone says nothing about absolute speed. Preserve capped and unavailable ramps. The first comparative task version must include the accepted stress-control revision.

### Compute and retain the result

For a complete eligible build, compute `100 / Σ(weight / layer_points)` with the table’s unrounded scores. Six anchor layers of 1000 give 1000. If every scene costs twice the anchor GPU time, efficiency is 500. With the other five layers at 1000 the composite is 1000 / 1.15, displayed as **870**. Changing a weight requires a versioned RFC. Never redistribute a missing weight.

Keep the RFC-0014 content-addressed snapshot, task and anchor IDs, raw values and directions, component receipts, gate and integrity evidence, reference pins and pass IDs, play receipt, panel and opponent schedule, dated arena cut and every missing reason. RFC-0042 averages exactly five registered build scores per task, then gives each complete task mean one half of the combined score. One unresolved required slot holds the affected task mean, interval and combined result pending.

## What ships it

- On eligible RFC-0005 disposable-container evidence, independently recover the anchor’s six 1000s and a candidate’s six points from the sealed receipts. Reconcile GPU work, dropped frames and presented counts for calm and storm. Recompute the slowest loop from all 20 passes. Demonstrate the worked example, a twice-as-fast capped ratio and a measured self-play loss at 50.
- Check a lost GPU query, zero reference, missing judge opponent, insufficient cut, failed gate and hard flag. Verify which raw observations survive and which scores are pending. Link five build snapshots to the game mean and the RFC-0042 result.
- Require the approved container provider, an authorized reference batch, positive anchor references, complete judge schedule and sufficient dated game cut. Jailed artifacts and derivatives stay private and unofficial. Release requires RFC-0018 clearance.

## Comparability note

Compare game scores only under matching task, anchor, scorer, probe, play, hardware, judge and arena pins. A changed formula or anchor opens a new series under RFC-0001. Regrade eligible archived builds where the required evidence exists and retain previous snapshot IDs. The viewer keeps its own scale. The two-task result starts the 2.0 series.

## Dissent

Dissent: added after the council synthesis.

## Open questions

Can the reference observer verify full GPU-stage coverage across independently written engines? Will the frozen Inkling game yield a verified self-play win and positive reference measures? Record coverage, floor and cap counts, and unresolved inputs with the pilot.

## References

- [Score contract](0014-score-contract-v1.md) · [Six layers and weights](0031-composite-v1.md) · [Task aggregation and open dependency](0042-multi-task-aggregation.md)
- [Game evidence](0039-task-02-game.md) · [Load and stability](0041-load-ramps-and-stability-loops.md) · [Reference protocol](0024-m5-pro-protocol.md) · [Self-use](0026-self-use-protocol.md) · [Repeats](0027-repeats-and-uncertainty.md)


## Clarifications at acceptance (2026-11-29)

Accepted by the lmark Lead under the owner's delegation (owner veto stands).

- **Pending checks.** GPU ms per presented frame enters the efficiency layer only after calibration shows that
  independent engines' timed stages cover comparable work; until then that layer is pending. The game anchor
  (`anchor/0` while jailed) needs a positive self-play reference.
- **Weights** are RFC-0031's within the task and RFC-0042's across tasks; a change is a versioned RFC change.
