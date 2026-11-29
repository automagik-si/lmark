# RFC-0044: Task retirement for saturation

- **Status:** Accepted (2026-11-29)
- **Version:** lmark/3.0
- **Prerequisites:** RFC-0023, RFC-0027, RFC-0033, RFC-0035, RFC-0042
- **Decisions:** Arca decisions 2, 5 and 8. The lead selected a test using score intervals, arena preferences and ceiling share. [Decision register](README.md#decisions-2026-11-28)

## Summary

Retire a task when complete cohorts repeatedly show that leading systems score alike, people cannot distinguish their outputs and most builds reach the task's measured ceiling. Keep the task in its current composite through the end of the MAJOR. Keep its published record permanently.

## Motivation

“Task retirement for saturation.” Delivery proposed “RFC-035 task retirement for saturation”. AA retired MATH-500, AIME 2025, MMLU-Pro and LiveCodeBench and removed saturated items. Its arenas retire a prompt when the favourite's win rate is indistinguishable from chance. METR TH1.1 is described as “nearly saturated”. The prior-art review observes that ratio-scaled performance measures and pairwise ratings can still separate systems after rubric pass rates reach the ceiling. A high average alone would retire some tasks too soon. [Council synthesis and delivery](../docs/council/2026-11-28-v0-council.md) · [Prior art §§1a, 1d and 6, pitfall 14](../docs/research/2026-11-28-prior-art.md)

## Specification

### Register two reviews before seeing results

Use two consecutive, non-overlapping official cohorts of the same pinned roster, task version, anchor, scoring contract, budget and arena rules. Register both cutoff dates, five-slot ledgers and ceiling checks before the first build. Each cohort has fresh builds, its own finalized validated ballots and a sufficient dated RFC-0023 cut. Keep every system, gate failure, hard finding, infra attempt and linked retry. A missing score, required observation or sufficient cut for any roster row leaves that review pending. Register fresh review dates if the task or eligibility rules change.

In each cohort, take the three systems with the highest unrounded five-build task means under RFC-0031/0042. Include all ties at third place. Fewer than three complete systems gives insufficient coverage. Use the task mean, never a showcase or the combined system rank. Publish the full roster's evidence so readers can see how the leaders were selected. All limits below are **uncalibrated pilot values**. Apply them to unrounded values.

| Signal | Pass condition in each cohort | Reason |
|---|---|---|
| Task score separation | Show each leader's RFC-0027 95% interval. For **every pair** take the independent product of their exact five-slot bootstrap means and its 95% interval for A minus B. The entire interval must lie inside [−50, +50] task points, including its endpoints. | Fifty points is 5% of the 1000-point reference. Wide, overlapping intervals can conceal a real difference. |
| Arena preference | For every leader pair use the raw RFC-0023 system fit on the sufficient validated cut. Transform the fitted log-strength difference and its 95% sandwich interval through the logistic function, using the covariance of the difference. Count tie and both-bad as half, with their raw counts shown separately. Each interval must contain 0.50 and fit wholly inside [0.45, 0.55]. | A preference within five percentage points of chance bounds how large a difference the panel could have missed. The existing count, voter and precision rules still apply. |
| Ceiling share | Register the task's bounded, independently checked functional items and their exact maxima. A build is at ceiling when all those items attain their maxima on a gated, integrity-eligible build. For **each** leader require at least 4 of its 5 counted builds at ceiling. Gate and hard-flag zeros count in the five and cannot reach ceiling. | Four of five (80%) requires repeated full credit while allowing one miss. An absent ceiling definition, empty item list or unavailable necessary observation leaves the test pending. |

Use two cohorts so a single favourable cut cannot trigger retirement. Three leaders expose differences within a group that a tie between two systems could hide. Record each leader's raw performance and efficiency in the task's own units beside the capped scores. Check the matching RFC-0035 hidden-sibling gap wherever the task has that protocol. A triggered contamination review or a documented repeatable difference on a registered output measure calls for review before retirement. Preserve the evidence and explain the disposition. RFC-0049 private rotations can supply separately cleared aggregates only.

### Record the decision and freeze the archive

The lead checks both reviews. A measured miss keeps the task active. Missing evidence yields **pending**. When all three signals pass twice and any counterevidence is resolved, record the decision date, task version, cohort and arena snapshot IDs, evidence table, rationale, lead and effective MAJOR in an append-only retirement notice. Publish it through RFC-0033. Label the task and its pages “retired from lmark/X.0”. Until that boundary the existing formula, denominators and eligibility still apply, including any required builds.

At the next MAJOR the release note lists the task's removal, any successor and the weights of the new active set. Require a versioned scoring contract before using that set. If it has no active tasks, there is no composite. A successor gets its own task version, grading contract and cohorts. At retirement, freeze every old run, record, score snapshot, task page, ledger, arena cut and composite permalink. They stay published and marked retired, including failures. Never delete or rescore a retired run. Keep the original public projections and the RFC-0033 privacy withdrawal notice where required. Append a dated erratum and flag an affected historical comparison if an error is later discovered.

## What ships it

Independently reproduce the three signals from two registered official disposable-container cohorts, including tied leaders, a gate zero, the per-leader ceiling denominator and the pairwise arena covariance. Exercise a passing review and controls with a wide interval containing chance, a clear preference, an incomplete cut and a ceiling miss. For example, [0.38, 0.62] includes chance and fails precision. A 5/5 ceiling share on one leader cannot repair another's 3/5. Check the retirement notice and next-MAJOR release on a publication rehearsal. Follow an old failure page and composite link before and after removal and compare their snapshot digests. A live retirement requires evidence that actually passes. Jailed data and derivatives stay private and unofficial.

## Comparability note

The current MAJOR keeps its original task mix. Removing a task changes the composite at the next MAJOR under RFC-0001 and RFC-0042. Do not calculate a reduced composite retrospectively. Remaining task series compare under their own matching contracts. RFC-0043 may link progress estimates only where its calibration evidence exists. The RFC-0001 release note must identify the closed historical series and any corrections that cannot be applied to it.

## Dissent

No lens disagreed with this scope.

## Open questions

How often do the pilot bands flag functional ceilings while measured performance still distinguishes the leaders? Use the first two review tables to propose any threshold change in a later RFC. The lead must resolve how RFC-0001's mandatory full regrade applies to a scorer defect discovered after a series is frozen.

## References

- [Council synthesis and delivery RFC-035](../docs/council/2026-11-28-v0-council.md) · [Prior-art retirement evidence](../docs/research/2026-11-28-prior-art.md)
- [Versioning](0001-versioning-and-comparability.md) · [Arena fit and covariance](0023-arena-rating.md) · [Exact build intervals](0027-repeats-and-uncertainty.md) · [Publication and correction](0033-publication-rules.md) · [Hidden siblings](0035-hidden-siblings-and-contamination.md) · [Task weights](0042-multi-task-aggregation.md)

## Clarifications at acceptance (2026-11-29)

Accepted by the lmark Lead under the owner's delegation (owner veto stands). Official evidence waits for RFC-0005
containers; jailed results stay private. Every threshold and scale value here is an uncalibrated pilot value.

- **Precedence with RFC-0001 (lead ruling).** Retirement never by itself rescores, removes or reorders a run. While the version that last includes the task is current, RFC-0001's regrade rules (scorer PATCH, MINOR rescoring) and RFC-0033's corrected snapshots apply to it like any other task. Once that version is superseded, the task's scores freeze with that version's final scorer; a later defect gets a dated erratum appended to the closed series, and a corrected value, if any, is published beside the frozen one, never over it. Privacy withdrawals keep their existing dated notice.
