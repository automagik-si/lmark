# RFC-0049: Owner-local held-out task pool

- **Status:** Accepted (2026-11-29)
- **Version:** lmark/1.x (additive, before private trials)
- **Prerequisites:** RFC-0002, RFC-0005, RFC-0012, RFC-0018, RFC-0035
- **Owner decision:** Every use of an owner's machine waits for his typed word for that use. The local measurement and outward release permissions are separate. [Reference-machine access](0024-m5-pro-protocol.md#owner-access-and-machine-record) · [Decisions 2 and 8](README.md#decisions-2026-11-28)

## Summary

Keep private tasks and their evidence on the owner’s machines throughout evaluation. Run inference and judging there. Only reviewed aggregates and opaque identifiers may leave, after the owner approves the export.

## Motivation

The council called for “Hidden sibling prompts and a contamination policy, tracking the public-vs-hidden gap.” RFC-0035 applies that to task 1. The later coverage review identified a separate need for private tasks, solutions, graders and variant seeds across task families. Sending a private brief to a hosted model, or quoting a revealing citation in a judge report, would disclose the case even if the pool itself stayed offline. [Council synthesis](../docs/council/2026-11-28-v0-council.md) · [Coverage review, item 18 and proposed RFC-0049](../docs/decisions/2026-11-28-astra-brainstorm.md#proposed-rfc-scope)

## Specification

### Register custody and selection

Before inspecting, transferring, installing or running anything on an owner's machine, record his typed authorization privately. It must cover the machine roles, operator, purpose, access route and time window. Stop at expiry or withdrawal. A new use outside that scope needs his word again. RFC-0024 limits the reference Mac to verified static replay and capture. Choose machines authorized for build, inference, verification and local judging. Official verification stays on a separate machine from the build.

The custodian keeps the master pool and access log in owner-controlled private storage on the verifier, outside Git, sync folders, contestant mounts and model profiles. Limit read access to the people and processes that need each item. Backups, if used, stay within the same approved custody. Keep the following records locally.

| Record | Contents |
|---|---|
| Pool manifest | Pool revision, task and variant versions, parent rotation, digests and private locations of prompt, starter/source, solution, citations, grader, reference output and seeds. Pin the generator, checker, rubric and metric definition. Record who may select, stage, judge and approve export. |
| ID map | Assign a random 128-bit ID independent of content to each task revision and rotation. Check for collisions and never reuse an ID. Keep the names, paths, seeds, content digests and lookup table private. Only opaque IDs are eligible to identify a task outside custody. |
| Selection ledger | Before viewing outcomes, freeze the rotation, task draw, systems, settings, slot order, intended measures and denominators. Bind them to the manifest digest. Reserve selected IDs once. Record every attempt, including failures, interrupted work and linked infrastructure retries. |
| Evidence ledger | Bind the RFC-0002 run and manifest digests, prompt match, calibrated grader, model and judge pins, local route and access receipts, observations and verdicts to each attempt. Preserve earlier revisions and append corrections with a reason. |

### Deliver one case and grade it locally

1. The trusted runner checks the manifest, opens a fresh session and stages only the selected prompt and required starter inside the assigned sandbox. Verify the delivered prompt digest. The agent can read that case and write its own workspace. Keep other cases, solutions, seeds, graders, judge evidence and prior sessions outside its mounts.
2. Send model requests only to the pinned owner-local inference service. Pin all helper roles there or disable them. Enforce approved local routes from outside the sandbox and verify effective mounts, routes and egress logs before and during each pass. Disable external fallback, search, telemetry, remote judging and cloud sync. If an identity or route cannot be verified, retain the attempt as unverified and stop the trial.
3. Freeze the output and validate its record and manifest. Run the calibrated RFC-0012 verifier outside the contestant process. Give a pinned local judge only the blinded evidence and rubric needed for its decision. Keep prompts, source, revealing citations, answers, transcripts, model traffic, judge rationale, captures and raw artifacts on the approved machines. Record the judge revision and retain missing verdicts. If a required model or independent judge is unavailable locally, its measure stays pending.
4. The custodian reconciles all registered slots and attempts on the verifier. Report successes, failures and missing observations against the registered denominator. A missing required observation leaves its aggregate pending. Local judging supplies a separately identified diagnostic and cannot substitute for the 1.0 panel.

### Review the exact export

Predeclare a projection containing only opaque IDs and named aggregate fields, such as registered count, counts by outcome and a defined cohort mean. Keep free text, task labels, citations, links, filenames, hashes of private material and per-attempt values out of that projection. An ID never resolves to a private file from the public side.

An authorized reviewer works inside custody. Recompute the aggregates from the sealed ledger, check the denominator and inspect each proposed field against the allowlist. Check small groups and compare prior releases for differences that would reveal one answer, task or attempt. Suppress an unsafe aggregate or withhold the export. Preserve the full ledger locally. Apply RFC-0018 to the exact staged bytes and inventory. Any finding, incomplete scan or changed bytes blocks handoff. Record the reviewer, decision, source and inventory digests, scanner receipt and destination privately. Recheck the digest at handoff. Only the owner's typed approval for that outward action authorizes release.

### Rotate the pool

Freeze the same draw for every participating system in a cohort. A linked infrastructure retry reuses its slot's draw. Before a new cohort, select a fresh held-out rotation with new IDs and seal its manifest. Preserve RFC-0035's task-version rule for prompt or starter changes and RFC-0026's per-pass question rotation where applicable. Keep old evidence locally for replay. If material is exposed, stop using the affected rotation, record what was exposed and when, mark the affected comparison compromised and withhold it from clean aggregates. Start a newly registered cohort on a fresh draw. Never replace a failed attempt with a fresh case.

## What ships it

1. Rehearse with synthetic tasks and a known answer on the build host under the label **build-host rehearsal, not owner-local**. Carry a selected ID from the sealed draw through delivery, local inference, checking, local judging and aggregate review. Keep all rehearsal outputs private. A rehearsal supplies procedure evidence only.
2. After the owner's typed authorization, repeat end to end within the approved owner-local boundary. Use RFC-0005 disposable containers, a separate verifier and calibrated positive and broken controls. Check that the agent cannot read a sibling or the key, and that a request for an external model is denied. Trace one registered failure and one linked retry through the ledger. Recover the selected inputs and verdict from the manifest and reproduce the aggregate independently.
3. Show that a revealing citation, a single-attempt disclosure and changed candidate bytes each block export. Stage one safe aggregate locally with opaque IDs and reconcile it to the ledger. Rehearse retirement after a simulated disclosure and show that the old ID still identifies the compromised evidence locally. Retain the access, route, review and rotation receipts. Shipping the custody protocol requires the owner-local trial. An actual outward transfer requires separate approval. Jailed results and their derivatives stay private and unofficial.

## Comparability note

No 1.0 number changes. Private diagnostics identify their pool rotation, task mix and grading protocol through the private manifest and cleared opaque IDs. Compare aggregates only within a matched draw, system policy, measure and grader revision. Report a new rotation separately. RFC-0033 requires a public attempt ledger for a ranked cohort. Keep this aggregate-only series outside that ranking and the frozen composite.

## Dissent

This scope was added after the council synthesis.

## Open questions

Which machines, roles, operators and window will the owner authorize? Which tasks have a calibrated grader and an eligible judge available entirely inside that boundary? The first custody trial records the approved scope and the aggregate fields that pass disclosure review.

## References

- [Arca decision brief and coverage review](../docs/decisions/2026-11-28-astra-brainstorm.md#proposed-rfc-scope) · [RFC-0035 hidden siblings](0035-hidden-siblings-and-contamination.md)
- [RFC-0002 immutable record](0002-run-record-v1.md) · [RFC-0005 sandbox](0005-run-sandbox.md) · [RFC-0012 verifier](0012-probe-framework.md) · [RFC-0018 publication scrub](0018-publication-privacy-scrub.md)
- [RFC-0024 owner authorization](0024-m5-pro-protocol.md) · [RFC-0033 public attempt ledger](0033-publication-rules.md)


## Clarifications at acceptance (2026-11-29)

Accepted by the lmark Lead under the owner's delegation (owner veto stands).

- **Owner gate.** Every use of the owner's machines (inspection, setup, the trial window) and every export waits
  for his typed word. Build-host rehearsals use synthetic tasks and are labelled not owner-local.
