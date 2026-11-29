# RFC-0014: Score contract v1

- **Status:** Accepted (2026-11-29, lmark Lead under the owner's delegation; the owner can veto)
- **Version:** lmark/0.3 "Probes and integrity"
- **Prerequisites:** RFC-0001, RFC-0012
- **Decisions:** [1 (public scale), 2 (sandbox), 5 (arena sufficiency), 8 (public aliases)](README.md#decisions-2026-11-28)

## Summary

The 0.3 run page shows one internal score, the probe layer relative to a named Inkling run at 1000. A verified app failure or hard integrity finding scores zero. A missing observation has no numerical value. A snapshot ID lets a reader recover the exact calculation shown on a permanent page.

## Motivation

“Direction-aware ratios, a bounded mapping, an epsilon floor so only the gate can zero a score, a named frozen anchor set to 1000 and rescored in every version, and score snapshot ids on run pages.” The council identified the defects directly. “The weighted harmonic mean goes to 0 or becomes undefined when any layer is 0, which makes self-use a hidden second gate. There is no direction rule for lower-is-better metrics. The reference run is never named, and an arena rating that keeps moving sits on a 'permanent' page.” [Council, synthesis and conflict resolution 8](../docs/council/2026-11-28-v0-council.md)

## Specification

### Choose the zero, missing or scored outcome

| Evidence | Derived result |
|---|---|
| RFC-0015 confirms a hard flag, or RFC-0008 records a measured, system-charged app-gate failure | Set `score: 0`. Record every established reason, the hard flag IDs and the gate digest. Untested layers are null with a reason. A hard finding can decide eligibility even if another check is unavailable. |
| Unverified gate, absent gate, preview check only, incomplete integrity coverage, verifier outage, missing calibration, anchor or required probe evidence | In the absence of a decisive zero above, write `score: null` with a reason. Use `not_rescorable` for unavailable historical evidence. Keep infra attempts and linked reruns in the ledger with their original attribution. |
| Gate passes, integrity coverage is complete with no hard finding, and all required probe rows are verified | Compute the probe score below. Record any soft flags for the future judge. |

Integrity is part of eligibility. It never rewrites the stored app-gate verdict. Zero on a measured failure is the explicit RFC-0008 rule, including a null submission. W6's unsupported-lock verdict is unverified. A failed probe on a gated, eligible submission is a measured zero **for that case**.

### Measures, directions and scale

Product's direction rule is “m/m_ref when higher is better, m_ref/m when lower is better”. Each metric definition must declare its unit, direction, domain, treatment of zero and aggregation before use.

| Measure | Direction and use |
|---|---|
| Correct data, BT, Pareto, distributions, offline, layout, keyboard, contrast and own tests | Higher fraction of passing cases is better. Each of the nine RFC-0013 rows gives a number in [0,1]. |
| Transfer bytes | Lower is better. The tenth row maps bytes to the fraction of cases within RFC-0013's inclusive budget. The boundary already accounts for direction. |
| Raw probe measure `m` | Higher is better. Add the ten fractions and divide by ten. Include every required ID, including observed zeros. |
| Later output efficiency and performance | Inverse ratios for positive bytes, CPU time, memory or latency; direct ratios for positive throughput or frames per joule. The owning RFC defines each measured flow and how to handle a genuine zero before admission. |
| Later judge, arena and self-use | Bounded rubric credit and task success are higher-is-better. Map ratings to bounded credit before normalising. Raw Elo never enters a harmonic mean. The prior-art example is AA's `clamp((Elo-500)/2000)`; RFC-0031 fixes the eventual judge and arena mappings. |
| Time, tokens, cost and energy of the agent's build | Process measurements retain their units and separate ranking. |

For a nonnegative higher-is-better measure and positive reference, let `r = m / m_ref`. For a positive lower-is-better measure and positive reference, let `r = m_ref / m`. A ratio metric with a zero reference is undefined. Require a specified zero rule for an inverse metric or leave that input unverified. In v1 the only normalised measure is the raw probe mean. Apply the bounded mapping **S = min(2000, max(50, 1000 × r))**. Store sufficient inputs to recompute the exact fractions. Round only the displayed score to the nearest whole point, halves up.

The epsilon floor is 0.05 of the reference, or 50 points, following the task reference's `FLOOR = 50.0` (“no layer score goes below this (keeps the harmonic mean defined)”). The upper bound is twice the anchor. It limits leverage from a weak reference while leaving raw improvements visible. For `m_ref = 0.40`, probe means 0, 0.20, 0.40 and 1 give 50, 500, 1000 and 2000. A gate failure with the same workspace evidence gives 0. One layer makes the 0.3 eligible score equal to S. The multi-layer weighted harmonic mean, weights and arena sufficiency rule belong to RFC-0031 and decision 5.

### Freeze the Inkling anchor

The Lead registers the baseline Inkling-2-Mini task-1 system key before inspecting candidate scores. For `anchor/1` take the lowest run number in that declared system and task version with RFC-0005 official container eligibility, a verified passing app gate, complete integrity with no hard flags and positive, verified probe mean. List earlier run IDs and exclusion reasons. A single eligible Inkling run is sufficient. Publish the anchor ID with every eligible published cohort. Its private manifest fixes the actual run ID, measurement and final workspace digests, mode, task and system keys, versioned anchor-pass report, and the exact reference mean. The task's fictional rating anchor and RFC-0012's hand-built control cannot fill this role.

If only jailed Inkling runs exist, apply the same selection rule within that private mode for rehearsal under **`anchor/0`, jailed, unofficial**. Reserve `anchor/1` for the first eligible container run. With no qualifying run leave the normalised score pending and retain raw probe results. Never promote a jailed record or re-pick an anchor to improve its score. Re-evaluate the frozen artifact at each scoring version, using a pinned anchor pass for that version. Normalise every candidate in the cohort to that one reference mean. If regrading leaves the anchor ineligible or produces zero reference credit, the scale is unavailable. Replacing the anchor is a MAJOR change under RFC-0001.

### Score files and permanent pages

The production scorer belongs in the Go runner module. Keep RFC-0004's standard-library Python reference for the synthetic task statistics and independently cross-check it on both fixture sets. The fixture's sample six-layer scores give the viewer something to render. They cannot establish an lmark/0.3 benchmark score.

Write the derived `scores/<spec>.json` under the run, e.g. `scores/lmark/0.3.json`. Include the run ID, spec, task and system keys, original isolation and eligibility, scorer version (`<spec>+<git commit>`), anchor version and manifest digest, measurement/manifest and annotation digests, gate and integrity results, probe bundle and report digest, case totals and raw fractions, reference mean, floor, cap, unrounded layer result, display score, status and missing reasons. Store flag IDs and evidence references. Judge and arena snapshot fields are null with “layer not active” in 0.3.

Compute `snapshot_id` as `sha256:` plus the SHA-256 of the RFC-8785 canonical score payload before adding that field. Keep a write-once copy by snapshot ID, then atomically publish the per-spec file for that run. A retry on identical inputs resolves to the same snapshot. An annotation, new probe pass or later dated arena snapshot produces a separately addressable result. Show the score label, spec, anchor and snapshot ID on the permanent run page, with a link to the exact revision. Use hardware-role aliases in shareable evidence. Raw measurements stay sealed.

## What ships it

Reproduce the four numerical examples, a lower-is-better test (halving a positive cost doubles its ratio), gate failure, hard flag after a passing gate, soft-only finding, missing observer and zero reference. Recompute one Inkling anchor at exactly 1000 and one other workspace from the stored evidence. Regrading must retain the old snapshot and the same raw measurement digest. The private anchor rehearsal cannot ship 0.3. Require the official container anchor, RFC-0015's adversarial and null controls and RFC-0001's release note.

## Comparability note

0.1 and 0.2 have no score files. In 0.3 compare only the same task version, spec, probe bundle, fixture pins, mode and anchor version, with a traceable scorer and score snapshot. A MINOR probe addition requires rescoring, a PATCH scorer fix requires full regrading, and the note lists each missing artifact and affected layer. A change to scale, formula or anchor is MAJOR. The 1.0 release fixes its public anchor at 1000 and declares the 0.x composites non-comparable. [RFC-0001](0001-versioning-and-comparability.md)

## Dissent

- **delivery** limits v1 to probes and asks for an explicit zero rule: "RFC-013 Score formula v1 (needs 001): gate ×
  probes only; a frozen reference run; inverted ratios for lower-is-better metrics; a floor; and a stated rule on
  whether a zero layer zeros the total."
- **product** freezes the anchor per major: "The reference is a named anchor run frozen per major version." Product
  and dissent put the full score formula at 0.8-0.9.
- **dissent**: "Fixed anchor runs are rescored at each major."

## Open questions

Which actual run ID and digests will fill the anchor manifest? Selection requires the first eligible Inkling artifact. How many runs reach the 2000 cap or the 50 floor? Report both counts with the first cohort before considering a new scale.

## References

- Synthesis: Consensus, item (g); Conditions, 0.3 RFC-0014; Conflict resolution 8.
- Lenses: architecture (RFC-0012 Score contract of its numbering), delivery (RFC-013), product (RFC-0080), dissent
  (RFC-0013 first composite).
- Prior art: §2 3DMark score formulas; §5 row 4; §1a AA Briefcase mapping.
- [Probe register](0013-task-01-probes-v1.md) · [Integrity verdict](0015-integrity-scan-v1.md) · [Composite milestone](0031-composite-v1.md)
- [Council text](../docs/council/2026-11-28-v0-council.md) · [Prior-art notes](../docs/research/2026-11-28-prior-art.md)

## Clarifications at acceptance (2026-11-29)

- **0.3 has no official anchor yet.** `anchor/1` needs a disposable-container run, which waits on RFC-0005's
  provider (Arca, or the owner's exception). Until then only `anchor/0` exists and every score is jailed,
  unofficial and private.
