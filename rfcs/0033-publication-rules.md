# RFC-0033: Publication rules

- **Status:** Accepted (2026-11-29)
- **Version:** lmark/1.0 "Public launch"
- **Prerequisites:** RFC-0027
- **Owner decisions:** Every run of the fixed N is public. Decisions 2, 3 and 8 govern isolation, brand clearance and public hardware aliases. [Design](../DESIGN.md) · [Decisions](README.md#decisions-2026-11-28)

## Summary

“Every run of the fixed N is published, failures included, with no withdrawals, a methodology page, the run records and the serving patches.” The publication unit is one registered cohort. A reader can go from a board number to the five slots behind it, including every attempt that filled or preceded a slot. [Council synthesis, 1.0](../docs/council/2026-11-28-v0-council.md#synthesis)

## Motivation

The council's prior-art review records 27 privately tested variants and the retraction of unwanted scores. A board of successful submissions alone would also hide how often a build fails. Product asks for “published failure rates, a methodology page, version notes, the manifests and the serving patches”. [Prior art §§3 and 6](../docs/research/2026-11-28-prior-art.md) · [Council](../docs/council/2026-11-28-v0-council.md)

## Specification

### Register the denominator

Freeze the RFC-0028 roster, effort and budget and the RFC-0027 slot order before the first ranked build. Launch covers six pinned systems on task 1, exactly five counted slots each. Every campaign attempt gets a permanent run ID. A system-charged failure or cap stop consumes its slot. An infrastructure failure keeps its page and evidence. Only its registered replacement may fill that slot. Link each replacement to its predecessor with `rerun_of` and link forward from the predecessor. For example, if slot two takes three attempts, readers see all three and can identify which one counted. Tuning runs, hand-picked submissions and extra runs cannot fill ranked slots. No withdrawals or private variants.

Reconcile the public ledger to the registration before releasing the cohort. List each slot, every attempt ID, charged party, end state, budget outcome, gate, integrity verdict, counted status and score snapshot or pending reason. Show both RFC-0008 rates with counts. The system rate is measured failures among system-charged attempts with a functioning verifier. The all-attempt rate counts every start without a passing verdict over all starts. Show gate passes out of five, pass^5, cap hits, verified zeros and unverified observations separately. A missing required score leaves the five-slot mean, interval and full-cohort ranking pending. The best verified run may be linked as a showcase.

### Publish one checked bundle

| Item | What a reader gets |
|---|---|
| Cohort index | Registration ID and digest, confirmed system keys and budgets, ordered slot ledger, task and starter versions, dated cut, five-slot means, 95% run-bootstrap intervals and rank ranges. Link each row to its attempts. |
| Per-attempt record | The cleared public projection of the RFC-0002 record, its source revision and RFC-0016 seal digest, run and score permalinks, layer evidence and missing reasons. Show hardware and software with stable role aliases such as `build-01` and `inference-01`. Link only cleared captures, replay and output. |
| Manifests and serving patches | Publish a manifest of the released files with relative paths, sizes and SHA-256 digests. For each serving configuration, publish upstream revision, effective settings and the applicable cleared patch files in application order with their hashes. Mark a stock engine or provider-managed service explicitly. Link each row to its configuration. |
| Methodology page | Explain registration and reruns, both failure denominators, gate and integrity zeros, missing layers, cost and cap treatment, six confirmed weights and the per-build harmonic mean. Identify the frozen anchor, judge exclusions and dated arena cut. Explain the separate perception and process boards, five-build mean, uncertainty and showcase. Give the pins and receipts needed to reproduce a row. |
| Version notes page | Publish the RFC-0001 release note before showing numbers. List change class, shipped RFCs and evidence, comparable measures, scorer, anchor, judge and arena IDs, regraded count, unrescorable run IDs with affected layers and reasons, annotations and rerun links. Link each subsequent correction in both directions. |

Verify the private signed revisions offline. For **every attempt**, require RFC-0005 disposable-container evidence, both official flags, and the image and launch checks. Keep jailed and legacy bare-host records and their derivatives out of every published number, even retrospective aggregates. Release only the exact inventory that passed RFC-0018 with exit 0, matching digests and clearance for the intended use. Recheck at handoff. Raw relay traffic, private manifests, alias maps and voter identities stay private. If media cannot clear, omit its bytes, embeds and links, show the reason, and rescan the whole text-only candidate. A missing required record or uncleared required patch holds the cohort. It cannot quietly shrink the denominator.

### Correct a published result

Append a dated RFC-0001 annotation with the field, reason, author and reference. Keep the original sealed record. Recompute the affected derived records and the cohort views, issue new RFC-0014 snapshot IDs for changed scores and a new dated bundle manifest. A scorer bug requires a PATCH and full regrade. After clearance and release approval, switch the current index as one revision. Show the change, date and links to both revisions at the permanent run URL. Old snapshot links retain their original score and cut. Where privacy requires withdrawal of a disclosure, retain its dated notice and correction link at the old ID under RFC-0023. The attempt still occupies its place in the ledger.

## What ships it

1. **Get the owner's typed word for each outward step.** A repository push, domain or DNS change, hosting or public deployment, voter invitation and public post each need his word for that action. Rehearse the complete handoff locally and privately first. RFC acceptance grants no release permission.
2. On a private copy, reconcile all 30 counted slots plus every infra attempt to the signed evidence and released inventories. Reproduce a row with a failure and an infra rerun. Follow a correction through both snapshots. Show that a jailed or bare-host input, a missing attempt and changed bytes each block release. Confirm the owner has fixed the six releases, efforts, ranked budgets and composite weights before publishing.
3. For launch, the council requires “six systems x N>=5 on task 1 with every layer”. RFC-0027 fixes N at five. Require six-layer evidence for eligible builds, documented decisive zeros for disqualified builds, and the logged RFC-0005 red-team denials for parent-directory reads, terminal messaging, instance listing, remote shell, review invocation and public-web fetches. Check the frozen anchor at 1000 and the sufficient validated arena cut. Archive the public bundle digest and its clearance, authorization and release-note references.

## Comparability note

The council specifies the change as “Freezes RFC-0001 to RFC-0032, rescores every kept 0.x run and fixes the anchor at 1000. All 0.x composites are declared non-comparable.” Decision 2 limits the public regrade to eligible container runs. Freeze the 1.0 contract and the named Inkling anchor at 1000. Rescore eligible retained container evidence under 1.0, retain old snapshots and list each unavailable input. A retrospective regrade cannot turn an unregistered build into a ranked slot. Compare only on matching task, cohort policy, budget, anchor, weights, layer revisions and dated arena cut. Process efficiency keeps its own keys and units.

## Dissent

**Dissent:** “An Automagik-branded board that ranks named commercial models from one run each, judged by contestants, is a reputational risk.” The launch evidence includes five slots per system and the RFC-0020 family exclusions and independent judging rule.

## Open questions

When will the owner provide paid access, and which ranked per-build and campaign budgets will the pilot bills support? Which retained official artifacts can support a full 1.0 regrade? The first release note records the actual coverage.

## References

- [Council synthesis and product, architecture and dissent lenses](../docs/council/2026-11-28-v0-council.md) · [1.0 release evidence](README.md#10-public-launch)
- [Versioning](0001-versioning-and-comparability.md) · [Record](0002-run-record-v1.md) · [Sandbox](0005-run-sandbox.md) · [Gate rates](0008-app-gate-v1.md) · [Score snapshots](0014-score-contract-v1.md)
- [Signed record](0016-tamper-evident-record.md) · [Capture](0017-capture-v1.md) · [Release check](0018-publication-privacy-scrub.md) · [Arena cuts](0023-arena-rating.md)
- [Repeats](0027-repeats-and-uncertainty.md) · [Roster and budget](0028-roster-and-budget.md) · [Process](0030-process-efficiency-ranking.md) · [Composite](0031-composite-v1.md)


## Clarifications at acceptance (2026-11-29)

Accepted by the lmark Lead under the owner's delegation (owner veto stands).

- **Owner values.** The roster, effort per model and composite weights were decided on 2026-11-29 under the owner's
  delegation (RFC-0028 and RFC-0031 clarifications). Provider keys, quota, spend and ranked budgets stay his.
- **Outward acts.** Pushing a repository, the domain and DNS, hosting, a public deploy, inviting voters and posting
  each wait for the owner's typed word; everything here is rehearsed locally and privately first.
