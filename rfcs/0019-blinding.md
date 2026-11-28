# RFC-0019: Blinding

- **Status:** Draft (stub)
- **Version:** lmark/0.5 "Blind judge"
- **Prerequisites:** RFC-0005, RFC-0017

## Summary

Strip what names the system before a judge sees an output, then test whether the judge can still tell.

## Scope (council)

"Strip git metadata, harness folders and co-author lines, then test for leakage (can a judge name the system above
chance?)." (Synthesis, 0.5.)

Lens detail to carry into the full RFC:

- Architecture adds "authors, model names and harness fingerprints".
- Blinding leaks through style: GDPval graders inferred the model from style (em dashes, Grok naming itself), and
  visual house styles will leak identity in builds too (prior art §4, §6 pitfall 4).
- Self-identifying watermarks are a hard integrity flag (RFC-0015).

## Dissent

No lens disagreed with this scope.

## To be specified

The strip list, the blinded bundle format, the leakage test design and its threshold, what happens when leakage is
found, ship evidence and the comparability note.

## References

- Synthesis: Conditions, 0.5 RFC-0019.
- Lenses: architecture (RFC-0013 Blinding of its numbering), delivery (RFC-014 Blind packaging), product (RFC-0040
  identity scrubbing).
- Prior art: §4 GDPval; §6 pitfall 4.
