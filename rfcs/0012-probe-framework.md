# RFC-0012: Probe framework

- **Status:** Draft (stub)
- **Version:** lmark/0.3 "Probes and integrity" (first scores, internal)
- **Prerequisites:** RFC-0005, RFC-0008

## Summary

The machinery every deterministic probe runs on: outside the page's process, randomised per pass, validated against
a null build and a known-good build, and versioned so stored artifacts can be rescored.

## Scope (council)

"Probes run outside the page's process, with randomised names and seeds, are validated against a null build and a
known-good build, and are versioned so stored artifacts can be rescored." (Synthesis, 0.3.)

Lens detail to carry into the full RFC:

- DESIGN.md:58-60 already asks for probes outside the workspace, randomised per scoring pass and validated against a
  null build.
- Delivery: "Each probe is validated against a null build and a known-good build (agentbench's own T04 check was
  itself wrong)."
- Probes live off the build host and out of any sandbox mount (RFC-0004, RFC-0005).

## Comparability (council, 0.3)

"These are the first scores; a probe change means rescoring stored artifacts or a non-comparable note."

## Dissent

No lens disagreed with this scope.

## To be specified

The probe interface, the probe version id, the randomisation rules, the null and known-good builds for task 1, the
probe report format, ship evidence and the comparability note.

## References

- Synthesis: Conditions, 0.3 RFC-0012.
- Lenses: architecture (RFC-0010 Probe framework of its numbering), delivery (RFC-012), product (RFC-0020).
- Prior art: §4 Berkeley RDI checklist (null submission; measure from outside the process); §5 row 11; §6
  pitfall 10.
