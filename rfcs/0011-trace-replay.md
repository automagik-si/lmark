# RFC-0011: Trace replay (optional)

- **Status:** Draft (stub)
- **Version:** lmark/0.2 "Fast and stable"
- **Prerequisites:** RFC-0006
- **Decision:** [4 · Replay after the first speed loop only](README.md#decisions-2026-11-28)

## Summary

Replay a recorded omp request sequence against a serving configuration, to see serving speed without the noise of
a new trajectory. Optional, for attribution only, never the headline.

## Scope (council)

"Replay a recorded request sequence with fixed output lengths, as an inner loop for attribution only and never the
headline. It ships only after a correlation check against end-to-end runs." (Synthesis, 0.2.)

Use repeated, gated end-to-end task runs for the first speed loop. Replay is outside that milestone. If a bottleneck remains unexplained later, compare replay predictions with held-out real runs before using it for attribution. Only real completion times decide a serving change.

Lens detail to carry into the full RFC:

- The owner stopped the synthetic 4k/8k benchmarks as "ridiculos". Replaying a real 256k omp trace is different,
  but his words favour real runs (dissent, product).
- Unverified: whether replay time predicts end-to-end completion time.

## Dissent

- **architecture** makes replay the main ranking tool: "RFC-0008 Trace replay: record a reference run's request
  sequence (prompts in order, output lengths fixed), replay it against candidate serving configurations with prefix
  caching on, and rank them by replay time. A configuration is promoted only after N≥3 end-to-end runs confirm the
  gain." Its ship test: "when replay time is shown to predict end-to-end completion time".
- **delivery** keeps it for attribution: "It is used for attribution only; the headline stays real end-to-end runs,
  as the owner asked."
- **product** makes it optional and the owner's call: "It needs the owner's acceptance, since he rejected synthetic
  numbers."
- **dissent** wants it for a noise-free reading confirmed by real runs: "S-2: replay that trace with fixed output
  lengths against each vLLM setting (async, DSpark at 7 tokens, BATCH, KV bytes, relay vs direct route) for a
  reading with no behavioural noise."

## To be specified

The trace format (from RFC-0006 request records, later RFC-0016 relay capture), the replay tool, the correlation
check and its pass threshold, ship evidence and the comparability note.

## References

- Synthesis: Conditions, 0.2 RFC-0011 and owner decision 4; Dissent (architecture, product); Conflict resolution 3;
  Evidence gaps (replay vs end-to-end).
- Lenses: architecture, delivery (RFC-006 Trace replay), product (RFC-0012 Trace replay), dissent (S-1, S-2).
- Prior art: §1e AA speed measurement on fixed workloads.
