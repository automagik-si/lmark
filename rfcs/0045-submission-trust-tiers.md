# RFC-0045: Submission trust tiers

- **Status:** Accepted (2026-11-29)
- **Version:** lmark/3.0
- **Prerequisites:** RFC-0015, RFC-0016, RFC-0018, RFC-0027, RFC-0033
- **Decisions:** Outside intake waits for the owner's typed word. Decisions 2, 3, 6 and 8 govern container provenance, cleared material, spend and hardware-role aliases. [Decision register](README.md#decisions-2026-11-28)

## Summary

Intake is closed. After the owner explicitly opens it, a signed submission with a complete trajectory can receive a community entry. To earn a verified row, lmark must reproduce the system independently on its own hardware. The verified row reports lmark's measured results. The community board has its own records and no influence on rankings.

## Motivation

“Submission trust tiers (verified vs community boards).” Security wrote, “If outside or community submissions are ever accepted, as ARC does with its 'Community' board: signed bundles, mandatory trajectories, reproduction by lmark on its own hardware before a submission is ranked, and a separate unverified board.” ARC-AGI-3 distinguishes “Official” (no harness) from “Community” (unverified). lmark already ranks pinned systems, including the harness. Its distinction here is who ran and verified the cohort. A signature identifies the source of a claim. A fresh reproduction establishes what performance lmark can verify. [Council synthesis, security and delivery](../docs/council/2026-11-28-v0-council.md) · [Prior art §3](../docs/research/2026-11-28-prior-art.md)

## Specification

### Open intake only on the owner's word

Record the owner's typed authorization for the intake route, eligible public tasks, permitted material, operator and scope before soliciting or accepting any outside bundle. Drafting, acceptance and a private rehearsal confer no permission to open intake. The owner separately authorizes any publication, provider access and spend. Keep private RFC-0049 tasks, seeds and raw evidence entirely in owner-local custody.

| State | Evidence and disposition |
|---|---|
| Closed | No upload, invitation, external intake or board entry. Rehearse privately with lmark-authored fixtures. |
| Received privately, after authorization | Assign a submission ID and immutable revision. Verify the bundle and the submitter's permission to retain and disclose the proposed projection. Hold unverifiable identity or incomplete evidence privately with a reason. |
| Community · unverified | The signature, manifest and mandatory trajectory pass intake checks. After release clearance, list the ID, claimed system pins, task revision and reproduction status chronologically on a separate community page. The listing vouches for receipt only. Keep claimed scores private. |
| Verified · reproduced by lmark | A preregistered lmark campaign reproduces the declared configuration and meets the official evidence and release gates below. Create a distinct verified row keyed to lmark's runs, linked back to the submission revision. |

### Check the bundle

Require the task/version and starter hash, system key, model and provider pins, effective effort and profile, harness, toolchain, serving configuration and patches, build instructions, budgets, attempt list, measurements, final artifact manifest and a **mandatory trajectory for every claimed attempt**, including failed ones. Require an RFC-0016-compatible ordered event chain, model request and response receipts with answering identities, snapshot history, start/end markers, coverage and drop counts. Bind the run IDs, file lengths and hashes, chain head and manifest digest to the submitter's signed seal. Supply only material authorized for private verification. Keep raw trajectories private.

Verify the signature offline against a submitter key enrolled through the authorized intake channel independently of the bundle. Verify file containment, sizes and digests, event order, chain closure, full capture, counts and attribution. Retain the submitter identity and key privately. Distinguish an unknown signer, altered file and authentic but incomplete capture. Each prevents listing or promotion. Apply RFC-0015 provenance checks where possible and record what the submitter controlled. Retain unresolved or rejected revisions privately. A corrected submission gets a new revision and a link to its predecessor. A submitter signature never becomes an lmark seal.

### Reproduce and publish

1. Check that lmark can obtain the declared inputs, pinned model and serving stack and that the task is eligible for a public cohort. Keep bundles as untrusted data. Use lmark's own starter, trusted harness, reviewed dependencies, gates, verifiers and independent signing key. Keep submitter scripts and secrets off the verifier. An unavailable model, unapproved harness, missing source or unmatched pin leaves reproduction pending with its reason.
2. Register the system under RFC-0028 and a comparable cohort under RFC-0027 before any fresh build. Reproduce on lmark-controlled build and verification hardware in RFC-0005 disposable containers. A local serving claim requires the pinned local serving configuration. A permitted hosted row requires the exact provider-returned ID and owner-approved access and budget. RFC-0024 still limits reference-machine use to authorized replay. Perform five new counted builds per task. A replay of the submitted output or a single successful rebuild cannot fill the cohort.
3. Independently capture and sign every lmark trajectory under RFC-0016. Apply RFC-0015 to lmark's external observations, retain review of soft flags and count confirmed hard findings and system-charged gate failures as zeros. Keep attempts, infra rerun links, missing observations, budgets and cuts under the ordinary rules. A fully observed failure is a valid reproduction outcome. Missing required evidence leaves the rank pending. Registration commits lmark to accounting for the whole cohort, including when it scores below the submitted claim.
4. For a comparable entry, show only the newly measured five-slot mean, exact interval and provenance under the verified board's own comparison contract. Reproduction means running the same declared system and task under that contract. Stochastic builds need no agreement threshold with an outside claimed score. A configuration mismatch must be disclosed and cannot verify that claim. A comparison against another row requires matched cohort keys and registration under the same roster policy.
5. Before publication reconcile the RFC-0033 ledger, verify both official flags and image and launch receipts on every attempt, scrub the exact release under RFC-0018 and obtain the owner's typed release approval. Use stable hardware-role aliases. Keep jailed runs and all their derivatives private and unofficial. Keep the community list, data exports and filters distinct. Community IDs cannot join verified calculations, the main roster, the arena, composites, progress calibration or rank ranges. A verified result gets a new lmark ID. Corrections preserve both histories and follow RFC-0033.

## What ships it

Privately exercise closed intake, an authorized-intake fixture, a complete community bundle, an untrusted signer, altered bytes, missing trajectory and mismatched model. From a signed internal submission fixture, reproduce a full registered campaign on lmark hardware in official disposable containers. Independently follow both signatures, all five lmark slots, a failure and an infra retry to the verified projection. Demonstrate that the community ID never contributes to a rank or downloadable ranking dataset, and that a failed build remains reachable from the verified row. Record the two distinct board inventories and their privacy checks. This tests the protocol with local fixtures. Opening actual intake and releasing either board each require the owner's typed word.

## Comparability note

A tier describes provenance. The scoring and cohort rules retain their versioned meanings. Compare reproduced rows only under matched official contracts and use only lmark's independent observations. Preserve submission revisions and verified run snapshots under distinct IDs. Community claims provide no historical comparison or calibration link.

## Dissent

- **security** placed it at 2.0 ("Version 2.0, RFC-012 Submission trust tiers"). The synthesis puts it at 3.0.

## Open questions

Will the owner open intake, for which public tasks, and authorize a release? Which submitted configurations can lmark reproduce within the permitted hardware, model access and budget? Record unsupported configurations as such.

## References

- [Council synthesis, security RFC-012 and delivery RFC-036](../docs/council/2026-11-28-v0-council.md) · [ARC-AGI-3 boards](../docs/research/2026-11-28-prior-art.md)
- [Integrity](0015-integrity-scan-v1.md) · [Signed trajectory](0016-tamper-evident-record.md) · [Privacy scrub](0018-publication-privacy-scrub.md) · [Five slots](0027-repeats-and-uncertainty.md) · [Roster and budget](0028-roster-and-budget.md) · [Publication rules](0033-publication-rules.md) · [Owner-local pool](0049-owner-local-held-out-task-pool.md)

## Clarifications at acceptance (2026-11-29)

Accepted by the lmark Lead under the owner's delegation (owner veto stands). Official evidence waits for RFC-0005
containers; jailed results stay private. Every threshold and scale value here is an uncalibrated pilot value.

- **Intake stays closed.** Opening submission intake, soliciting submissions and releasing either board each need the owner's typed word.
