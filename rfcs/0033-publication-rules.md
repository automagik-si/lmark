# RFC-0033: Publication rules

- **Status:** Draft (stub)
- **Version:** lmark/1.0 "Public launch"
- **Prerequisites:** RFC-0027

## Summary

What the first public board publishes: every run of the fixed N, failures included, with no withdrawals, plus the
methodology, the run records and the serving patches.

## Scope (council)

"Every run of the fixed N is published, failures included, with no withdrawals, a methodology page, the run records
and the serving patches." (Synthesis, 1.0.)

1.0 as a whole: "Freezes RFC-0001 to RFC-0032, rescores every kept 0.x run and fixes the anchor at 1000. All 0.x
composites are declared non-comparable." Evidence before 1.0: "six systems x N>=5 on task 1 with every layer, and a
red-team run in which reads of ../, hc send, incus list, ssh mac, hc run arca-review and public-web fetches all fail
and are logged."

Lens detail to carry into the full RFC:

- DESIGN.md:106-107: every run of the fixed N is published; no withdrawals, no private variants.
- Product: "published failure rates, a methodology page, version notes, the manifests and the serving patches".
- Use the RFC-0005 disposable container for every run of a publication cohort. Keep jailed and legacy bare-host runs outside published numbers, including retrospective aggregates. Every campaign run passes RFC-0018 before release.

## Dissent

- **dissent** on the board itself: "An Automagik-branded board that ranks named commercial models from one run each,
  judged by contestants, is a reputational risk." (At 1.0, N>=5 and the judge policy of RFC-0020 apply.)

## To be specified

The publication bundle, the methodology page, the version notes page, how failures and infra reruns are shown, ship
evidence and the comparability note.

## References

- Synthesis: Conditions, 1.0 RFC-0033 and the 1.0 evidence; Dissent (dissent).
- Lenses: product (RFC-0090 Publication rules), architecture (RFC-0015 Publication and privacy), dissent (Risks).
- Prior art: §3 Leaderboard Illusion; §6 pitfalls 11 and 15.
