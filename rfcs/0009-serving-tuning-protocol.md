# RFC-0009: Serving tuning protocol

- **Status:** Draft (stub)
- **Version:** lmark/0.2 "Fast and stable"
- **Prerequisites:** RFC-0006, RFC-0008

## Summary

How the owner brings Inkling's completion time down without fooling himself: one knob at a time, real gated runs,
and a change kept only when it beats the run-to-run spread.

## Scope (council)

"Change one knob at a time. Knobs that keep outputs identical (batched tokens, async scheduling, CUDA graphs,
prefix cache, relay route) keep the system row. Output-changing knobs (quantisation, KV dtype, reasoning effort,
speculative decoding until shown lossless with tool calls at 256k) create a new row. A change is kept only if the
median end-to-end completion time over N>=3 gated runs (target 5) improves by more than the measured run-to-run
spread, with no drop in output tokens or gate pass rate." (Synthesis, 0.2.)

Consensus rules: "Serving changes that keep outputs identical keep the system row. Output-changing ones
(quantisation, KV dtype, reasoning effort, unproven speculative decoding) create a new row." "End-to-end completion
time stays the headline." Repeats: "N>=3 to accept a tuning change, 5 as the target, with the real N set from
measured variance" (Conflict resolution 5).

Lens detail to carry into the full RFC:

- Single runs cannot separate serving gains from noise: METR treats 10-20% gaps as noise; small tasks showed a 6.7x
  spread in output tokens, while the async-scheduling gain was about 6% (synthesis, item k).
- Product: "The owner has already ruled out KV quantisation and Q3."
- Candidate knobs named by dissent: "async, DSpark at 7 tokens, BATCH, KV bytes, relay vs direct route".
- Unmeasured: batched tokens above 1024 and async scheduling at 256k; whether DSpark is lossless with tool calls at
  256k on SM89; whether the SM89 patches change output quality.
- RFC-0002 section 4 holds the first output-identical / output-changing list.

## Dissent

- **delivery** is stricter: "A change is kept only if the replay wins and the median of N≥5 end-to-end runs improves
  by more than the run-to-run interval."
- **architecture** ranks by replay first: "A configuration is promoted only after N≥3 end-to-end runs confirm the
  gain" (see RFC-0011).
- **dissent** doubts the measure itself: "Completion time mostly measures how many tokens the model chooses to
  write, so tuning on single task-1 runs chases noise." Its own test: "S-3: confirm each candidate with ≥3 real
  task-1 runs that pass the gate without lower output tokens or probe results."
- **product** states the headline with its spread: "the median end-to-end wall time over at least 3 runs per
  configuration, with min/max and completion rate."

## To be specified

The knob list with its class, the experiment log format, how the run-to-run spread is measured and compared, the
keep/reject rule as a formula, the series rules, ship evidence and the comparability note.

## References

- Synthesis: Consensus, item (k) and rules; Conditions, 0.2 RFC-0009; Conflict resolution 3 and 5; Evidence gaps
  (variance, batched tokens, DSpark, SM89 patches).
- Lenses: architecture (RFC-0008 of its numbering), delivery (RFC-007 Tuning protocol), product (RFC-0010 Serving
  tuning protocol), dissent (Serving track S-1 to S-4).
- Prior art: §4 METR Time Horizon (10-20% gaps); §1e AA speed measurement on fixed workloads.
