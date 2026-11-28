# RFC-0023: Arena rating

- **Status:** Draft (stub)
- **Version:** lmark/0.6 "Arena alpha"
- **Prerequisites:** RFC-0022
- **Decision:** [5 · Standalone rating and composite eligibility](README.md#decisions-2026-11-28)

## Summary

The human-perception ranking from arena votes: the same Bradley-Terry convention as the task-1 methodology,
published on its own from the first vote, with dated snapshots.

## Scope (council)

"The same Bradley-Terry convention as RFC-0004, intervals, a rank range, dated snapshot ids. It is published as a
separate human-perception ranking from the first vote and enters any composite only past a vote minimum (Design
Arena hides systems under 50 comparisons and marks them preliminary under about 200) and owner decision 5."
(Synthesis, 0.6.)

Lens detail to carry into the full RFC:

- Publish the standalone human-perception board from the first validated votes. Before collecting a scoring batch, publish its eligible voter pool, connected comparison set, minimum comparisons per system and interval criterion. Only a dated snapshot satisfying that rule enters RFC-0031.
- A moving arena rating on a "permanent" page is defect (g); snapshot ids (`arena/<date>/<n>`, RFC-0001) fix it.
- Security: "a change in the voter pool or vote rules starts a new arena rating."

## Dissent

- **product** reads the owner's words as a ranking, possibly never a layer: "The memory note records the owner's
  words that arena results determine 'which one is better in human perception', which describes a ranking." The
  synthesis keeps "product's ranking-only reading".
- **dissent**: "Arena Elo is frozen per version."
- **delivery**: "Bradley-Terry with sandwich intervals; rank range by simulation; a bounded mapping; the layer enters
  the composite only after a minimum vote count; dated as-of score snapshots."

## To be specified

The fit, interval and rank-range methods (shared with RFC-0004 `methodology.md`), the vote minimum, the snapshot
schedule and ids, the separate validated and public boards, ship evidence and the comparability note.

## References

- Synthesis: Conditions, 0.6 RFC-0023 and owner decision 5; Dissent (product); Conflict resolution 6.
- Lenses: product (Key evidence on the arena; RFC-0070), delivery (RFC-018 Arena rating), architecture (RFC-0017),
  security (RFC-005 comparability), dissent (RFC-0004 policy).
- Prior art: §1c AA-3D rating; §1d intervals and rank Range; §3 Design Arena thresholds.
