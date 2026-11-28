# RFC-0013: Task-01 probes v1

- **Status:** Draft (stub)
- **Version:** lmark/0.3 "Probes and integrity"
- **Prerequisites:** RFC-0004, RFC-0012

## Summary

The first scored layer for task 1: whether the viewer shows the right data and computes it correctly, works
offline, at both widths, by keyboard and with readable contrast, and whether its own tests run.

## Scope (council)

"Data matches the hidden set; Bradley-Terry and Pareto match a reference implementation; offline load; both
widths; keyboard path; axe contrast; transfer size; the agent's own tests run." (Synthesis, 0.3.)

Lens detail to carry into the full RFC:

- The reference implementation and conventions come from RFC-0004 (`methodology.md`, `lmark_reference.py`).
- Product also lists "distributions" among the calculations checked against the reference.
- The task README and delivery also list "CPU time per flow" and console errors. The synthesis puts CPU time in
  RFC-0025 and console errors in the gate (RFC-0008).

## Comparability (council, 0.3)

"A probe change means rescoring stored artifacts or a non-comparable note."

## Dissent

No lens disagreed with this scope.

## To be specified

Each probe with its pass rule and tolerance, the flows for the keyboard path, the axe rule set, the transfer-size
measure, how the agent's `test` command is run and judged, ship evidence and the comparability note.

## References

- Synthesis: Conditions, 0.3 RFC-0013.
- Lenses: architecture (RFC-0011 of its numbering), delivery (RFC-012 Task-01 probes v1), product (RFC-0020 Task 1
  probes v1).
- Task: `tasks/01-viewer/README.md:9-12`; PROMPT.md:56-62.
- Prior art: §3 ArtifactsBench (scripted interaction, checklist); §4 Berkeley RDI.
