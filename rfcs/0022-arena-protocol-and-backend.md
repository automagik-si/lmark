# RFC-0022: Arena protocol and backend

- **Status:** Accepted (2026-11-29)
- **Version:** lmark/0.6 "Arena alpha"
- **Prerequisites:** RFC-0021, and at least 2 systems with gated runs
- **Decisions:** [1 (0.x scope), 2 (official runs), 3 (brand), 5 (eligible pool) and 8 (aliases)](README.md#decisions-2026-11-28).

## Summary

Two systems answer the same task. A person sees their outputs as A and B, spends time with each and chooses A, B, tie or both bad. lmark draws the pair, measures elapsed viewing time and stores the choice before offering a reveal. Invited, validated people supply the primary board.

## Motivation

"The server draws pairs and holds opaque tokens, revealing identity only after a vote is stored; viewing time is
checked on the server; invited, validated voters come first and are rated apart from public votes; passkey sign-in
through id.automagik.si; about 1 pair in 4 is a quality check; failing sessions purged; duplicates removed; rate
limits; vote counts per system published; an LGPD privacy page worded by the owner." (Synthesis, 0.6.)

Consensus rule: "Arena votes count from validated voters and enter any composite only past a minimum vote count."

The owner placed lmarkarena in v0. Task 1's local voting demo would expose the output-to-system mapping to anyone who inspects the client. A virtual authenticator can make many passkeys. LMArena WebDev retained 61,473 of 103,096 votes after deduplication. AA uses recruited voters and hidden consensus checks. With one system there is no comparison, and an open signup gives spam accounts a route into the pool. [Council, security and product lenses](../docs/council/2026-11-28-v0-council.md) · [Prior art §§1c–d, 3 and 5](../docs/research/2026-11-28-prior-art.md)

## Specification

### People and sessions

On loopback use local passkeys, a local identity provider and synthetic people or the owner. Keep this database and every rehearsal ballot private. Production begins with invitations only. The owner designates a validator who confirms a distinct person privately, records their consent to the current notice and binds a single-use invitation to one internal voter ID. Additional passkeys and credential recovery resolve to the same person. Record validation method, date, reviewer and pool version privately. Publish the eligibility criteria and aggregate counts. Open public-passkey voting only as a later, separately authorized tier. Keep its ballots and fit apart. Assign tier at issue and never promote old ballots when a person becomes validated.

The trusted shell starts passkey sign-in with a single-use challenge. Verify origin, relying-party ID, challenge, user verification and expiry at the trusted identity service. Bind its checked assertion to the arena session and rotate the session ID on login. Use a secure, HttpOnly, host-only session cookie, same-origin writes, origin checks and CSRF protection. No contestant code or output origin participates. A passkey proves control of a credential. Validation and a stable person key enforce the panel's one-person rule.

### Pair draw and public view

Freeze the batch roster, task version, eligible runs, voter pool, view, rules and closing time before collection. Use different systems with gate-passing runs of the same task version and common cleared starter. Exclude integrity-disqualified runs. Outside the private owner or synthetic rehearsal, require RFC-0021 publication eligibility on both sides, verified revisions and the qualified RFC-0019 voter view. When a side's media lacks clearance, show the brief and a cleared withholding reason. Remove media, links and embeds, rescan the text and leave the ballot pending. A screenshot, demo or owner preview cannot stand in for the measured recording.

Among eligible unordered system pairs the voter can still assess, draw from those with the fewest ordinary assignments in this batch, breaking ties at random. Within the pair choose an unseen unordered run pair with the fewest assignments, again breaking ties at random. Randomize A/B with a fresh fair coin. Reserve the draw transactionally. Record expired and skipped draws so coverage gaps are visible. Only the server can join the private run IDs, sides, check status and voter. Issue an unpredictable random handle (at least 128 bits), bound to the session, person, task, batch and expiry. Fresh side handles expose only the cleared blind assets. Keep the join out of URLs, client code, error messages, logs visible to voters and pre-vote responses.

### Server protocol

| Request from the trusted shell | Server action and response |
|---|---|
| `POST /pairs` | Require a current consented session and tier. Return its outstanding assignment or issue one. Return only the handle, A/B media handles, common task instructions, minimum view and expiry. If exhausted or withheld, return a reason without a ballot. |
| `POST /view` | Start, update or pause one side. Credit elapsed monotonic **server** time only between consecutive, in-order observations for the same visible, playing side in the focused shell. The shell combines its own focus and visibility with the selected lmark player’s playback status and sends an update every 5 seconds. Discard gaps over 10 seconds, duplicates, overlapping sides, hidden/paused time and any interval spanning a reconnect or server restart. Use a single-use continuation token per observation. |
| `POST /votes` | Accept one of `A`, `B`, `tie`, `both_bad` and the pair handle. Verify session, consent, tier, expiry, both server counters and unique person/pair. In one transaction store the vote or check result, spend the handle and issue a receipt. A retry of the identical committed request returns its receipt. A conflicting retry fails. Offer the voter a reveal only after commit. Record revealed runs and exclude them from that person’s future draws in the batch. A check gets the same receipt shape and timing, with no answer key. |
| `POST /sessions/close` | Finalize the quality decision and count each surviving ordinary vote once. Return a generic completion receipt. After 15 idle minutes or at batch close, apply the same decision. Keep a revoked or purged session out of every later cut. |

Require 30 credited seconds **on each side** for this live panel, following AA-3D. This is an elapsed-time lower bound. Allow replaying a short clip to accrue actual viewing time. Browser signals do not prove human attention. Reject client durations, parallel tabs earning time, replayed timing events and early submissions. A server fault returns an unavailable state and permits a fresh attempt. Task-1's offline probe still uses the fixture's minimum (20 seconds on the website), local storage and the viewer's own randomized sides under RFC-0013.

### Checks, duplicates and rate limits

Use a private pool of blind, cleared control pairs with a registered strong-consensus answer. Before use require unanimous independent agreement from three validated readers on the preferred side under the same view. A disagreement retires the control. Prepare the pool locally with synthetic readers first. In each block of four assignments, randomly place one control and three ordinary comparisons. If a person runs out of eligible pairs, allow a closing control before finalizing. Keep controls disjoint from ordinary pairs and exclude their reference readers from judging those controls. Randomize sides for checks. Retire exposed controls, and withhold the session if there is no unseen control available. Exclude control votes from counts and fits.

A session passes with at least one completed check, every completed check correct and no confirmed automation or tampering. Any wrong check purges **all** its ballots. Missing or skipped assigned checks leave the session ineligible at close. A missed network update only loses time. A wrong answer or confirmed abuse has a private reason and count. Hold suspected abuse for review. Keep unresolved sessions out of the board. Where a finalized session is invalidated later, recut the affected snapshot with a correction notice under RFC-0023.

Enforce one ordinary vote per person and canonical unordered run pair across sessions, devices, credentials and tiers in the batch. Enforce uniqueness at database commit, including simultaneous submissions and reversed sides. Purged votes remain ineligible, with a private dedupe entry through batch close. Use a first-party random device cookie as a secondary limit, with no fingerprint or raw IP in the vote store. Allow one outstanding pair per person, expiring after 15 minutes. Cap issuance at 30 fresh assignments per rolling hour per person, credential and device. Apply the same cap to checks and abandoned draws. Use a retry-after response and give shared-device cases a private review path. Report aggregate issuance, QC pass rate (passed / completed checks), session purges, repeats, time rejects, limits and counted votes per system and tier. Never use rate-limit hits alone as proof of a second person.

### Privacy and retirement

Before enrollment, show the owner-worded LGPD notice and collect affirmative consent with its version. The owner names the controller and contact, data and purposes, recipients, retention, access, correction, withdrawal and deletion route. The security lens identifies credential IDs, phone numbers if Omni is used, IP addresses and vote histories as personal data. For alpha, use an opaque identity-provider subject. Keep identity/contact and voting records in separate restricted stores. Collect no phone number, raw IP, biometric data or free-text voter profile in the arena. Configure proxy and application logs accordingly. Never publish credential, voter, device or session identifiers or individual voting histories.

Use batch-scoped person keys linked privately for validation, deduplication and withdrawal. Keep linkable ballots, abuse records and validation links until 30 days after the batch closes for challenges, then erase them, including backups by the same deadline. Retire device counters after the rolling hour. Remove the device cookie and invalidate the batch session at close. Expire local consent and enrollment links at the same retention deadline. A voter can withdraw sooner through the trusted shell or controller. Revoke access, remove their linked data and votes and recompute affected aggregates while linkage exists. Carry deletions through restore procedures. Retain only approved non-identifying comparison totals, rule versions and snapshot receipts after erasure. Document what remains reproducible from those totals. Review small-cell disclosure before release. Keep the primary public view at system level if finer cells could identify people.

## What ships it

1. **Private rehearsal.** On loopback use local passkeys, synthetic people and two gated systems. Until containers exist, any real builds and owner votes stay **jailed, unofficial**. Exercise all four outcomes, both orders, minimum time on each side, hidden tab, skipped check, failed session, double submit, reversed pair, recovered credential, lost response, rate limit, consent withdrawal and retention expiry. Confirm the public and validated fits have disjoint inputs. Inspect pre-vote payloads and verify the reveal follows the durable commit. Retain private receipts and reconcile both board counts.
2. **Official rehearsal.** Repeat on verified container-official inputs with RFC-0018 exact-byte clearance and RFC-0019 leakage evidence for the actual voter view. Demonstrate refusal of a jailed source, an unauthorized recipient, uncleared media and a missing check. A loopback demonstration cannot establish provider readiness or voter recruitment.
3. **Publish the LGPD page**, **connect the real sign-in provider**, **expose the backend**, **invite people**, **validate real voters** (including control readers), **open validated voting**, and later **open public voting** are named outward steps. Each requires the owner's typed word for that step. RFC-0021 gates the domain, DNS, certificates and deployment. The owner supplies the privacy wording before the page goes live. The approved notice, provider verification and eligible evidence precede enrollment and collection. Publish rule versions, pool criteria and counts only under the corresponding release authorization.

## Comparability note

"A change in the voter pool or vote rules starts a new arena rating." Version eligibility, validation, pairing, checks, timing, view, dedupe and limits. Publish the separate pool counts and frozen cut. A protocol change that affects ballots starts a new series. 0.6 adds this standalone human ranking and retains `score/0.3`.

## Dissent

- **delivery** makes the arena the first public release: "Public v0 is the first release that has the arena (0.5)."
- **product** places it at 0.8 ("lmark 0.8 'Arena alpha'") and reads it as a ranking only (see RFC-0023).
- **security** wants it before any public vote: "Spec 0.5, RFC-005 Arena server and voter trust (the arena is in v0,
  so this must ship before any public vote)."
- **architecture** placed it at 0.5; **dissent** at 0.6, "hosted on a minimal lmark-owned viewer, never a
  contestant's output; validated votes count and public votes are shown apart".

## Open questions

The council's identity-service evidence was a “test address only” note. Can the designated provider complete the authorized passkey flow, and can distinct validated voters and enough independent control readers be recruited without spam? Which wording and retention schedule will the owner approve? Rehearse with local credentials and synthetic consent until those steps clear.

## References

- [Owner decisions](../DESIGN.md#decided-by-the-owner-2026-11-28) · [Council synthesis and five lenses](../docs/council/2026-11-28-v0-council.md) · [Prior art §§1c–d, 3, 5 and 6](../docs/research/2026-11-28-prior-art.md)
- [Fixture arena and task probes](0013-task-01-probes-v1.md) · [Privacy scrub](0018-publication-privacy-scrub.md) · [Voter blinding](0019-blinding.md) · [Bootstrap site](0021-bootstrap-site-and-untrusted-output-serving.md) · [Rating and sufficiency](0023-arena-rating.md)

## Clarifications at acceptance (2026-11-29)

Accepted by the lmark Lead under the owner's delegation (owner veto stands).

- **Outward steps.** Domain, DNS, any deployed or externally reachable site or backend, identity providers, the
  privacy notice going live, and recruiting or validating voters each wait for the owner's typed word. Until then
  everything runs on loopback with synthetic or owner-only votes, private and unofficial.
- **Media is the critical path.** The voter view uses cleared recordings, and RFC-0018 media clearance does not exist
  yet (no OCR on the host). Until it does, ballots stay pending; local rehearsals may use synthetic recordings only.
  The alpha quality rule (one wrong control purges the session) is a pilot value, revised only by an RFC change.
