# RFC-0035: Hidden sibling prompts and contamination policy

- **Status:** Accepted (2026-11-29)
- **Version:** lmark/1.x (additive)
- **Prerequisites:** RFC-0015
- **Decisions:** [2 (official containers), 3 (brand clearance), 8 (host aliases)](README.md#decisions-2026-11-28)

## Summary

Build the public viewer and a privately varied version from scratch on the same system. Report the difference in verified task-1 probe credit, in percentage points, alongside the two means. The public task and its 1.0 score keep their permanent records.

## Motivation

The council called for “Hidden sibling prompts and a contamination policy, tracking the public-vs-hidden gap.” Once the winning viewer is public, a system may already know how that particular viewer works. A hidden fixture rebuild tests whether a finished app reads new data. A sibling build also tests whether the agent can follow a fresh specification. Security asked to “Keep and rotate hidden result sets, probe names and self-use questions; publish the gap between public and hidden scores.” AA removed public questions from Omniscience, and ARC reports separate public and held-out results. [Council, security and dissent](../docs/council/2026-11-28-v0-council.md) · [Prior art §§1a, 3 and 5 row 12](../docs/research/2026-11-28-prior-art.md)

## Specification

### Make and keep a sibling

Before seeing submissions, the task maintainer uses a private seed and a versioned recipe to vary one task-1 brief. For example, vary the organization and references of the supplied results and media, describe that layout in fresh wording, and ask the viewer to resolve the same run-to-media links. A copied viewer with fixed paths should miss those links. Keep the seven surfaces, schema semantics, statistical conventions, brand clearance, data volume, offline build, two viewport widths and accessibility requirements matched. Record each changed requirement beside its public counterpart, expected answer and probe case. Reject a sibling that only changes names or hides an extra skill, or whose variant-specific requirement the verifier cannot distinguish. The example describes a recipe, never an active case.

Keep the source prompts, recipe inputs, seeds, answers and rotation manifest only under the owner's gitignored `tasks/01-viewer/hidden/` on the private verifier. Keep this directory outside every jail and container mount, outside Git history and, for official work, off the build host. The runner delivers only the selected prompt to its assigned fresh session and stages only that arm's build inputs. Verify the delivered bytes against the registered prompt digest under RFC-0003. Never copy the pool or answer key into a workspace. Supply the RFC-0004 replacement fixtures to the scoring copy only after freezing the build. Protect prompt-bearing session exports, relay records and viewer outputs as private evidence. Use owner-local inference for the private pilot. RFC-0049 owns the wider private task pool and its local custody rules.

Freeze an opaque sibling ID, rotation ID, private manifest digest, both task versions, scoring case map, verifier and hidden-set digest before either arm runs. Under RFC-0004, a changed delivered prompt or starter gets its own `task_version`. A rotation of verifier-only fixtures or private case aliases leaves that version intact. Preserve stable probe IDs for scoring. Rotate the sibling, hidden result set and private probe names for **each new cohort** in the pilot. Keep each arm fixed across its five slots and across systems. Where self-use is measured separately, rotate the private questions per pass under RFC-0026 and retain the registered retry draw. “Each rotation is versioned.” [Security lens](../docs/council/2026-11-28-v0-council.md)

### Measure the gap for one system

Register one public arm and one sibling arm per system. Use exactly five independent RFC-0027 build slots per arm, interleaved in a predeclared order, with fresh sessions, common harness, checkpoint, effort, serving settings, limits, isolation and cleared brand subset. Apply the same verifier and matched case plan to both arms. Keep all attempts, system failures and linked infra replacements under the five-slot rule. Compare only systems for which both arms are authorized and complete.

The diagnostic score for a build is 100 times the raw RFC-0014 probe mean (the equal-weight mean of the ten verified RFC-0013 case fractions). A measured system-charged gate failure or confirmed RFC-0015 hard finding gives zero. Missing required evidence without a decisive zero makes the arm and gap pending. Report gate passes, hard findings and missing counts with the five scores. This common unit needs neither an anchor nor a public ballot on private work.

For each system, subtract the sibling mean from the public mean. For each arm use RFC-0027's 3,125 equally weighted ordered whole-build resamples and its 95% percentile interval. For the gap, take all 3,125 × 3,125 independent differences of resampled arm means with their weights. Use the same linear quantiles at 0.025 and 0.975 before display rounding. These intervals describe build variation on this sibling. For example, five public scores of 80 and hidden scores of 0, 80, 80, 80, 80 give means of 80 and 64, a gap of +16 points and an interval of [0, 48].

### Act on exposure

After publication, keep the public brief as the canonical task. Record the winning site's release date and revision and whether each build followed that exposure. As security put it, “After the first publication, agents can find earlier winners with web search, so build-time web search stays off.” Apply the existing egress and trajectory checks and record any attributable policy event under RFC-0015. Similar designs or a large gap alone establish no violation.

For the pilot, flag a system for review when its gap is at least 10 percentage points and the lower 95% bound exceeds zero. Compare case difficulty, failures, exposure dates and trajectories before reporting an explanation. A confirmed disclosure of private material retires that rotation immediately, regardless of gap. Preserve its ledger, date the exposure, label affected comparisons compromised, withhold their gap from clean comparisons and register a fresh rotation for both arms. Never subtract a gap from the public score or silently replace a slot. Keep all registered arms visible by opaque ID. Release only cleared summaries and safe attempt metadata under RFC-0018 and RFC-0033, with the owner's release authorization. Withhold any text, media or link that could reveal the sibling.

## What ships it

On private controls, regenerate a rotation from its registered inputs, check the matched requirements with RFC-0012's calibrated positive and broken viewers, and demonstrate a stale public-path assumption failing its corresponding sibling case. Verify that the whole pool is absent from contestant mounts, Git and release inventories. Reproduce the example interval and a pending gap. Follow a simulated disclosure through retirement, new IDs and the retained old ledger. Complete both registered arms for at least one system in official RFC-0005 disposable containers. A second reader must recover the gap and both intervals from the sealed slots. Jailed rehearsals and their derivatives stay private and unofficial.

## Comparability note

No 1.0 number changes. The gap compares two separately identified task versions on matched skills. Never pool their runs or insert sibling results into the canonical ranking. A changed rotation, verifier or case mix starts a separately labelled diagnostic. Retain both manifests. A historical public build cannot supply a missing sibling attempt.

## Dissent

The dissent lens wanted this before launch: “0.9 integrity (RFC-0014 trajectory scan and hidden siblings; RFC-0015 contamination policy for the public prompt and the winning site).” Its reason was “The prompt is public and the winning viewer goes live at [the public lmark site], so later systems can see or copy the answer and task 1 saturates.” RFC-0034 carries the same objection into adoption. The brackets omit the site name. [Council dissent](../docs/council/2026-11-28-v0-council.md) · [Winning viewer](0034-public-site-adoption.md)

## Open questions

How much gap comes from the sibling's difficulty on the first rotation? Do five builds distinguish that effect from build variation? Review the pilot trigger and rotation cadence against those results before changing either for a later cohort.

## References

- [Versioning](0001-versioning-and-comparability.md) · [Hidden rebuild set](0004-task-01-starter-kit-v1.md) · [Probe calibration](0012-probe-framework.md) · [Task-1 probes](0013-task-01-probes-v1.md) · [Integrity](0015-integrity-scan-v1.md)
- [Repeats and uncertainty](0027-repeats-and-uncertainty.md) · [Publication rules](0033-publication-rules.md) · [Owner-local held-out pool](0049-owner-local-held-out-task-pool.md)
- [Council synthesis and lenses](../docs/council/2026-11-28-v0-council.md), architecture RFC-0026, security RFC-011, delivery RFC-028 and dissent RFC-0014/0015.


## Clarifications at acceptance (2026-11-29)

Accepted by the lmark Lead under the owner's delegation (owner veto stands).

- **Pilot values.** One shared sibling per cohort and the 10-point gap with a positive lower endpoint are pilot
  values, revisited with evidence through an RFC change. Siblings stay in the gitignored `hidden/` folder only.
