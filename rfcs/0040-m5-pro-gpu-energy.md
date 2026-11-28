# RFC-0040: GPU energy on the M5 Pro without root

- **Status:** Draft (stub)
- **Version:** lmark/2.0 "Game task"
- **Prerequisites:** RFC-0024

## Summary

Frames per joule, the hardware-efficiency measure DESIGN.md names for games, needs GPU power on the reference
machine. Read it without root, or with the owner's word on a root sampler.

## Scope (council)

"GPU energy on the M5 Pro without root, shipping only with demonstrated repeatability or the owner's word on a root
sampler." (Synthesis, 2.0.)

Consensus rule: "GPU power on the M5 Pro stays off the critical path until the game task (2.0)."

Lens detail to carry into the full RFC:

- `powermetrics` needs sudo; sudo-free IOReport readers may exist (unverified), and their stability is unknown
  (delivery).
- Unverified: whether a low-privilege measurement user can read GPU power at all (security).

## Owner words this RFC may need (not among the eight)

A root-level sampler on the owner's Mac needs his word.

## Dissent

No lens disagreed with this scope.

## To be specified

The sampler, its repeatability test, the energy measure per scene, ship evidence and the comparability note.

## References

- Synthesis: Consensus rules; Conditions, 2.0 RFC-0040; Evidence gaps (GPU power without root).
- Lenses: architecture (RFC-0028), delivery (RFC-032), product (RFC-0101), security (Unknowns).
- Prior art: §2 3DMark; DESIGN.md "How lmark differs" (frames per joule).
