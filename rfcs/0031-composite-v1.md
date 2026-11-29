# RFC-0031: Composite v1

- **Status:** Accepted (2026-11-29)
- **Version:** lmark/0.9 "Repeats, roster, composite"
- **Prerequisites:** RFC-0014, RFC-0020, RFC-0023, RFC-0025, RFC-0026
- **Owner decisions:** [2, 5, 7 and 8](README.md#decisions-2026-11-28). The owner retains the choice of weights.

## Summary

Give each eligible task-1 build six layer scores relative to the frozen Inkling anchor. Combine them with a weighted harmonic mean. The six weights are **pending the owner's confirmation**. No composite is published until he confirms them and the dated arena cut qualifies. Continue to show the available layers. The existing score is `score/0.3` until this RFC ships.

## Motivation

“Weights confirmed by the owner; a bounded mapping for the judge and arena layers; earlier runs rescored where possible.” The council split the work at conflict resolution 8. The 0.3 contract fixed the anchor, direction and floor. The composite needs six measured layers and a dated vote cut. A harmonic mean gives a weak layer more influence than an arithmetic mean, while the floor lets a measured zero in self-use remain distinct from a failed app gate. [Council, 0.9 and conflict resolution 8](../docs/council/2026-11-28-v0-council.md) · [Design, scoring](../DESIGN.md) · [Prior art §2, 3DMark](../docs/research/2026-11-28-prior-art.md)

## Specification

### Map the six layers per build

Use RFC-0014's `anchor/1` workspace and versioned anchor passes. Define `bound(r) = min(2000, max(50, 1000 × r))`. Equal performance earns 1000. The 50 floor and 2000 cap apply at full precision. Every higher-is-better credit uses candidate / positive anchor. Every positive lower-is-better measurement uses anchor / candidate. A missing required observation or unusable anchor leaves the layer pending.

| Layer | Proposed weight | Accepted input and mapping |
|---|---:|---|
| Judge | 25 | RFC-0020 complete per-run scheduled-opponent mean J in [0,1], after both orders and family exclusions. Freeze a common opponent slate for the candidates and anchor, disjoint from both. Use `bound(J / J_anchor)` for a positive reference from the same rubric, panel, view and schedule. |
| Human perception | 20 | RFC-0023 validated, raw **run** fit on the qualifying dated cut. Use the bounded preference credit below. Keep RFC-0032's raw and style-controlled system ratings on their own board. |
| Probes | 20 | Use RFC-0014's bounded score from the mean of all ten required RFC-0013 probe fractions and the matching anchor pass. A verified zero fraction remains in the mean. |
| Output efficiency | 15 | Use RFC-0025 reference-machine medians for renderer main-thread CPU ms, encoded transfer bytes and end-of-flow used JS heap bytes. Compare each to the anchor in the identical flow and cell as specified below. |
| Output performance | 10 | Use RFC-0025 reference-machine medians for cold load ms, open-run latency ms and compare latency ms. Use the same cell and anchor for each inverse ratio. |
| Self-use | 10 | Use RFC-0026 points for the build system answering five questions on its own viewer. A positive frozen anchor pass is required. A measured failed, capped or all-wrong pass gets 50. A missing pass is pending. Keep the modality. |

**Arena.** Before collection register the frozen Inkling workspace as a reference participant in the run fit. It can serve as a reference without filling a ranked slot. Keep RFC-0023's separate run and system fit anchors. Take the **difference** between candidate and Inkling in the same estimable raw run fit, regardless of which run fixes its origin. For their unrounded arena ratings R and A, compute the Bradley–Terry preference probability `p = 1 / (1 + 10^((A − R)/400))`. Against itself the reference has p = 0.5. The layer score is `bound(p / 0.5)`. A difference of zero gives 1000. At +400 points, p = 10/11 and the score is about 1818.18. For the judge, J = 0.25 and J_anchor = 0.50 give 500. A finite losing result can reach the floor. A missing fit or schedule cannot.

Decision 5 applies at the preregistered closing cut. Use the published validated pool and planned connected set. Every registered system needs at least 200 counted comparisons and 20 distinct voters, an identifiable anchored fit and usable covariance. Each free system's positive 95% sandwich half-width must be at most 100 arena points before rounding. Require the candidate and Inkling run ratings to be estimable together. Failure of the system-level rule keeps the batch composite pending. Failure of a required run fit leaves that build pending. The first validated vote still opens the standalone perception board.

**App measures.** Use all eight RFC-0025 cells (two viewports × two fixture sets × two CPU factors). For efficiency take CPU, bytes and heap on each of cold leaderboard, open a run and compare. For performance take one time for each of those three flows. Use one qualifying median per metric, flow and cell, including for the anchor. Score each inverse ratio with `bound`, then take the unweighted geometric mean of the component scores within its layer (72 efficiency or 24 performance components). This gives each measured flow and cell equal influence without adding different units. The three complete navigation flows have a requested end state in both viewports. Scroll intervals and request counts remain visible as diagnostics.

A verified RFC-0025 constant-zero candidate cost against a positive anchor earns 2000, the limiting inverse score. A zero anchor makes that component undefined. A zero timing that needs review, unstable block, failed action, missing trace or absent reference-machine receipt leaves the affected layer pending. Keep each original row and reason. The app consumes CPU, memory and bytes while someone uses the built site. The builder's time, tokens, spend and inference-card energy belong exclusively to RFC-0030.

### Compute the run score and the five-build mean

Record gate and integrity before computing layers. A measured system-charged gate failure or confirmed RFC-0015 hard finding establishes a run-level zero under RFC-0014. Keep untested layers null and retain each reason. A judge-only exclusion can leave the judge layer unavailable. It establishes a run zero only if a separate RFC-0015 rule also holds. In the absence of a decisive zero, an unverified gate, incomplete integrity or any missing required layer gives a pending score. Display available measurements with their original units and versions.

For a verified eligible build with all six layer scores S_k and confirmed weights w_k:

    composite = gate × (Σ w_k) / (Σ (w_k / S_k))

Here gate = 1 for an eligible pass. The decisive zeros above require no division. The proposed weights sum to 100. Six anchor scores of 1000 give 1000. With judge at 500 and the other five at 1000, the proposed composite is 800. Round the display only, to whole points, halves up. Never renormalize the remaining weights around a missing layer. While owner confirmation or batch sufficiency is outstanding, show the composite as pending, even where a gate zero can already be shown on the separate run record.

Use each build's own six inputs before taking the arithmetic mean over its system's five RFC-0027 slots. Include verified run zeros. One unresolved slot makes the mean, interval and full-cohort rank pending. Use RFC-0027's exact whole-slot 95% run-bootstrap intervals and rank ranges. Preserve the separate ballot interval. Store the score spec, original run and anchor digests, six raw inputs and component receipts, panel and schedule, arena cut and sufficiency receipt, weights confirmation, unrounded results, missing reasons and gate evidence. Create an RFC-0014 content-addressed snapshot. A later cut produces a new snapshot and leaves the historical permalink intact, subject to the RFC-0023 withdrawal rule.

### Regrade the archive

| Layer | What the stored run can support |
|---|---|
| Probes | Re-execute the versioned verifier on the verified archived workspace and matching fixtures. Preserve the old receipt and anchor pass. |
| Output efficiency and performance | Remeasure the verified stored public and hidden output on the owner-authorized, calibrated reference machine under RFC-0024/0025. A changed OS or browser requires a new batch and anchor pass. |
| Judge | Recompute the original fractions from retained checked verdicts. A change to the model, rubric, panel or evidence view requires re-judging every eligible stored run on the revised schedule and calibration. A retired dependency or unavailable evidence can prevent a comparable regrade. |
| Arena | Refit the original dated cut from its retained eligible pair counts, anchors and validation receipts. Votes cannot be recreated. A new roster, view or collection needs a new cut. A system rating cannot supply a missing run rating. |
| Self-use | Recheck a sealed pass under its original pool, draw and checker. A changed protocol needs a fresh same-system session on the retained viewer. Pre-0.8 passes are void. |

Keep the sealed measurements and previous scores. On each revision identify all eligible stored runs, re-evaluate the frozen anchor first and name every unresolved layer and `not_rescorable` reason. Regrading cannot turn an unordered historical build into a registered RFC-0027 slot.

## What ships it

Reproduce the anchor, judge and arena examples and the 800-point composite from their receipts. Check the floor, cap, true zero app cost, zero reference, missing layer, decisive gate zero, judge-only exclusion, insufficient cut and a system fit with a missing run fit. Rebuild a five-slot result and resolve both old and new snapshot IDs after a regrade. Release evidence requires confirmed weights, a real sufficient validated cut, eligible RFC-0005 disposable-container builds and the registered layers, including calibrated judge, reference-machine and self-use passes. Jailed runs, scores and derivatives stay private and unofficial. Public derivatives need RFC-0018 clearance, hardware-role aliases and the applicable owner release approval.

## Comparability note

Introducing the composite changes the formula (MAJOR change class within the numbered 0.x series under RFC-0001). Compare composites only on the same spec, task, cohort policy, weights, mappings, anchor, layer revisions, judge schedule and dated arena cut. Keep probe-only history separately identifiable. A scorer fix requires a full regrade. The 1.0 release declares every 0.x composite non-comparable and rescores eligible retained evidence.

## Dissent

- **dissent**: “The judge and arena layers (45% of the weight) cannot be rescored once judge models retire and votes are collected, so dozens of score-changing versions would split the history into incomparable pieces.”
- **product**, as the synthesis records it: “Reads the owner's recorded words as making the arena a separate human-perception ranking, possibly never a composite layer, and places it late (0.8).”
- Architecture and delivery started scoring at 0.3. Product and dissent placed the composite at 0.8–0.9. Conflict resolution 8 placed the contract at 0.3 and the composite at 0.9.

## Open questions

Will the owner confirm the six proposed weights? Will the frozen anchor have positive reference measurements for every required ratio, and can the registered cut identify the run-level contrasts? Publish coverage and pending reasons with eligible evidence.

## References

- [Design and proposed weights](../DESIGN.md) · [Council, synthesis and dissent](../docs/council/2026-11-28-v0-council.md) · [Prior art §§2 and 5](../docs/research/2026-11-28-prior-art.md)
- [Versioning](0001-versioning-and-comparability.md) · [Score contract](0014-score-contract-v1.md) · [Judge panel](0020-judge-panel-v1.md) · [Arena rating](0023-arena-rating.md)
- [App measures](0025-app-efficiency-and-performance-layer.md) · [Self-use](0026-self-use-protocol.md) · [Repeats](0027-repeats-and-uncertainty.md) · [Style control](0032-style-control.md)


## Clarifications at acceptance (2026-11-29)

Accepted by the lmark Lead under the owner's delegation (owner veto stands). The mechanism is accepted; the
values marked pending below are the owner's words and stay proposals until he confirms them.

- **Pending the owner.** The six weights (judge 25, human perception 20, probes 20, output efficiency 15, output
  performance 10, self-use 10) are DESIGN.md's proposal. No composite is computed for publication until he
  confirms them; private rehearsals may use them, labelled proposed.
- **Pilot values.** The sufficiency limits come from RFC-0023 and the app components from RFC-0025; both are pilot
  values revisited through an RFC change.
