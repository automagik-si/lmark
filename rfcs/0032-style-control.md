# RFC-0032: Style control

- **Status:** Draft (stub)
- **Version:** lmark/0.9 "Repeats, roster, composite"
- **Prerequisites:** RFC-0023

## Summary

A style-controlled arena rating beside the raw one, so feature stuffing and verbosity are visible.

## Scope (council)

"Covariates in the Bradley-Terry fit." (Synthesis, 0.9.)

Lens detail to carry into the full RFC:

- DESIGN.md stage 7: style covariates (lines of code, feature count, UI controls) published as a controlled rating
  beside the raw one.
- LMArena found length the dominant style factor; AA-3D found UI-control count correlates with rank (Pearson 0.90)
  and detail wins votes (prior art §1c, §3).

## Dissent

- **delivery** places it after 1.0: "1.2 RFC-027 a style-controlled rating beside the raw one".
- **dissent** puts it in the first arena: "Bradley-Terry with style covariates" at 0.6.

## To be specified

The covariate list and how each is measured, the fit, how both ratings are shown, ship evidence and the
comparability note.

## References

- Synthesis: Conditions, 0.9 RFC-0032.
- Lenses: architecture (RFC-0018 Style control), delivery (RFC-027), dissent (0.6 arena).
- Prior art: §3 LMArena style control; §5 row 9; §6 pitfall 5.
