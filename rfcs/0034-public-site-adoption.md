# RFC-0034: Public-site adoption

- **Status:** Accepted (2026-11-29)
- **Version:** lmark/1.0 "Public launch"
- **Prerequisites:** RFC-0021, RFC-0031
- **Owner decisions:** Task 1 is the viewer for the owner-designated public site in the Automagik brand family. The owner personally reviews and signs off the winning viewer. [Design](../DESIGN.md) · [Arca decisions](README.md#decisions-2026-11-28)

## Summary

“Before the winning viewer goes public, a human reviews its code, dependencies, CSP and brand fidelity; it carries no contestant sign-in or arena logic, shows no bias toward its own family, and is correct on the real result set.” The owner reviews the exact release proposed for adoption. [Council synthesis, 1.0](../docs/council/2026-11-28-v0-council.md#synthesis)

## Motivation

The council found a circular dependency. A vote helps select the winning viewer, yet the winner would host the vote. The lmark-owned bootstrap site can publish results and run the arena before any winner is adopted. Architecture also identified the cost of coupling the site to one schema as results evolve. Both boundaries have to survive a change of winner. [Council, synthesis item (j) and architecture lens](../docs/council/2026-11-28-v0-council.md)

## Specification

### Nominate a verifiable build

Record the winning task-1 run ID, original signed revision, score snapshot, cohort manifest and dated validated arena cut supporting its selection by score and arena. Publish the selection rule with the cohort methodology before inspecting results. If the rule yields a tie or the required evidence is pending, keep serving the current site until there is a selection under that rule. The site choice cannot change a system's five-slot rank.

Rebuild from the verified source and lock in the RFC-0005 disposable container. Make a reviewable lmark-owned static release. List each integration change from the scored output, including removal of the local vote store and replacement of fixture data and routes. Keep the scored artifact intact. Only reviewed, pinned bytes may become part of the lmark-owned site. Every contestant output opened from a result, even the original winner, remains on the independent output domain under RFC-0021's sandbox and CSP.

### Read the public schema

The viewer must still build against RFC-0004's pinned `lmark-result/1` fixtures and the replacement set without reinstalling. Validate each input against its declared schema and digest before building. Follow result IDs and relative artifact paths from the data. Honor required fields, types, supported optional values and absent media. Reject unknown or incompatible schema revisions explicitly and retain the last compatible site. Never fall back to bundled fixtures.

The checked-in starter schema fixes `spec` at `lmark/0.1`, closes the top-level object and admits only `scored` and `gate_failed`. A 1.0 record or an infra attempt cannot truthfully pass it as written. Before adoption, require a versioned public schema that represents the real records, plus an explicit reader for that version. Keep the original fixture reader and test both against their pinned schemas. Map only released fields into the view and preserve run identity, actual spec, status, null reasons and score snapshot links. The public data feed supplies the RFC-0033 ledger, official provenance and checked media inventory. Never relabel a 1.0 score as 0.1 or pad a missing layer to fit the schema.

For any change, document which schema revisions a viewer reads and replay archived results for each supported revision. A change to the schema supplied to contestants creates a new task version under RFC-0004. A future unsupported revision waits for a reviewed reader before promotion. Store the compatibility table, schema digests and reader revision with the release. [Pinned starter schema](../tasks/01-viewer/starter/fixtures/schema.json)

### Owner review checklist

| Check | Evidence the owner signs |
|---|---|
| Code and dependencies | Review the source and integration diff, lockfile, dependency origins, install scripts, licenses and RFC-0029 offline rebuild receipt. Match the release manifest to the reviewed build. Inspect built assets for external requests, embedded credentials, fixture fallbacks and unreviewed executable content. Serve a static export. |
| CSP and origin boundaries | Check the actual response headers and network observations on private origins matching the production layout. Allow only reviewed local scripts and assets. Verify the independent output origin, exact frame allowlist, opaque sandbox without same-origin privileges, and direct-load protections of RFC-0021. No contestant frame receives credentials or ballot access. |
| Brand | Compare both desktop and phone screens with the pinned cleared brand manifest. Review logos, type, colour and attribution as rendered. Confirm clearance of the actual files and images for public use. |
| Sign-in and arena | Follow every sign-in, vote and results link. Only lmark-owned routes handle identity, consent, pairing, timing, ballot writes and reveal. Remove the contestant's mock arena, sign-in handlers and local ballots from the adopted export. Use dated public arena aggregates. |
| Family bias | Inspect filters, defaults, sort keys, labels, highlighting, eligibility and missing-data handling. In a private copy swap the winner's family labels with a rival's, preserving numbers and IDs. With the same unfiltered inputs, counts, ranks, charts, links and emphasis must follow the evidence. A family filter must return exactly its relabelled members. Give exact ties the same treatment and keep every tied ID visible. |
| Real results and fixtures | Require the RFC-0046 seven-surface receipt on the actual published records before review. Reconcile every rendered run, score revision, frontier, gate failure and rerun to the released manifest. Inspect HTML, search, cached assets, media and empty states. A real release contains zero synthetic result rows, placeholder captures or substitute fixtures. Absent data gets the recorded reason. |
| Release and restore | Verify RFC-0018 clearance against the final bytes. Rehearse an atomic switch and restore using the previous approved release or bootstrap site. Open an old run URL, exact score snapshot, methodology, sign-in and arena route through both switches. |

The owner records approval or rejection against the source, integration diff, lockfile, viewer build, schema and data manifest digests, CSP, RFC-0046 receipt and review date. An unresolved checklist item holds adoption. A changed candidate goes back to review with its diff and fresh receipts.

### Replace a winner

Prepare a newer winner beside the current release. Repeat nomination, schema checks, public-record verification and owner review. Stage the same canonical run and snapshot routes in both versions. Switch the current viewer only after approval for that deployment. On regression, restore the previous compatible reviewed viewer or the bootstrap site under the owner's deployment authorization. Record which revision was active and why it changed. The ledger, snapshots, ballots and lmark-owned routes keep their identities through both switches.

## What ships it

1. **Get the owner's typed word for each outward step.** A repository push, domain or DNS change, hosting or public deployment, voter invitation and public post each need his word for that action. Rehearse nomination, review, replacement and rollback privately on local origins. The owner's review signature binds a candidate. Deployment needs authorization for that action.
2. On private copies, pass the pinned fixture and replacement sets, reject an unsupported schema, and expose a family-favouring sort, a fixture fallback and a missing real run. Run RFC-0046 again on the published RFC-0033 cohort. Archive the results, final inventory, headers, origin checks and rollback receipt.
3. Present the evidence to the owner with the real winner and both revision links. Retain his signed decision and typed deployment authorization. After an authorized switch, verify canonical links and the trusted arena and sign-in paths against the approved release.

## Comparability note

Changing the site changes presentation. The permanent run, original scored artifact, score snapshot and dated arena cut remain separately addressable. 1.0 freezes the scoring contract and the anchor at 1000. All 0.x composites are non-comparable. A 1.0 publication requires owner-confirmed weights, roster, efforts and budgets. Document schema or task changes under RFC-0001 and RFC-0004.

## Dissent

- **Dissent:** “Putting the winning viewer live at [the public lmark site] lets later systems copy it.” The contamination policy belongs to RFC-0035. [Council dissent](../docs/council/2026-11-28-v0-council.md#synthesis)
- **Product:** “The owner reviews the winning viewer's code, brand and security before it goes public.”
- **Security:** “nothing we do not control should live under [the Automagik domain]”. The lmark-owned shell and the independent output domain enforce this boundary. [Bootstrap serving](0021-bootstrap-site-and-untrusted-output-serving.md)

## Open questions

Which versioned production schema and reader will support the first complete public cohort? Which viewer digest will the owner approve after the real-record and rollback checks? The bootstrap site remains available while these are open.

## References

- [Design and owner decisions](../DESIGN.md) · [Council, architecture, delivery, product, security and dissent](../docs/council/2026-11-28-v0-council.md)
- [Starter schema contract](0004-task-01-starter-kit-v1.md) · [Signed record](0016-tamper-evident-record.md) · [Release clearance](0018-publication-privacy-scrub.md) · [Supply chain](0029-supply-chain.md)
- [Untrusted serving](0021-bootstrap-site-and-untrusted-output-serving.md) · [Arena backend](0022-arena-protocol-and-backend.md) · [Ratings](0023-arena-rating.md)
- [Composite](0031-composite-v1.md) · [Publication](0033-publication-rules.md) · [Viewer checks](0046-viewer-pages-and-result-links.md) · [Contamination dissent](0035-hidden-siblings-and-contamination.md)


## Clarifications at acceptance (2026-11-29)

Accepted by the lmark Lead under the owner's delegation (owner veto stands).

- **Owner values.** The roster, effort per model and composite weights were decided on 2026-11-29 under the owner's
  delegation (RFC-0028 and RFC-0031 clarifications). Provider keys, quota, spend and ranked budgets stay his.
- **Outward acts.** Pushing a repository, the domain and DNS, hosting, a public deploy, inviting voters and posting
  each wait for the owner's typed word; everything here is rehearsed locally and privately first.
- **Schema.** The versioned production reader and schema for real cohorts (infra attempts included) are built
  before adoption; the contestant fixture schema `lmark-result/1` only changes with a new task version.
