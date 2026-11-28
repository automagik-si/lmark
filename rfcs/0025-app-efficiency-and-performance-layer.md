# RFC-0025: App efficiency and performance layer

- **Status:** Draft (stub)
- **Version:** lmark/0.7 "Reference machine and app efficiency"
- **Prerequisites:** RFC-0024

## Summary

Output efficiency inside the score, as the owner decided, measured for an app: CPU time, transfer, memory and
interaction latency per flow, with ramps so the layer keeps separating systems.

## Scope (council)

"CPU time, transfer, JS heap and interaction latency per flow over CDP; CPU-throttle and data-scale ramps;
deterministic metrics measured on a pinned Chromium anywhere." (Synthesis, 0.7.)

Lens detail to carry into the full RFC:

- The owner's decisions that output efficiency is inside the score and hardware efficiency is part of the score are
  fixed.
- Architecture: for task 1, efficiency means CPU time, transfer size and memory, all measurable through browser
  instrumentation; frames per joule matters only for the game task.
- AA-3D found "speed does not separate models" (median frame time under 1.3 ms against a 16.7 ms budget), so the
  layer needs ramps (prior art §1c).
- Architecture: the hidden second result set doubles as a data-scale ramp (RFC-0004).
- Product: "Deterministic metrics are measured on a pinned Chromium anywhere; timing metrics on the reference
  machine."
- Lower-is-better metrics follow RFC-0014's direction rule.

## Comparability (council, 0.7)

"A browser or OS update means re-measuring the stored outputs."

## Dissent

No lens disagreed with this scope.

## To be specified

The flows, the metric list with directions, the ramp steps, which metrics run where, the CDP trace format, ship
evidence and the comparability note.

## References

- Synthesis: Conditions, 0.7 RFC-0025.
- Lenses: architecture (RFC-0019), delivery (RFC-021 App layer), product (RFC-0060 App efficiency metrics).
- Prior art: §1c AA-3D "Speed does not separate models"; §5 row 5; §6 pitfall 6.
