# RFC-0041: Load ramps and stability loops

- **Status:** Draft (stub)
- **Version:** lmark/2.0 "Game task"
- **Prerequisites:** RFC-0039

## Summary

Performance tests with headroom for the game task, so speed keeps separating systems.

## Scope (council)

"Load ramps and stability loops." (Synthesis, 2.0.)

Lens detail to carry into the full RFC:

- AA-3D found "speed does not separate models" on a CPU-only machine with light scenes (prior art §1c).
- Research row 5: scripted camera and input timelines; load ramps (entities, lights, resolution) until the 16.7 ms
  budget breaks; a stress loop of 20 loops with Frame Rate Stability >= 97%.
- Delivery: "the GPU performance harness with load ramps and stability loops ≥97%".

## Dissent

No lens disagreed with this scope.

## To be specified

The ramp dimensions and steps, the timelines, the stability-loop rule, ship evidence and the comparability note.

## References

- Synthesis: Conditions, 2.0 RFC-0041.
- Lenses: architecture (RFC-0029), delivery (RFC-031), product (RFC-0102).
- Prior art: §2 3DMark stress test; §5 row 5; §6 pitfall 6.
