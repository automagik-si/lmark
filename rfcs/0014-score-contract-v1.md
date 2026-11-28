# RFC-0014: Score contract v1

- **Status:** Draft (stub)
- **Version:** lmark/0.3 "Probes and integrity"
- **Prerequisites:** RFC-0001, RFC-0012

## Summary

The rules every layer score obeys, fixed before any layer is scored: a direction for each metric, a bounded
mapping, a floor so only the gate can zero a score, a named frozen anchor at 1000, and snapshot ids on run pages.

## Scope (council)

"Direction-aware ratios, a bounded mapping, an epsilon floor so only the gate can zero a score, a named frozen
anchor set to 1000 and rescored in every version, and score snapshot ids on run pages." (Synthesis, 0.3.)

It fixes the three defects in DESIGN.md's formula (synthesis, item g): "The weighted harmonic mean goes to 0 or
becomes undefined when any layer is 0, which makes self-use a hidden second gate. There is no direction rule for
lower-is-better metrics. The reference run is never named, and an arena rating that keeps moving sits on a
'permanent' page."

Lens detail to carry into the full RFC:

- Product's direction rule: "m/m_ref when higher is better, m_ref/m when lower is better".
- The draft reference implementation in `tasks/01-viewer/hidden/reference/lmark_reference.py` uses
  `FLOOR = 50.0` ("no layer score goes below this (keeps the harmonic mean defined)"). Not yet reviewed.
- Raw Elo never enters a harmonic mean; AA maps it with `clamp((Elo-500)/2000)` (prior art §1a, §5 row 4).
- Scoring starts here with the probe layer; the multi-layer composite waits for RFC-0031 (Conflict resolution 8).

## Dissent

- **delivery** limits v1 to probes and asks for an explicit zero rule: "RFC-013 Score formula v1 (needs 001): gate ×
  probes only; a frozen reference run; inverted ratios for lower-is-better metrics; a floor; and a stated rule on
  whether a zero layer zeros the total."
- **product** freezes the anchor per major: "The reference is a named anchor run frozen per major version." Product
  and dissent put the full score formula at 0.8-0.9.
- **dissent**: "Fixed anchor runs are rescored at each major."

## To be specified

The direction table per metric, the bounded mapping, the floor value, how the anchor run is chosen and named
(`anchor/<n>`), the score file format `scores/<spec>.json`, snapshot ids, ship evidence and the comparability note.

## References

- Synthesis: Consensus, item (g); Conditions, 0.3 RFC-0014; Conflict resolution 8.
- Lenses: architecture (RFC-0012 Score contract of its numbering), delivery (RFC-013), product (RFC-0080), dissent
  (RFC-0013 first composite).
- Prior art: §2 3DMark score formulas; §5 row 4; §1a AA Briefcase mapping.
