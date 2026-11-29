# RFC-0043: Cross-version progress index

- **Status:** Accepted (2026-11-29)
- **Version:** lmark/3.0
- **Prerequisites:** RFC-0001, RFC-0014, RFC-0027, RFC-0028, RFC-0042
- **Decisions:** Arca decisions 1, 2, 6 and 8. The lead selected the AA form and a fresh anchor cohort at each MAJOR under the owner's delegation. [Decision register](README.md#decisions-2026-11-28)

## Summary

The progress index estimates a pinned system's ability from the checks its builds pass. Two reproducible systems give the scale its origin and unit across task changes. Publish the index beside each release's own scores. Until this RFC ships, the frozen artifact rescored under RFC-0014 is the only cross-version link.

## Motivation

“Cross-version progress index (IRT with anchor systems re-run at each major).” The council's consensus was “Dozens of versions need a cross-version anchor, like AA's Progress Index, to stay comparable.” Adding the game changed the composite at 2.0. Historical judge models and arena votes cannot always be recovered. AA instead fits difficulty and discrimination per item, removes guessing credit from the scale and gives each benchmark equal weight. Its scale places o3-mini(high) at 220 and GPT-5.5(xhigh) at 320. Those are AA's systems. Product also called for rerunning anchor systems at each major version. [Council synthesis and lenses](../docs/council/2026-11-28-v0-council.md) · [Prior art §1a](../docs/research/2026-11-28-prior-art.md)

## Specification

### Register the item bank and the systems

For each MAJOR, freeze the roster, build and serving pins, budgets, task versions, official cohort, item list, checker revisions and chance floors before inspecting outcomes. An item is a calibrated binary task check with the same meaning for every system on that release. A changed check gets a new ID. For a forced choice with one correct answer among k equally likely choices, the declared chance floor c is 1/k. For a constructed artifact check with no guessing credit, c is zero. Exclude a proposed item before registration if its floor or pass rule cannot be justified. Use public-cohort evidence eligible under RFC-0033. Private 2.x diagnostics stay under their own contracts.

Count exactly five RFC-0027 slots per system and task. A verified item pass gives 1 and a measured miss gives 0. A system-charged gate failure or confirmed hard integrity finding gives zeros for that build's index responses, with the underlying untested checks still marked unobserved. Retain infra attempts and linked retries. Recheck a missing verifier observation on the same artifact. A required cell still missing holds the affected system estimate. A missing anchor cell holds the link. Never drop a hard task or a low build from the denominator.

### Establish the scale

Register two distinct anchor system keys before the calibration cohort. The proposed lower point is the RFC-0028 high-effort local Inkling-2-Mini configuration. Archive checkpoint, quantisation, engine and patches, hardware roles, omp, effective profile and decoding settings. For the upper point, register a distinct reproducible configuration, preferably local. The pilot candidate is the roster's high-effort Astra row **only if** its exact immutable provider model ID is callable and authorized on these tasks. Record the returned ID on every attempt. A rolling alias, silent model change or unavailable pin cannot anchor a release.

Also re-evaluate RFC-0014's named frozen artifact at every scoring version, preserving its original run, digests, reference mean and 1000-point score contract. A fresh build from its system cannot replace that artifact. Rescoring the same artifact five times cannot supply five anchor builds. If the frozen artifact and the lower anchor use the same system, they still supply these two distinct kinds of evidence.

At the first link, run both registered systems on **both adjacent MAJOR task banks**, five fresh official builds per system and task on each side, or use the original registered five when all pins match. Repeat the anchor cohort on every new MAJOR and retain the previous cohort. On the initial scale freeze the lower and upper locations at θ = 0 and 1 respectively. Report **220 + 100θ** progress points. Both 220 and 320 are pilot display values chosen to give one anchor gap 100 points, following AA's convention. They imply no numerical correspondence between the two benchmarks.

### Fit and check the link

For item i, let aᵢ > 0 be its discrimination and bᵢ its difficulty. At system ability θ let qᵢ = 1/(1 + exp(−aᵢ(θ − bᵢ))) and pᵢ = cᵢ + (1 − cᵢ)qᵢ. Fit the observed zeros and ones with Bernoulli probabilities pᵢ. The index uses the chance-adjusted curve (pᵢ − cᵢ)/(1 − cᵢ) = qᵢ, so chance maps to zero. For example, with c = ¼ at θ = b, raw success is ⅝ and adjusted success is ½.

Calibrate each bank on a complete declared calibration roster with both anchor abilities fixed. Estimate item parameters and other system abilities by maximizing the weighted log likelihood. For T tasks and m items on a task, each of its five responses per item carries weight 1/(T × m × 5) per system. Duplicating the entire item list on one task therefore leaves its influence unchanged. Pin the fitter, solver settings and convergence checks. Require an identified finite optimum, usable information matrix, a connected response design and a higher observed task-weighted chance-adjusted success rate for the upper anchor on each bank. Report per-item pass totals, fitted curves, anchor residuals and coverage. A constant item, separation, reversed anchor order or unidentified slope that prevents calibration leaves the link pending. Revise an unsuitable bank prospectively, with a new version and new registration.

Freeze the fitted bank. Estimate each additional system's θ on that bank using the same five-slot weights. For a finite estimate show the 95% RFC-0027 whole-build interval conditional on the calibration. Draw five slots with replacement within each task, independently across tasks. Refit θ at fixed item parameters for each weighted combination and use RFC-0027's interpolated quantiles. Keep infinite estimates at their respective tails. For undefined draws, place their mass in the lower tail when finding the lower endpoint and the upper tail when finding the upper endpoint. An endpoint touching that mass or an infinite value stays unmeasured. Report the affected mass. The two fixed points are scale definitions. The interval covers build variation on the fixed bank and excludes uncertainty from choosing tasks or calibrating anchors.

### Replace a retired system

Register a successor before the old pin disappears when possible. Run it alongside both anchors on the last reproducible bank, freeze its measured progress coordinate on the old scale, then carry that coordinate and the surviving anchor's coordinate into the next bank. Require two distinct finite coordinates, matching pins and complete five-slot cohorts across the handoff. Keep the overlap ledger, uncertainty, old anchor IDs and conversion in a new link revision. If the old pin has already retired, a previously registered overlap with that same evidence suffices. Without it, mark the break, start a separately labelled scale and leave the gap unlinked. Never assign an incoming model 320 because its predecessor had 320.

## What ships it

On two adjacent MAJOR banks, reproduce the frozen-artifact pass, both anchor cohorts, item weights, fit, scale coordinates and one free system's estimate and interval from official RFC-0005 disposable-container evidence. A second verifier must recover the chance-floor example, the equal-task weighting and the same linked points. Exercise a genuine zero, a missing cell, nonidentifiable fit, qualified anchor handoff and loss of overlap. Publish a versioned calibration manifest and RFC-0001 note linking both banks and their limitations under RFC-0033 release approval. Jailed results and derivatives stay private and unofficial.

## Comparability note

Compare progress points only along a documented chain of calibration links. Report the bank, scale and anchor revisions on each point. Do not backfill an early release without its registered anchor evidence. Under RFC-0001, the original MAJOR composites retain their own scales and permanent snapshots. Within-task comparisons still require their original keys. A scale change starts a new revision with a comparability note.

## Dissent

- **dissent** wants the link in the base policy, before any 0.x score: "A cross-version link works like AA's Progress Index." (its RFC-0004).
- **architecture** placed it at 2.0, to bridge the multi-task change: "RFC-0031, an anchored cross-version scale like AA's Progress Index, bridges it."
- **delivery** placed it at 3.0 and later: “3.0+: RFC-034 a cross-version progress index (IRT, like AA's Progress Index)”.

## Open questions

Which second pin can the lead reproduce on both banks with the owner's approved access and budget? Which items separate the calibration systems? Record the actual pins, fitted parameters and missing historical coverage before claiming a link.

## References

- [Council synthesis, dissent RFC-0004, architecture RFC-0031, delivery RFC-034 and product's 2.x/3.x list](../docs/council/2026-11-28-v0-council.md) · [AA Progress Index](../docs/research/2026-11-28-prior-art.md)
- [Versioning](0001-versioning-and-comparability.md) · [Frozen anchor](0014-score-contract-v1.md) · [Five slots and intervals](0027-repeats-and-uncertainty.md) · [Roster and pins](0028-roster-and-budget.md) · [Multi-task aggregation](0042-multi-task-aggregation.md)

## Clarifications at acceptance (2026-11-29)

Accepted by the lmark Lead under the owner's delegation (owner veto stands). Official evidence waits for RFC-0005
containers; jailed results stay private. Every threshold and scale value here is an uncalibrated pilot value.

- **Anchors.** The upper anchor is still open: a hosted system qualifies only while its immutable id, returned identity and access can be verified at each MAJOR. Until two anchors exist and calibrate on adjacent banks, RFC-0014's frozen anchor stays the only cross-version link.
