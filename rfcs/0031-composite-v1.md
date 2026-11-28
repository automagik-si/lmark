# RFC-0031: Composite v1

- **Status:** Draft (stub)
- **Version:** lmark/0.9 "Repeats, roster, composite"
- **Prerequisites:** RFC-0014, RFC-0020, RFC-0023, RFC-0025, RFC-0026
- **Decision:** [5 · Composite entry after the sufficiency rule](README.md#decisions-2026-11-28)

## Summary

The first multi-layer lmark score: the layers on bounded scales, combined with weights the owner confirms.

## Scope (council)

"Weights confirmed by the owner; a bounded mapping for the judge and arena layers; earlier runs rescored where
possible." (Synthesis, 0.9.)

Lens detail to carry into the full RFC:

- DESIGN.md's proposed weights: judge 25, human perception 20, probes 20, efficiency 15, performance 10, self-use 10,
  combined as `gate × Σw / Σ(w/S_k)`. They are a proposal, not an owner decision.
- RFC-0014 supplies the direction rule, the floor and the anchor.
- Use a dated arena snapshot that meets the prepublished RFC-0023 sufficiency rule. Show available layers and mark the six-layer composite pending until the rule holds.

## Owner words this RFC needs (not among the eight)

The weights are "confirmed by the owner".

## Dissent

- **dissent**: "The judge and arena layers (45% of the weight) cannot be rescored once judge models retire and votes
  are collected, so dozens of score-changing versions would split the history into incomparable pieces."
- **product**, as the synthesis records it: "Reads the owner's recorded words as making the arena a separate
  human-perception ranking, possibly never a composite layer, and places it late (0.8)."
- Placement: architecture and delivery started scoring at 0.3; product and dissent put the composite at 0.8-0.9.
  The synthesis splits it: the contract at 0.3, the composite at 0.9 (Conflict resolution 8).

## To be specified

The formula, the bounded mappings for judge and arena, the weights, which stored runs are rescored and which are
not, ship evidence and the comparability note.

## References

- Synthesis: Conditions, 0.9 RFC-0031; Dissent (dissent, product); Conflict resolution 6 and 8.
- Lenses: product (RFC-0080 Score formula v1), dissent (RFC-0013 first composite), architecture (RFC-0012),
  delivery (RFC-013).
- Prior art: §2 3DMark score formulas; §5 row 4.
