# RFC-0036: Concurrency board

- **Status:** Draft (stub)
- **Version:** lmark/1.x (additive, stays comparable with 1.0)
- **Prerequisites:** RFC-0006, RFC-0008, RFC-0010 and a real single-agent baseline

## Summary

How a local serving setup holds up with several agents at once.

## Scope (council)

"Concurrency board: k agents on the local server." (Synthesis, 1.x.)

Lens detail to carry into the full RFC:

- At 256k the current engine fits 1.06 full-context requests, so k > 1 changes what context size is possible.
- Delivery placed it at 1.4: "RFC-029 a concurrency board (k agents on the local server)".

### Real-task concurrency sweep

Start with one agent, then run increasing numbers of agents on the same local server with matched real tasks. Record the requested concurrency, active agents, actual context lengths, serving configuration, task completions, gate failures, preemptions and per-agent elapsed time. Report aggregate output tokens divided by batch wall time and each agent’s output tokens divided by its elapsed time. Keep failed attempts visible. Compare like workloads and record any context limit reduction.

## Dissent

No lens disagreed with this scope.

## To be specified

The concurrency levels, start and end events for the batch clock, repeat counts, uncertainty and the first reproducible sweep.

## References

- Synthesis: Conditions, 1.x RFC-0036.
- Lenses: delivery (1.4 RFC-029).
- Prior art: §1e AA speed measurement under concurrent load.
