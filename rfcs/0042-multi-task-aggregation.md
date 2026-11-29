# RFC-0042: Multi-task aggregation

- **Status:** Accepted (2026-11-29)
- **Version:** lmark/2.0 "Game task" (MAJOR)
- **Prerequisites:** RFC-0031. Ranked cohorts use RFC-0027 and the RFC-0039 game contract.
- **Decisions:** The lead selected equal task weights under the owner's delegation. Decisions 2, 5, 7 and 8 still govern provenance, arena sufficiency, judge eligibility and hardware-role aliases. [Decision register](README.md#decisions-2026-11-28)

## Summary

Give the viewer and the game one half of the system score each. First score each build, then average its task's five registered builds. Publish both task means, their equal-weight arithmetic mean and a 95% interval over repeated builds of these two tasks.

## Motivation

The synthesis called for “Multi-task aggregation.” Product proposed a multi-task index. The roadmap says “The multi-task composite is not comparable with 1.x; per-task scores stay comparable.” Artificial Analysis gives equal weight to each Intelligence Index category. That precedent supports giving each task the same influence regardless of its number of probes or votes. 3DMark's harmonic mean targets a different question, performance limited by a weak component. RFC-0031 already uses that principle **within** a build. The private draft verifier has an unreviewed routine for combining task-mean distributions. Independent reproduction is a ship test. [Council, 2.0 and product](../docs/council/2026-11-28-v0-council.md) · [Prior art §§1a and 2](../docs/research/2026-11-28-prior-art.md)

## Specification

### Freeze the inputs

Register one system configuration and two ordered sets of **exactly five slots**, one for `01-viewer` and one for `02-game`, before seeing outcomes. Freeze the roster, task versions, budgets, isolation, anchors, scorer and layer revisions, judge schedules and dated arena cuts. A slot holds a fresh build under RFC-0027. Preserve every attempt and its attribution. Only a linked infra rerun can fill its predecessor's slot. A scoring replay checks the same build. Browser repeats, game loops, showcase runs and extra builds cannot fill a slot.

Use RFC-0031's six-layer contract on each task's versioned inputs. The weights in percent are judge **25**, human perception **20**, probes **20**, output efficiency **15**, output performance **10** and self-use **10**. For an eligible complete build, its score is the weighted harmonic mean, `100 / Σ(weight / layer_score)`, using unrounded anchor-relative layer scores and RFC-0031's bounds. Preserve the task-specific anchors at 1000, directions, floors, judge-family exclusions and qualifying arena cuts. Use the frozen viewer mappings on viewer runs. On the game, use its rendered-scene gate, six-probe measure and same-system play receipt under RFC-0039. A ranked game needs a versioned mapping for **each** layer, including its reference output measures. This aggregation consumes a pinned per-build score snapshot. It cannot substitute a viewer flow for a missing game measurement or assign score credit to raw kWh, expense, frame counts or a stability badge.

| Slot state | Treatment |
|---|---|
| Verified eligible build with six complete layers and a qualifying cut | Count its stored full-precision composite. A measured zero within an eligible layer follows its RFC-0031 bounded mapping. |
| Measured system-charged gate failure or confirmed hard integrity finding | Count the decisive run zero under RFC-0031. Keep its verdict, missing layer reasons and slot identity. |
| Required observation, task mapping, eligibility verdict or slot unresolved | Mark the affected task and combined score, interval and rank pending. Show the other task wherever it is complete. |
| Required batch arena cut insufficient | Keep the affected task composite pending under RFC-0031, even if a decisive gate zero is visible on a run. Preserve the dated cut and its counts. |

### Compute the estimate and interval

For each task, average its five build scores including decisive zeros. Write these means as V (viewer) and G (game). The **2.0 system score = (V + G) / 2**. Two task anchors scoring 1000 give 1000. Retain the task means, each task's pass count and pass^5 status, all ten slot histories, score snapshot IDs and missing reasons. Round points for display only, to the nearest whole point, halves up.

Use the exact RFC-0027 whole-slot bootstrap **independently within each task**:

1. For each task enumerate five slot draws with replacement. Every ordered draw has equal mass. Keep the unrounded five-score mean and its multiplicity. There are 5⁵ = 3,125 ordered draws per task.
2. Pair every viewer mean with every game mean. For each pair take its half-and-half mean and give it the product of the two multiplicities. Add multiplicities for equal results. Total mass is **3,125² = 9,765,625**. Slot numbers on different tasks do not establish pairs. The two tasks themselves stay fixed.
3. Read the 2.5th and 97.5th percentiles of that sorted distribution by RFC-0027's linear interpolation at zero-based position `(total mass − 1) × p` in the expanded draws. Record method exact, seed metadata 0, per-task and joint counts. Enumeration uses no random draws. Label this the **95% run-bootstrap interval over five builds per task**. It estimates build variation conditional on these tasks, anchors and cuts. Keep ballot uncertainty separately labelled.
4. For a full-cohort rank range, use each system's combined distribution in RFC-0027's independent system product. Higher scores rank first. Apply its best/worst tie rule and outward rounding for the rank endpoints. An unresolved system leaves the full-cohort range pending.

**Worked check.** Consider synthetic viewer scores of 600 in all five slots. Four game builds score 1200 and the fifth is a measured gate failure. The task means are 600 and 960 and the combined score is **780**. The viewer contributes 300 in every joint draw. Each successful game slot drawn adds 120 points to the combined draw. The 2.5th percentile has two successes and the 97.5th has five, giving **[540, 900]**. Change the failed slot to an unverified observation and the viewer still reports 600 while the game and combined result are pending.

## What ships it

- From a registered cohort with official RFC-0005 disposable-container provenance, reconstruct both five-slot ledgers and the ten RFC-0031 build snapshots per system. Verify both tasks' layer mappings and anchors, qualifying cuts, gate zeros and linked infra attempts. Preserve private evidence and clear outward derivatives under RFC-0018. All jailed results stay private and unofficial.
- Independently reproduce the worked check and a control where both tasks vary. Compare the full weighted distribution and both endpoints with the verifier's private `combine_mean_distributions` procedure. A second implementation can enumerate ordered slot draws directly. Test swapping task order, a tied cohort, one whole task at zero, a missing slot and an insufficient cut. Retain method, inputs, digests and comparator verdict privately.
- Resolve each released combined snapshot back to both task snapshots, weights and all counted slots. Verify a previous viewer-only permalink still resolves with its original score. Publish the 2.0 comparability note with the release.

## Comparability note

**2.0 is MAJOR.** The two-task score starts a new series. A 1.x viewer score and a 2.0 combined score cannot establish a gain or loss. The viewer score remains comparable across the boundary under its frozen contract. Game scores compare within their own matching task, anchor, cohort and layer revisions. Never backfill a missing historical game from a viewer score. Retain prior snapshots and document which stored inputs support rescoring. Any change to the task weights requires a versioned RFC, new score snapshots and an RFC-0001 comparability note.

## Dissent

No lens disagreed with this scope.

## Open questions

Will the first official cohort supply all six game layer mappings, reference receipts and a sufficient game arena cut? Report coverage for each missing input. The two-task weighting is decided. Changing it requires a later RFC.

## References

- [Council, synthesis and product RFC-0103](../docs/council/2026-11-28-v0-council.md) · [AA equal category weights and 3DMark harmonic mean](../docs/research/2026-11-28-prior-art.md) · [Design and scoring](../DESIGN.md)
- [Version policy](0001-versioning-and-comparability.md) · [Run and anchor score](0014-score-contract-v1.md) · [Five slots, exact quantiles and ranks](0027-repeats-and-uncertainty.md) · [Composite and accepted weights](0031-composite-v1.md) · [Game inputs](0039-task-02-game.md)


## Clarifications at acceptance (2026-11-29)

Accepted by the lmark Lead under the owner's delegation (owner veto stands).

- **Task weights.** Equal task weights are a lead decision under the owner's delegation; a change is a versioned
  RFC change.
- **Open dependency.** The task-2 layer mappings (game efficiency and performance onto RFC-0031's layers) need
  their own versioned scoring contract, a new RFC written with the 2.x batch. Until it is Accepted and shipped the
  game score, and so the combined score, stay pending.
