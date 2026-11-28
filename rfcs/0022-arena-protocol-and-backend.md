# RFC-0022: Arena protocol and backend

- **Status:** Draft (stub)
- **Version:** lmark/0.6 "Arena alpha"
- **Prerequisites:** RFC-0021, and at least 2 systems with gated runs

## Summary

lmarkarena, which the owner put in v0: people compare two outputs of the same task blind. The server, not the
browser, holds the pairing, checks viewing time and reveals identity only after the vote is stored.

## Scope (council)

"The server draws pairs and holds opaque tokens, revealing identity only after a vote is stored; viewing time is
checked on the server; invited, validated voters come first and are rated apart from public votes; passkey sign-in
through id.automagik.si; about 1 pair in 4 is a quality check; failing sessions purged; duplicates removed; rate
limits; vote counts per system published; an LGPD privacy page worded by the owner." (Synthesis, 0.6.)

Consensus rule: "Arena votes count from validated voters and enter any composite only past a minimum vote count."

Lens detail to carry into the full RFC:

- The owner's decision "lmarkarena is in v0" is fixed. Decision 1 places the 0.6 arena inside the 0.x series.
- Security: PROMPT.md:45-48 has the contestant's static site run voting against a local store, so the
  output-to-system mapping would ship to the browser. Passkeys are cheap to make (a Playwright virtual
  authenticator). AA counts only validated voters; LMArena WebDev lost 40% of its votes to deduplication.
- Security: passkey credential ids, phone numbers if voting goes through Omni, IP addresses and vote histories are
  personal data under Brazil's LGPD.
- Unverified: whether `id.automagik.si` is live enough for arena sign-in (a 2026-11-12 note says "test address
  only"), and how to recruit and validate voters without spam.
- Product: with one system there are no pairs; a public site attracts spam.

## Dissent

- **delivery** makes the arena the first public release: "Public v0 is the first release that has the arena (0.5)."
- **product** places it at 0.8 ("lmark 0.8 'Arena alpha'") and reads it as a ranking only (see RFC-0023).
- **security** wants it before any public vote: "Spec 0.5, RFC-005 Arena server and voter trust (the arena is in v0,
  so this must ship before any public vote)."
- **architecture** placed it at 0.5; **dissent** at 0.6, "hosted on a minimal lmark-owned viewer, never a
  contestant's output; validated votes count and public votes are shown apart".

## Owner words this RFC needs (not among the eight)

The LGPD privacy page is "worded by the owner".

## To be specified

The API, the pairing algorithm, the token scheme, viewing-time checks, voter tiers and validation, quality-check
pairs, purge and dedupe rules, rate limits, data retention, ship evidence and the comparability note.

## References

- Synthesis: Consensus rules; Conditions, 0.6 RFC-0022; Conflict resolution 6; Evidence gaps (voters,
  id.automagik.si).
- Lenses: security (RFC-005 Arena server and voter trust), architecture (RFC-0017 lmarkarena), delivery (RFC-017
  Arena protocol), product (RFC-0070, RFC-0071), dissent (RFC-0010, RFC-0011).
- Prior art: §1c AA-3D judging and quality control; §1d image and video arenas; §3 LMArena WebDev, Design Arena;
  §5 row 14; §6 pitfall 12.
