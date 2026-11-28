# RFC-0037: Harness rows

- **Status:** Draft (stub)
- **Version:** lmark/1.x (additive, stays comparable with 1.0)
- **Prerequisites:** RFC-0002

## Summary

Rows for terminal agents other than omp, so the same model can be compared across harnesses.

## Scope (council)

"Harness rows, only once the owner lifts omp-only." (Synthesis, 1.x.)

Lens detail to carry into the full RFC:

- The owner's decisions are fixed: only terminal agents, run in herdr; lmark writes no agent harness; v0 uses only
  omp; every run records the harness. This RFC does nothing until the owner lifts omp-only.
- A row is already a system, not a model (DESIGN.md "What a row is"), and RFC-0002 records the harness block.
- AA ran one model through 13 harnesses (prior art §1b).

## Dissent

No lens disagreed with this scope.

## To be specified

The harness record for each new CLI, the clean-room flags per harness, the comparison view, ship evidence and the
comparability note.

## References

- Synthesis: Conditions, 1.x RFC-0037.
- Lenses: architecture (RFC-0025 harness comparison), delivery (1.1 RFC-026), product (2.x list).
- Prior art: §1b "Harness comparison"; §5 row 1.
