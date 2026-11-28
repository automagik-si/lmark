# RFC-0039: Task-02 game spec and gate

- **Status:** Draft (stub)
- **Version:** lmark/2.0 "Game task" (MAJOR)
- **Prerequisites:** RFC-0012, RFC-0017, RFC-0024

## Summary

The second task: an original browser game with its own engine, and a gate written for a rendered scene.

## Scope (council)

"Task-02 game spec and gate with benchmark and step modes." (Synthesis, 2.0.)

2.0 as a whole: "MAJOR: the multi-task composite is not comparable with 1.x; per-task scores stay comparable."

Lens detail to carry into the full RFC:

- DESIGN.md "Tasks": "an original realistic browser game with its own WebGPU engine, procedural assets, a
  deterministic benchmark mode and a step mode for agent play", to write after task 1 runs.
- The rendered-scene gate of DESIGN.md:54-57 ("first frame within 60 s, keep rendering, stay non-blank ... for
  60 s") belongs here, not to task 1 (synthesis, item h).
- Delivery also names "RFC-033 the agent play protocol".
- Agents on the owner's Mac stay out of the roadmap "until security's objection is answered" (synthesis, 2.0).
  Security: "Do not run agents on the owner's Mac."

### Benchmark and step interfaces

The game uses its own WebGPU engine and procedural assets. Storm tide sailing is a candidate concept. In `?bench=1`, reset to the declared seed and follow a fixed camera route. Export sampling timestamps, per-frame times, per-stage GPU times with availability flags, and screenshots aligned with the route. Repeat the same inputs to verify the route and scene state. Actual hardware timings are observations.

Step mode exposes reset, observation, action, advance and terminal result. The same initial state and actions must reproduce game progression. Use RFC-0012 for probe validation, RFC-0017 for capture and RFC-0024 for reference-host measurements.

## Dissent

- **architecture** wanted agents on the Mac for GPU tasks ("RFC-0030 agents on the Mac for GPU tasks"); **security**
  says never. The synthesis keeps them out of the roadmap with security's objection on record (Conflict resolution
  9).

## To be specified

The prompt, starter, gate, benchmark mode, step mode, play protocol, probes, ship evidence and the comparability
note.

## References

- Synthesis: Conditions, 2.0 RFC-0039; Conflict resolution 9.
- Lenses: architecture (RFC-0027 game gate), delivery (RFC-030, RFC-033), product (RFC-0100), security (RFC-003),
  dissent (2.0).
- Prior art: §1c AA-3D eligibility gate; §2 3DMark; §3 ARC-AGI-3.
