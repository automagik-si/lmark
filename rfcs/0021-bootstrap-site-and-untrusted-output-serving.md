# RFC-0021: Bootstrap site and untrusted-output serving

- **Status:** Accepted (2026-11-29)
- **Version:** lmark/0.6 "Arena alpha"
- **Prerequisites:** RFC-0018
- **Decisions:** [2 (official runs), 3 (brand) and 8 (public aliases)](README.md#decisions-2026-11-28). The owner fixed the public site in [DESIGN.md](../DESIGN.md#decided-by-the-owner-2026-11-28).

## Summary

lmark owns the page that asks for a vote. It can compare two viewers before either has won. Contestant output appears only inside an isolated frame served from a separate registrable domain. The first rehearsal runs entirely on loopback.

## Motivation

"A minimal lmark-owned page hosts the arena; contestant outputs live on their own registrable domain in sandboxed
iframes (no allow-same-origin) with a strict CSP, never under *.automagik.si." (Synthesis, 0.6.)

Architecture identified the circular dependency: "the arena is a task-1 deliverable, and the winning viewer becomes the site that hosts the arena." Security traced the trust boundary to the shared Automagik passkey relying-party ID: "nothing we do not control should live under automagik.si". [Council, synthesis item (j) and security lens](../docs/council/2026-11-28-v0-council.md)

## Specification

**Entry page.** The lmark-owned shell provides the task brief, accessible A/B controls, viewing status, four vote choices, receipt and permitted reveal, links to the dated boards, methodology and privacy notice. Only lmark code handles credentials, consent, timing and ballots. Either side can be reached and left with the keyboard. A missing side gets a reason and disables voting. A contestant's local-store arena remains a task-1 fixture. Later adoption requires RFC-0034 review and compatibility with RFC-0004's `lmark-result/1`. The trust boundary applies after adoption too.

**Origins.** Keep the shell and ballot service under lmark control. Serve all output bytes on a dedicated registrable domain outside the Automagik domain and the passkey relying party. Reserve it exclusively for untrusted content. Never use a sibling of the shell for an output. On loopback, use separate local site names in distinct site namespaces, an isolated browser profile and a local trust store. Match the production origin boundaries without external DNS, tunnels or accounts.

**Static delivery.** Build inside the RFC-0005 sandbox. Serve a read-only export with lmark's static server. Contestant install, build and serve commands never run on the serving host or the reference machine. Start from RFC-0016 verified bytes for the gated public-fixture build. Create the RFC-0019 voter projection, strip identifying names and bind the exact files to the private receipt. Blind side URLs use fresh opaque handles. The server allows read-only access to the named side's inventoried paths, exact types and cleared digests. Reject missing or changed bytes, symlinks, paths outside the inventory, directory listings and redirects. Exclude source maps, private previews, hidden fixtures and session exports. Set `nosniff`, `no-referrer` and private, no-store caching. The output service uses no cookies, credentials or cross-origin access to the ballot service.

**Browser policy.** Embed with `<iframe sandbox="allow-scripts" referrerpolicy="no-referrer">` and enforce the same sandbox directive in the output document's response headers, including on direct loads. Omit `allow-same-origin`, forms, popups, downloads and top navigation. Limit the shell's `frame-src` to the exact configured output origin. Limit the output's `frame-ancestors` to the trusted shell. Disable passkeys, camera, microphone and location in the frame. Only the trusted shell writes to the voting service. For playback status it binds a fresh private message channel to each lmark player frame and closes it on navigation. Contestant frames receive no channel. A player event can pause or resume observation. Only the server credits elapsed time.

Start the output CSP with `default-src 'none'; base-uri 'none'; form-action 'none'; connect-src 'none'; object-src 'none'; frame-src 'none'; worker-src 'none'`. Allow only the inventoried resources the view needs. Pin permitted scripts and styles by hash and allow images, fonts and media only from their exact output source. For 0.6 ballots, lmark renders the two cleared measured-pass recordings in its own static player on the output origin. Only lmark player code executes in a ballot frame. Send the video with a content type the pinned browser plays in that frame and test playback under the opaque-origin sandbox. No external links, third-party code, dynamic imports, eval, broad URL schemes or arbitrary navigation. An interactive export requires its own clearance and blinding qualification before use. If a view requires relaxing isolation, withhold it.

**Publication.** Check RFC-0005 official status and image/launch receipts, RFC-0016 seal, RFC-0018 exit 0, matching inventory at handoff, common cleared brand subset and RFC-0019 leakage qualification for the presented view. Use stable hardware-role aliases on cleared records and keep the mapping private. Show the RFC-0017 measured pass with public fixtures. Keep RFC-0047 demos, explorers and build histories distinct. RFC-0018 records that OCR is unavailable. Clearance needs the pinned offline decoder and OCR, metadata checks, local review of every distinct frame and brand clearance for the actual use. If either recording lacks clearance, show the task brief, cleared explanatory text and a withholding reason, with no thumbnails, embedded copies, alternate links or ballot. A text-only candidate has its own scan receipt. Before containers exist, use only private, **jailed, unofficial** runs and synthetic or owner votes on loopback. Their derivatives stay private.

## What ships it

1. **Loopback rehearsal.** Open the shell and both frames on independent local sites. Inspect headers, frame permissions, pre-vote requests and source. Verify static-only reads, exact-byte release, keyboard access, refused cross-site reads, blocked unauthorized loads, a direct frame-URL load under sandbox and refusal of a changed asset. A withheld side shows its reason and offers no vote. Keep the inventories and browser observations privately.
2. **Official release candidate.** Repeat with two eligible container builds, signed evidence, actual clearance and the qualified voter view. Verify that a clean jailed record and a stale receipt both fail publication. A local rehearsal alone cannot ship a public site.
3. **Domain registration**, **DNS and certificates**, **site deployment**, and **output publication** are distinct ship steps. Each waits for the owner's typed word covering that action, destination and release. Record the authorization before reserving a domain, contacting an issuer, changing DNS, deploying or serving any public candidate. Release only the authorized, rechecked bytes. RFC-0022 separately gates the backend and real voters.

## Comparability note

0.6 adds a presentation surface. `score/0.3`, its probes and its anchor carry forward. Record the view and policy versions with each arena snapshot. A change in what voters see starts a new arena series under RFC-0022 and RFC-0023.

## Dissent

- **architecture** wanted the bootstrap site two versions earlier: "0.4, blind judge and first public site ...
  RFC-0016 Bootstrap site: lmark.automagik.si serves a minimal lmark-made page until a task-1 output is adopted, with
  an adoption rule and a schema-compatibility contract for the adopted viewer". The synthesis lists "a bootstrap
  lmark-made site in 0.4 before the arena" as architecture's dissent.
- **product** leaves hosting to the owner: "Hosting is an owner decision: a minimal page made by the team, or the
  leading viewer."
- **dissent**: "hosted on a minimal lmark-owned viewer, never a contestant's output".

## Open questions

Which independent output domain will the owner authorize? Which container recordings can clear frame review and the voter-view leakage check? Until those ship steps have evidence, the operator can rehearse locally.

## References

- [Council, 0.6 synthesis and architecture, security, product and dissent lenses](../docs/council/2026-11-28-v0-council.md) · [Arca coverage review](../docs/decisions/2026-11-28-astra-brainstorm.md)
- [Starter schema](0004-task-01-starter-kit-v1.md) · [Sandbox](0005-run-sandbox.md) · [Private owner preview](0007-owner-preview.md) · [Signed record](0016-tamper-evident-record.md)
- [Capture](0017-capture-v1.md) · [Release clearance](0018-publication-privacy-scrub.md) · [Blind voter view](0019-blinding.md) · [Viewer adoption](0034-public-site-adoption.md) · [Measured pass and explorer](0047-demo-explorer-and-first-working-build.md)

## Clarifications at acceptance (2026-11-29)

Accepted by the lmark Lead under the owner's delegation (owner veto stands).

- **Outward steps.** Domain, DNS, any deployed or externally reachable site or backend, identity providers, the
  privacy notice going live, and recruiting or validating voters each wait for the owner's typed word. Until then
  everything runs on loopback with synthetic or owner-only votes, private and unofficial.
