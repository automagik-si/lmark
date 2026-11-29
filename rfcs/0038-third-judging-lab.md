# RFC-0038: Third judging lab

- **Status:** Accepted (2026-11-29)
- **Version:** lmark/1.x (additive)
- **Prerequisites:** RFC-0020
- **Decisions:** [2 (official containers), 3 (brand clearance), 6 (allowances), 7 (family exclusion and calibration)](README.md#decisions-2026-11-28)

## Summary

Give a third independent lab a routine seat on a separately versioned judge panel. RFC-0020 already requires that lab for Fable-family versus Astra-family pairs. The new seat also judges other scheduled pairs whenever neither contestant is related to it.

## Motivation

The synthesis proposed “A third judging lab, if 0020 started with two.” Decision 7 settled the Fable–Astra case before 1.0. On other matchups, a single exclusion can leave just one eligible primary judge. A routine third seat gives those matchups a second independent reading and lets two blind human readers check whether the larger panel improves agreement. AA's Briefcase rubric uses three labs. The prior-art review calls for at least three vendors and an own-family audit. [Council, conflict resolution 7 and 1.x](../docs/council/2026-11-28-v0-council.md) · [Prior art §1f and §5 row 8](../docs/research/2026-11-28-prior-art.md)

## Specification

### Register the panel before any call

The **owner records the third lab and provider, exact requested and verifiable served model releases, key availability and authorized judge allowance** (providers, money and token limits). Keep actual keys in the private transport credential store. Record tariffs, quota, request ceilings and permitted recipients. No provider request, including a pin check, leakage test, calibration or audit call, precedes those inputs. The owner names the two blind readers and authorizes any invitations. Keep judge spend separate from build budgets. Reserve worst-case in-flight costs before each call and reconcile billed usage under RFC-0020.

Register a new `judge_version` and freeze the lab/family map, serving pins, text view, rubric, prompts, checker, sampling settings, pairs and opponents, both orders, eligibility, retry and aggregation rules. Require evidence of the underlying producing lab and answering identity for all contestants and judges, including answering fallbacks. A different reseller or model name cannot establish independence. Hold a pair if affiliation is unknown. Freeze the schedule before reading answers. Changed availability or calibration may motivate a *new* schedule for a later version.

### Route both orders by family

Schedule all three judges, then exclude every judge related to **either** contestant. Apply the same rule to the third lab's own contestants. The examples assume known single-family contestants. For multiple verified answering families use their union. Only unrelated judges can count.

| Families represented by the contestants | Judges that count in the new panel |
|---|---|
| None of the three judging labs | Fable, Astra and the third lab |
| Fable only, including two Fable-family contestants | Astra and the third lab |
| Astra only | Fable and the third lab |
| Third lab only | Fable and Astra |
| Fable and Astra | Third lab alone. Pair pending if unavailable. |
| Fable and third lab, or Astra and third lab | Astra alone or Fable alone, respectively |
| All three across the answering roles | None. Pair pending. |

Only authorized, preselected self-preference audit calls may collect excluded votes. Keep them audit-only in both orders. Require RFC-0020 pair admission: the same task and cleared starter, verified signed builds, passing gates, clear or soft-only integrity verdicts and verified rubric evidence. For each eligible judge, stage RFC-0019's **text-only** view with fresh blind handles, cleared authored source, scrubbed reports and public-fixture execution observations. Omit media and links to it. Require valid receipts bound to each order's exact request bytes and actual recipient. Preserve originals and correspondence privately. Use separate tool-less conversations outside omp and herdr. Delimit contestant material as data. Verify all four rubric items, source excerpts and side-specific execution references under RFC-0020. Apply its integrity and quarantine rules.

For each judge and item translate BA back to AB. Matching wins give 1 and 0, ties give ½ to each side. Valid orders that disagree give ½ each with a separate disagreement flag. Average across the scheduled eligible judges, equally, then across the four items. Report per-run means only when the registered opponent schedule is complete. Record per-judge results, exclusions, missing orders, retries, ties and order disagreements. A missing required judge, item or valid order leaves the pair pending. Allow one linked same-pin retry of the identical staged body on a transient failure, after reconciling unknown billing. Never substitute another judge or average the remaining votes after seeing an outage.

### Qualify the new seat and calibrate the whole panel

Qualify each pin on its RFC-0019 text view and roster. That test requires 100 valid blind identification trials, no explicit leak, a one-sided binomial p-value of at least 0.05 and an upper 95% accuracy bound at most chance plus 10 percentage points. A failed view holds scoring. Use fresh held-out builds after a repair.

Use RFC-0020's calibration unchanged. Freeze at least 30 held-out pairs with disjoint runs, covering the scheduled families, side positions and spread of probe outcomes. Two people independently label each item blind. Report exact human–human agreement and panel agreement averaged against both readers, overall, by item and by family. Count missing panel items as disagreements. Incomplete human labels leave calibration pending. Require human agreement of at least 70% and panel agreement at least human agreement minus 10 percentage points. Report 95% intervals resampling whole pairs with all items and both readers together under the registered seed and replicate count. Hold scoring after a failed threshold, version the repair and retest on fresh pairs. Keep the RFC-0020 own-family audit, including matched independent credit, counts, reversals and missing cells for the third lab.

## What ships it

1. Check routing on private examples from every row above, including reversed sides, an unknown fallback family and an unavailable third judge on a Fable–Astra pair. An audit-only win must leave the scored fraction unchanged. Recover an order disagreement and a pending pair independently from stored verdicts.
2. After the owner records access and spend, verify the actual served pin, receipts for both text orders, passing leakage and calibration evidence, self-preference audit and reconciled bill. On official RFC-0005 disposable-container builds, demonstrate both a routine third-seat comparison and the required cross-family case. Record old and new judge IDs and the regrade inventory. Jailed rehearsals and all derived verdicts stay private and unofficial.
3. Release only the RFC-0018-cleared inventory with the owner's authorization. Show coverage, pending pairs, unavailable historical evidence and cost. Preserve the earlier judge layer at its original snapshot.

## Comparability note

No 1.0 number changes. Keep the 1.0 panel, judge layer and composite frozen. Publish the expanded panel as a separate 1.x judge layer. Under RFC-0001 and RFC-0020, re-judge every stored eligible run on its full matched opponent schedule with the new panel, or label the judge layer non-comparable across versions. Record `not_rescorable` with the run, affected layer and reason where evidence cannot support the regrade. Preserve both snapshots. Compare expanded-panel values only at matching task, view, judge version and schedule. They have no weight in the frozen composite.

## Dissent

No lens disagreed with this extension. RFC-0020 preserves the disagreement over the original panel, including delivery's request for three labs and dissent's objection to retrospective judging. [Original panel dissent](0020-judge-panel-v1.md#dissent)

## Open questions

Which independent provider and immutable model pins will the owner authorize, with what judge allowance and readers? Once authorized, can the calibrated text panel cover the historical opponent schedule, and how often does family exclusion leave a single eligible judge?

## References

- [Owner decisions](README.md#decisions-2026-11-28) · [Versioning](0001-versioning-and-comparability.md) · [Publication scrub](0018-publication-privacy-scrub.md) · [Blinding and leakage](0019-blinding.md) · [Panel, calibration and audit](0020-judge-panel-v1.md)
- [Roster and budget](0028-roster-and-budget.md) · [Composite](0031-composite-v1.md) · [Publication rules](0033-publication-rules.md)
- [Council synthesis and lenses](../docs/council/2026-11-28-v0-council.md), architecture's third judging lab and delivery RFC-015.


## Clarifications at acceptance (2026-11-29)

Accepted by the lmark Lead under the owner's delegation (owner veto stands).

- **Owner inputs.** The third provider, model pins, keys, quota, price basis and allowance, and the two blind
  readers, are the owner's; no call or invitation before he records them.
