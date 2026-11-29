# RFC-0050: Novel rules and generated variants

- **Status:** Accepted (2026-11-29)
- **Version:** lmark/2.x pilot
- **Prerequisites:** RFC-0012, RFC-0027, RFC-0035, RFC-0049
- **Owner decisions:** One fixed prompt per task revision. Every use of the owner's machines and each outward release needs his typed word under RFC-0049.

## Summary

Measure whether a system can learn an invented rule system or language from fresh documentation. Report correctness on unseen cases and the change from a familiar rule system, in percentage points. These are unscored pilot measures beside the composite. Inclusion would need a later RFC.

## Scope (Arca decision)

Provide the rules and examples in the task. Grade transfer to unseen cases with an independent checker. Compare matched familiar, private and freshly generated variants. Record the generator version and keep held-out seeds and answers in the owner-local pool.

## Motivation

The council called for hidden siblings because a published winning build can teach later systems a particular solution. ARC's public and private splits address a similar exposure problem. A new fixture can test the same learned rule. Here the rule itself changes, so a familiar solution can give the wrong answer even when it reads the new inputs correctly. [Council synthesis](../docs/council/2026-11-28-v0-council.md) · [Prior art §3](../docs/research/2026-11-28-prior-art.md) · [Hidden siblings](0035-hidden-siblings-and-contamination.md)

## Specification

### Register a matched triplet

Choose a task family with a deterministic input, output and answer convention. Each arm asks for an executable solver and supplies a complete rule sheet, worked examples and the same interface. For example, a familiar evaluator might resolve equal-priority operations left to right. A private evaluator could apply a documented alternative tie rule. A verifier-held witness must distinguish the two even after renaming the operators. This example is illustrative.

| Arm | Source of the rule sheet |
|---|---|
| Familiar | An established rule system. Record its source, revision and known public exposure. Use new test inputs. |
| Private | A previously authored, unpublished rule system from the sealed pool. Record its provenance and access history. |
| Fresh | Generate a new rule system for this cohort after freezing the generator and sampling plan. Derive its sheet and examples before any build. |

Match the three arms on counts of primitive operations, exceptions, worked examples and hidden cases. Match each case triplet on input size in grammar nodes, longest rule chain, reference evaluation steps and whether it exercises an exception. Freeze the counting rules and the ordered match table. For prose size require the longest sheet, including examples, to be at most **1.10 times** the shortest in words under a pinned tokenizer. This uncalibrated pilot tolerance allows natural wording while limiting extra reading. Use exact counts for structural matches to control work without inventing a difficulty scale. Show the actual counts. A blind reader must be able to solve the cases from each sheet and identify any extra prerequisite skill. Reject a mismatch before registering builds. Preserve the rejection and reason.

Use **five matched unseen case triplets** sampled without replacement from the eligible matched bank under a recorded seed. Five is an uncalibrated pilot size chosen to permit an exact case interval alongside the five-slot interval. Freeze the panel across systems and builds. Each arm's five cases together must cover its declared rule features, including an unseen combination of rules. Register only families for which the sampling plan guarantees that coverage. Treat variation across a new rule family as a separate question.

### Keep the answers independent and private

Under RFC-0049 the custodian records the pool rotation, case IDs, **generator revision and actual seeds**, sampler, rule and case manifests, sheet, starter, answer key and checker digests in the private trial record. Register the arm's task version and link every immutable RFC-0002 run to that manifest. A different delivered sheet or starter requires a new task version. Freeze each arm before its first prompt and verify byte-identical delivery across its slots. Use owner-local inference and grading for all arms.

Before release to the runner, compare normalized rules, worked examples and test inputs with the public materials, prior rotations and one another. Check renamed or reordered equivalents by canonicalizing syntax and testing semantic witnesses. Reject an unseen input equivalent to a worked example, duplicate case triplets, or a private or fresh rule equivalent to a comparison arm or a known published rule in the checked inventory. Record the inventory, normalization and witness results. Inspect the staged starter and profile for answer files, hidden inputs, seeds or prior attempts. Verify mounts and route receipts, then review sealed trajectories for actual disclosures. A gap alone establishes no exposure. On confirmed leakage retire the rotation, retain its attempts as compromised and register a new triplet under RFC-0035 and RFC-0049.

Stage only the arm's fixed prompt, documented examples and starter. After the timer stops, grade the sealed solver on unseen inputs outside the build session. Keep expected answers out of the solver process. Derive them with a verifier implementation independent of generator and contestant code. Reproduce them with the documented derivations. Bind the RFC-0012 calibration receipts for a working solver, an empty submission and a broken solver for each tested rule to the checker revision. A verifier fault leaves its observation pending.

### Estimate transfer

Register five fresh RFC-0027 build slots per arm and system. Block the three arms by repetition, interleave their order as registered, and match harness, effort, serving configuration, limits and isolation. Keep each case triplet together across arms. Score each solver × case as 1 for the expected answer and 0 for a measured wrong or missing answer. A measured system gate failure or confirmed hard integrity finding contributes five zeros. A lost observation without a decisive verdict stays missing. System-charged attempts use their slot. Only a linked infrastructure retry can fill it. Recheck a verifier fault on the same archive.

For each arm report correct / 25 planned cells, observed and missing counts, and transfer accuracy = 100 × mean of its five case fractions across the five builds. Show **private minus familiar** and **fresh minus familiar** in percentage points. For example, 20, 16 and 14 correct out of 25 respectively in familiar, private and fresh arms give 80%, 64% and 56%, with gaps of −16 and −24 points. A missing required cell leaves its arm estimate and dependent gaps pending.

Give three 95% intervals for each accuracy and gap. For case variation on these builds, enumerate RFC-0027's 3,125 ordered five-index draws with replacement over case triplets. For build variation on these cases, do the same over whole repetition blocks. For variation on both axes, cross the two independent sets of draws with product weights and recompute the statistic on the selected rows and columns. Use the same indices across arms within a draw, including repeats. This preserves common cases and build blocks. Record method exact, metadata seed 0, axis, draw count and linear quantiles at sorted positions (count − 1) × 0.025 and × 0.975. Round only for display. The intervals describe the registered triplet and panel design.

## What ships it

- Recreate an authorized owner-local triplet from its pinned revisions and seeds. A second verifier reconstructs the match table, semantic witnesses, answer keys and checker calibration. Demonstrate rejection of a renamed example and a leaked seed.
- Complete the registered official RFC-0005 disposable-container cohort for one system. Rebuild the case-by-slot tables, gaps and three intervals from sealed evidence. Exercise a failed solver, a linked retry and a missing checker result. Check the worked arithmetic and a constant matrix with zero interval width.
- Jailed evidence and its derivatives stay private and unofficial. Keep seeds, generated variants, answers, digests and per-attempt evidence in RFC-0049 custody. Only reviewed aggregates and opaque IDs cleared by RFC-0018 and separately approved by the owner may leave.

## Comparability note

Compare systems within the same rule triplet, rotation, case plan, checker, slot policy and matched run settings. A new generator, rule, rotation or sampling plan starts a new series. Report any residual difficulty or exposure difference with the gaps. The RFC-0035 task-1 gap retains its own units and sign convention.

## Dissent

This scope was added after the council synthesis.

## Open questions

Do the matched step counts and sheet lengths predict comparable human difficulty? How wide are the case and build intervals on the first authorized rotation? Use that evidence before changing either pilot value.

## References

- [Arca decision and coverage review](../docs/decisions/2026-11-28-astra-brainstorm.md#proposed-rfc-scope) · [Probe calibration](0012-probe-framework.md) · [Five-slot bootstrap](0027-repeats-and-uncertainty.md)
- [Owner-local pool and export](0049-owner-local-held-out-task-pool.md) · [Unscored pilot precedent](0048-cross-play-matrix.md)

## Clarifications at acceptance (2026-11-29)

Accepted by the lmark Lead under the owner's delegation (owner veto stands). Unscored: it reports beside the composite
until a later RFC says otherwise. Official pilot evidence waits for RFC-0005 containers; jailed results stay private.

- **Pilot values.** The 1.10 word-length allowance, five matched case triplets and five build slots per arm are uncalibrated pilot values; the first pilot records the measured spread, and a change after that is a versioned clarification.
- **Owner's machines.** Seeds, generated variants and answers stay in the owner-local pool (RFC-0049); each use of his machines and each export waits for his typed word.
