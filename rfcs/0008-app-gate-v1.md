# RFC-0008: App gate v1

- **Status:** Draft (stub)
- **Version:** lmark/0.2 "Fast and stable" at the latest; it may land in 0.1 (synthesis, Conflict resolution 4)
- **Prerequisites:** RFC-0004, RFC-0005

## Summary

A pass/fail gate for app tasks. Only gated runs enter the time ranking, so "faster" cannot mean "quit early".

## Scope (council)

"Install through the logging proxy to a recorded lockfile, build offline, serve; the entry page answers 200, is
non-blank at 1440 and 390, shows no console errors, renders the hidden-set data, and makes no outbound requests
after the build. Only gated runs enter the time ranking, which is the quality floor that keeps 'faster' from meaning
'quit early'." (Synthesis, 0.2.)

Lens detail to carry into the full RFC:

- DESIGN.md:54-57 is a rendered-scene gate ("first frame within 60 s, keep rendering"), AA-3D's three.js gate
  applied to a static site. It moves to the game task (RFC-0039).
- A failed gate scores 0 and counts in a published failure rate; it is never dropped silently (DESIGN.md:56-57;
  prior art §6, pitfall 1).
- Product: "no console errors for 60 s; a published failure rate".
- Delivery: "every route renders ... no banned dependencies".
- The hidden-set injection point is defined in RFC-0004, section 7.

## Comparability (council, 0.2)

"Times compare only within the same task version, system row, serving block and omp version."

## Dissent

The lenses placed the gate in three different versions:

- **architecture** in 0.1: "RFC-0006 App gate: install through a logging proxy that allows only the package
  registry, offline build, serve, entry page answers, non-blank at 1440 and 390, no console errors, zero outbound
  requests after the build".
- **dissent** first in its ladder: "0.1 app gate: install online to a recorded lockfile, then build and serve
  offline, then the hidden-set rebuild ... gate results only."
- **product** in 0.2, and on why it must sit in the speed loop: "Optimising completion time alone rewards stopping
  early and lower reasoning effort. A serving 'win' can be a worse or unfinished site unless the gate and a quality
  floor sit in the same loop."
- **delivery** in 0.3, with an offline install: "RFC-010 App gate (needs 004): offline install from the lockfile or
  cache the agent produced, build, serve, every route renders, no console errors, no requests outside the
  allowlist, no banned dependencies."

## To be specified

Check list with exact thresholds, the banned-dependency list for task 1, the outbound-request monitor, the gate
record in `measurements.json` (RFC-0002), the failure-rate definition, ship evidence, and the comparability note.

## References

- Synthesis: Consensus, item (h); Conditions, DESIGN.md fixes (network policy); Conditions, 0.2 RFC-0008; Conflict
  resolution 4.
- Lenses: architecture, delivery, product, dissent (as quoted).
- Prior art: §1c AA-3D eligibility gate; §5 row 2; §6 pitfall 1.
