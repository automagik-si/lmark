# RFC-0043: Cross-version progress index

- **Status:** Draft (stub)
- **Version:** lmark/3.0
- **Prerequisites:** none named by the council

## Summary

A scale that links lmark versions, so progress can be read across MAJOR changes, the way AA's Progress Index links
its index versions.

## Scope (council)

"Cross-version progress index (IRT with anchor systems re-run at each major)." (Synthesis, 3.0.)

Consensus rule: "Dozens of versions need a cross-version anchor, like AA's Progress Index, to stay comparable."

Lens detail to carry into the full RFC:

- AA's Progress Index: an IRT fit with per-item difficulty and discrimination, a guessing floor rescaled to 0, equal
  weight per benchmark, anchors o3-mini(high) = 220 and GPT-5.5(xhigh) = 320 (prior art §1a).
- Until this ships, RFC-0014's frozen anchor rescored in every version is the only link.

## Dissent

- **dissent** wants the link in the base policy, before any 0.x score: "A cross-version link works like AA's
  Progress Index." (its RFC-0004).
- **architecture** placed it at 2.0, to bridge the multi-task change: "RFC-0031, an anchored cross-version scale like
  AA's Progress Index, bridges it."
- **delivery** placed it at 3.0 and later, as the synthesis does.

## To be specified

The anchor systems, the IRT model, the re-run rule at each major, ship evidence and the comparability note.

## References

- Synthesis: Consensus rules; Conditions, 3.0 RFC-0043.
- Lenses: dissent (RFC-0004), architecture (RFC-0031), delivery (RFC-034), product (2.x/3.x list).
- Prior art: §1a Progress Index.
