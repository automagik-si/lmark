# RFC-0055: Fix, operate and research task families

- **Status:** Accepted (2026-11-29)
- **Version:** lmark/2.x pilots feeding 3.0
- **Prerequisites:** RFC-0005, RFC-0012, RFC-0049 plus owner-selected cases, disposable Arca VM images and verifiable sources.
- **Owner decisions:** The owner selects the cases. His typed word and the RFC-0005 provider are required before using a private repository or provisioning an operate VM. RFC-0049 governs each use of his machines and each outward release.

## Summary

Pilot one fix, one operate and one research task. A fix must correct a known defect, an operation must produce a specified machine state, and a research answer must be both correct and supported by its citations. Report each family separately beside the composite. These are unscored pilots. Entry into a later index requires a new RFC.

## Scope (Arca decision)

For fix tasks, select real bugs from owner-private repositories and grade against known outcomes. For operate tasks, provide a disposable Arca VM and check its observable final state. For research tasks, require verifiable answers and check that the cited sources support them. Supply one starter and independent grader per family. Each pilot needs owner-selected cases and its corresponding VM image or verifiable source material.

## Motivation

The council's build gate checks a finished artifact. Different tasks leave different evidence. A passing test written by the agent cannot establish that the owner's bug is fixed. A service can report a successful command while a client still receives the wrong result. A citation can resolve to a real document that describes a different population. The prior-art review records a container test that accepted a file merely because it existed. This pilot requires each grader to demonstrate the distinction its task depends on. [Council synthesis](../docs/council/2026-11-28-v0-council.md#synthesis) · [Prior art, long agentic benchmarks](../docs/research/2026-11-28-prior-art.md#4-long-open-agentic-benchmarks)

## Specification

### Admit each concrete task

Each task needs its **own Accepted task RFC before its starter or grader is built**, following RFC-0039. Name the behavior to deliver, fixed prompt, starter boundary, known outcome, allowed tools and routes, independent observations, units and tolerances, control expectations, slot policy and ship evidence. Use opaque case IDs in Git. Keep private names, source, images, solutions, passages, digests and access receipts in the sealed RFC-0049 manifest. A family can proceed once its own inputs and approvals exist.

For each pilot freeze one owner-selected case, one versioned starter and one independent grader before comparative attempts. One case per family is an uncalibrated pilot size chosen to validate one complete grading path. Register five fresh slots per eligible system on that case. Five is an uncalibrated pilot size borrowed from RFC-0027 to measure run variation on a fixed case. Pin task and grader revisions, image or corpus, model and effort, harness, serving configuration, resource limits and delivery policy. Use RFC-0003 clean profiles and a byte-identical first prompt. The agent sees only the starter and its own work. The grader runs on the separate local verifier with private read-only expectations. All private model traffic, grading and raw evidence stay in RFC-0049 custody.

### Fix a known defect

The owner nominates a real bug from a private repository he selects. Wait for his typed authorization covering the repository, revision and local use, and for the RFC-0005 provider, before obtaining it. Choose a case with a reproducible failing behavior, an owner-confirmed correct outcome and working neighboring behaviors that the patch must preserve.

- **Starter.** Stage a clean export of the defective revision, a concise bug report naming the affected interface, and pinned dependencies for an offline build. Exclude repository history, remotes, later fixes, private issue links, credentials and verifier tests. Seal the tree and the allowed patch paths.
- **Grader.** Apply the submitted change to a clean copy of that base, rebuild offline and exercise the behavior through its ordinary interface with verifier-owned inputs. Compare observed outputs or state to the frozen oracle, then run the registered regression checks. Accept any patch within scope that meets all checks. Record the patch digest, build result and each expected and observed outcome. The unmodified base must reproduce the bug. A known repair must pass, and a partial repair must fail its declared check even if the agent's own tests pass.

### Operate a disposable VM

Select a bounded operation with a known initial defect and a client-visible goal, such as restoring a service that must still work after restart. The owner authorizes the case, image, operator, route and window with his typed word before provisioning. Use the official RFC-0005 container for the contestant and a separate, disposable **Arca VM** for the target. Stage only the task-scoped route and credentials. The VM provider's controls stay outside the contestant's reach.

- **Starter.** Freeze a clean base image by digest, the initial data and configuration, permitted actions, expected service behavior and any persistence requirement. Give every attempt, including an infrastructure retry, its own fresh clone and disposable volumes. Before delivery, read back the image, resources, routes and task-specific initial-state checks from outside the guest. A baseline mismatch blocks delivery.
- **Grader.** At run end freeze the VM state and detach contestant access. From the verifier, inspect a disposable copy and exercise each required client transaction with private inputs. For a persistence requirement, repeat the transaction after a verifier-controlled restart. Check the registered invariants, including retained data where relevant. Capture responses and state evidence externally. Calibrate against the bad baseline, a working target and a target that appears healthy but fails a required transaction. After sealing evidence, destroy the clone and its volumes, revoke task credentials, verify disposal and repeat the initial-state check on the next fresh clone. A failed reset or uncertain isolation holds dependent trials pending.

### Research a verifiable answer

Select a question with checkable facts and source material the owner may stage locally. Freeze the edition or capture date of each document. Reject questions that require an opinion, an unavailable live source or an ambiguous answer key.

- **Starter.** Supply the question, an offline source corpus with stable document IDs and passage locators, and a simple answer form. Ask for each required claim's value, unit, relevant date or population, and the passage supporting it. Declare any allowed derivation. A dated table and a nearby table for a different year make a useful control.
- **Grader.** Freeze the expected claims, accepted forms, units, any rounding tolerance, and a verifier-checked map from passages to the facts they establish. For a derived claim, pin the expression and check each input and its cited passage. Grade answer correctness and citation support separately. Resolve **every** submitted citation to the pinned source and locator. Check whether the passage supports the specific claim with its qualifiers. A correct value with no supporting citation, a real passage about the wrong year, or an extra unsupported citation fails the submission. Require support for every substantive claim, including additional claims. A citation may support several claims only if each link checks out.
- A previously unlisted passage may be valid. The independent verifier checks it against the frozen source and claim rule and records the passage, relevant facts and derivation. An unresolved link stays pending. If a new rule or corrected key is needed, version it and regrade all affected sealed answers. No vote on writing style enters the verdict. Calibrate with a fully supported answer, a wrong answer with a real citation, and a correct answer with a plausible but irrelevant citation.

### Record and report outcomes

Give each required check an ID and record pass, observed fail or unverified with its evidence. Success requires all required checks to pass. For research, also show correct required claims / required claims, required claims with verified support / required claims, and supported citation links / submitted links. A submission with no links has zero coverage of required claims and an undefined link fraction. These all-check requirements implement the registered outcomes. Any task-specific numerical tolerance must have its own reason and pilot label in the task RFC.

A measured failure or confirmed hard integrity finding uses the slot and establishes failure. Record system stops, cap hits and run-end reason separately from the artifact verdict. A verifier fault with no decisive failure leaves the verdict pending. Retry verification on the same sealed patch, VM state or answer. An RFC-0003 infrastructure retry alone can replace the interrupted attempt within its slot, with the same case, fresh environment and link to its predecessor. Preserve every attempt.

Show successes, failures and pending slots against five per system and family. Give the mean success indicator and its exact RFC-0027 95% interval over five whole slots on a complete panel. A missing required verdict leaves that estimate pending. Show per-check counts alongside it. Keep the three family results separate. Future RFC-0051 expert-time work needs independent human times and a task ladder before it can estimate a horizon.

## What ships it

1. For each family, produce the Accepted concrete task RFC, pinned starter and independent grader. Bind the RFC-0012 calibration matrix to the exact controls, references, runtime and grader revision. Show that an empty submission earns no success, each working control passes, and each deliberately broken control fails its predeclared target with only its predeclared collateral failures.
2. Complete one registered five-slot panel for each family on official RFC-0005 containers in authorized owner-local custody. For fix, reproduce the defect and its repair on clean copies. For operate, reproduce before/after observations and show that a changed VM leaves no state in the next attempt. For research, recover every claim verdict and citation edge from the frozen corpus, including rejection of a correct answer backed by the wrong source.
3. Have a second verifier reproduce the family counts and intervals from sealed evidence. Exercise a failed submission, a linked infrastructure retry and a missing verifier observation. Track evidence per family so a blocked family remains visibly pending. Jailed rehearsals and derivatives stay private and unofficial. Only RFC-0018-cleared, separately owner-approved aggregates and opaque IDs may leave.

## Comparability note

Compare systems only on the same task revision, start state, case draw, grader, evidence rules, system policy and limits. A changed base commit, image, source edition or prompt starts a new task series. A revised grader requires linked regrades of the same archives or a non-comparable note. These pilots supply neither ranked main-index runs nor a pooled family score.

## Dissent

This scope was added after the council synthesis.

## Open questions

Which defective revision, disposable image and verifiable corpus will the owner select and authorize? Which accepted alternatives and near misses will distinguish a valid result on each? Record those answers in the concrete task RFC and private manifest before building.

## References

- [Arca decision and coverage review](../docs/decisions/2026-11-28-astra-brainstorm.md#proposed-rfc-scope) · [Task RFC precedent](0039-task-02-game.md) · [Disposable provider](0005-run-sandbox.md) · [Probe calibration](0012-probe-framework.md)
- [Slot accounting](0027-repeats-and-uncertainty.md) · [Unscored pilot precedent](0048-cross-play-matrix.md) · [Owner-local custody and export](0049-owner-local-held-out-task-pool.md)

## Clarifications at acceptance (2026-11-29)

Accepted by the lmark Lead under the owner's delegation (owner veto stands). Unscored: it reports beside the composite
until a later RFC says otherwise. Official pilot evidence waits for RFC-0005 containers; jailed results stay private.

- **Owner's word.** Each family waits for the owner's selected case and his typed authorization (private repository, VM image, source corpus); every use of his machines and every export needs its own word (RFC-0049).
- **Task RFCs first.** Each concrete fix, operate or research task gets its own Accepted task RFC, with any numeric tolerance justified there, before it is built (the RFC-0039 pattern). One case and five slots per system are uncalibrated pilot sizes.
