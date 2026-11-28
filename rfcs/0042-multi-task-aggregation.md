# RFC-0042: Multi-task aggregation

- **Status:** Draft (stub)
- **Version:** lmark/2.0 "Game task" (MAJOR)
- **Prerequisites:** RFC-0031

## Summary

How per-task scores combine into one lmark score once there are two tasks.

## Scope (council)

"Multi-task aggregation." (Synthesis, 2.0.) "The multi-task composite is not comparable with 1.x; per-task scores
stay comparable."

Lens detail to carry into the full RFC:

- The draft reference implementation already combines task means with a stratified bootstrap
  (`combine_mean_distributions` in `lmark_reference.py`). Not yet reviewed.
- AA's Intelligence Index weights categories equally (prior art §1a).

## Dissent

No lens disagreed with this scope.

## To be specified

The aggregation formula, task weights, intervals over tasks and runs, ship evidence and the comparability note.

## References

- Synthesis: Conditions, 2.0 RFC-0042.
- Lenses: product (RFC-0103 Multi-task index aggregation).
- Prior art: §1a Intelligence Index; §2 3DMark harmonic mean across tests.
