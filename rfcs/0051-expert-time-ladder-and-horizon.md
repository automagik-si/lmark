# RFC-0051: Expert-time ladder and 80% horizon

- **Status:** Accepted (2026-11-29)
- **Version:** lmark/3.0 capability series
- **Prerequisites:** RFC-0027, RFC-0049 plus graded families spanning the ladder and recorded expert baselines.
- **Owner decisions:** Expert recruitment is an outward step and waits for the owner's typed word. Machine use and export require the separate RFC-0049 authorizations. [Arca scope](../docs/decisions/2026-11-28-astra-brainstorm.md#proposed-rfc-scope)

## Summary

Estimate the amount of expert work at which a pinned system completes 80% of tasks on a registered ladder. Measure that work with independent human completions. Show the observed ladder and build uncertainty alongside the estimate. Sparse coverage yields a coverage report and no crossing.

## Scope (Arca decision)

Sample graded families across 15 minutes to one week of expert work, including multi-day projects. Record independent expert completion times and repeated agent outcomes. Fit success probability against log expert time. Report the 80% crossing and its interval. Mark a crossing outside the observed ladder as unmeasured. Graded families spanning the ladder and measured expert baselines are prerequisites for fitting.

## Motivation

The post-council coverage review found that a week-long project alone gives no estimate of the duration at which success falls to 80%. METR uses geometric-mean expert times and fits success against log time. Even with repeated trials, its intervals could span a factor of two in either direction. Its warnings about long estimates and 10–20% gaps argue for showing the actual duration range and interval. The 2.x pilots contribute calibrated tasks and graders. Success on those pilots alone supplies no human baseline. [Arca coverage review, items 17–18](../docs/decisions/2026-11-28-astra-brainstorm.md) · [Prior art §§4 and 6](../docs/research/2026-11-28-prior-art.md)

## Specification

### Draw a ladder and measure the experts

Before contacting anyone, obtain the owner's typed word covering recruitment, the participating roles, private task access and any compensation. Obtain consent for the timing and evidence retained. Apply RFC-0049 to each use of the owner's machines, local inference, checking, human access and export. Experts work individually inside the authorized boundary. Keep identities, task material, time logs and artifacts there.

Register graded task families with versioned prompts, starters, environment, permitted tools, binary success checks and calibrated graders. Use the same delivered case, information and acceptance checks for experts and agents. Pin the human tool policy, including assistance allowed. For the pilot, use qualified practitioners familiar with the relevant work who have never seen the case, its solution or another attempt. Exclude task authors and disallow model assistance in the human baseline. Seal the eligibility list, random sampling seed, planned family and duration cells, cases per cell and order before collecting times or seeing agent outcomes. Draw without replacement within each planned cell and share the frozen panel across systems. Keep planned and measured cell membership so a misestimated task cannot be silently replaced.

Use **active hours**. Start at first access to the prompt and stop at submission of the artifact later verified to pass. Include reading, debugging, testing and tool waits that occupy the expert. Log pauses and exclude off-duty time. Record elapsed span separately for multi-day work. For the pilot an expert day is eight active hours and one expert workweek is 40, even if the sessions span more calendar days. These are display and sampling conventions. They impose no agent wall-time limit.

Assign **three independent experts per case** before trials. A passing completion contributes its positive active time. Record failures, withdrawals, incomplete logs, breaks and count assigned, started and passed. Require all three measured passing times for that case's baseline in this pilot. This avoids silently selecting the fastest finishers. An incomplete baseline leaves a coverage gap. The lead can register a new panel for a later cohort. For times t₁, t₂, t₃ use exp(mean(ln t)) in hours and keep the individual values and range privately. For example, 1, 2 and 4 active hours give a two-hour case.

### Check coverage before fitting

The pilot uses four measured duration bands, **[¼, 1), [1, 8), [8, 24), [24, 40] active hours**. The boundaries distinguish short work, part-day tasks, working days and work approaching a week. Include a genuine project with recorded sessions on more than one day in the last band. Report the shortest and longest measured time, counts by band and family, planned and usable cases, expert completions and agent outcomes. Count out-of-range measurements in coverage with their reason. They cannot establish support inside a missing band.

Require at least one measured case in every band, at least two graded families each appearing in at least two bands, and complete expert and five-slot agent evidence for every planned case in the fit panel. Set these pilot minima to avoid fitting two parameters to a single duration or reading a single family's difficulty as duration. Freeze the fit panel in advance. An absent band, out-of-range planned case, missing baseline, missing required slot or insufficient family coverage yields **sparse or incomplete ladder**. Report coverage and no crossing. Retain a short pilot or a single week-long case as descriptive evidence.

### Score repeated attempts

For every case and system, register exactly five independent RFC-0027 slots with the system, policy, budget, effort and task pins fixed. Use fresh profiles, RFC-0005 official disposable containers and a separate local verifier with positive and broken controls. Success is 1 when all required end-state checks pass, the task gate passes and integrity is clear. A measured required failure, system-charged gate failure or confirmed hard finding gives 0. Record partial checks as diagnostics. An unresolved required observation with no decisive failure stays pending. Retain capped and failed builds in their slots with their measured outcomes. A linked infra retry repeats its case and slot. Agent runtime and time to first working output have their own units and records.

### Estimate the crossing and interval

For each system fit the binomial logistic model on measured hours h: log(p/(1−p)) = α + β ln(h). Give every case equal weight and use its successes out of five. Publish the planned mix with the estimate. Pin the fitter and solve the unpenalized likelihood. Require a finite identifiable fit with β < 0. To report an in-range crossing, also require a shorter observed case with success at least 0.8 and a longer one with success at most 0.8. Thus an all-success panel, a flat or rising fit, and complete separation cannot manufacture a duration.

Solve **h₈₀ = exp((ln 4 − α)/β)**. Report a duration only if the crossing lies in the closed interval from the shortest to the longest measured case. A finite descending fit that reaches 0.8 outside that interval is **unmeasured**, with direction below or above the observed ladder. A non-estimable fit gets its own reason. For example, α = ln 16 and β = −1 gives four hours. That crossing is measurable only on a complete ladder with empirical support around it.

For the interval use RFC-0027 whole-slot resampling. In each case enumerate all 5⁵ = 3,125 ordered draws with replacement and their success counts. Combine the case distributions independently, multiply their multiplicities and refit on each combination. For a case with s successes, count k has multiplicity choose(5,k) × sᵏ × (5−s)⁽⁵⁻ᵏ⁾, taking a zeroth power as 1. This compresses the exact calculation to at most six counts per case. The panel and measured expert times stay fixed. Record exact method, seed metadata 0 and total mass 3,125 raised to the number of cases.

Use the 2.5th and 97.5th percentiles with RFC-0027 interpolation at (total mass − 1) × p. Preserve the mass of unsupported fits. For a finite descending crossing outside the observed range, record only “below” or “above”. For an undefined fit or a crossing inside the range without empirical support, its location is unknown. To find the lower endpoint place unknown draws below all measured times, and for the upper endpoint place them above all measured times. Directional draws retain their side in either ordering. If interpolation touches an unmeasured value, label that endpoint unmeasured with its reason. Never condition away failed draws to narrow the interval. Show the point and both endpoint statuses, including when only one bound is measured. Label this a **95% run-bootstrap interval conditional on these experts, times and tasks**. It does not estimate uncertainty from recruiting other experts or drawing a different family mix.

## What ships it

After recruitment and machine use are authorized, complete one registered, independently graded ladder including a multi-day case, measured human times and five official builds per case for one system. A second verifier must reproduce the geometric means, measured band assignments, five-slot counts, fitted curve, crossing status, weighted interval and unsupported mass from the sealed ledger. Exercise the two-hour baseline, four-hour model crossing, an all-success series, a one-band panel, an outside crossing and an unmeasured interval endpoint. A sparse or unidentifiable real panel cannot ship a numerical horizon. Keep jailed evidence and derivatives private and unofficial. Only disclosure-reviewed aggregates and opaque IDs cleared under RFC-0018 and separately approved by the owner may leave custody.

## Comparability note

The horizon is a capability measure in expert hours beside the composite. It changes no RFC-0031 or RFC-0042 score. Compare systems only on the same draw, expert baselines, clock and tool policy, grader, outcome and fit revisions, and matched agent budget and slot rules. Version a changed ladder and retain its predecessor's coverage. Label the measured span on every comparison.

## Dissent

This scope was added after the council synthesis.

## Open questions

Which people, time commitment, task access and machines will the owner authorize? Can the measured panel cover the longest band and bracket 80%? Report missing coverage and the share of unsupported resamples before revising the pilot.

## References

- [Decision brief and coverage review](../docs/decisions/2026-11-28-astra-brainstorm.md#proposed-rfc-scope) · [METR horizons and saturation](../docs/research/2026-11-28-prior-art.md)
- [Exact five-slot uncertainty](0027-repeats-and-uncertainty.md) · [Owner-local custody](0049-owner-local-held-out-task-pool.md) · [Novel rules](0050-novel-rules-and-generated-variants.md) · [Completion claims](0052-self-verification-and-completion-claims.md) · [Adaptation](0053-adaptation-to-task-and-tool-changes.md) · [Learning across attempts](0054-learning-across-attempts.md) · [Graded task families](0055-fix-operate-and-research-task-families.md)

## Clarifications at acceptance (2026-11-29)

Accepted by the lmark Lead under the owner's delegation (owner veto stands). Official evidence waits for RFC-0005
containers; jailed results stay private. Every threshold and scale value here is an uncalibrated pilot value.

- **Owner's word.** Recruiting experts (roles, any compensation, access) waits for the owner's typed word; expert evidence stays in RFC-0049 custody and only reviewed aggregates leave it, with separate approval.
