# RFC-0036: Concurrency board

- **Status:** Accepted (2026-11-29)
- **Version:** lmark/1.x (additive)
- **Prerequisites:** RFC-0006, RFC-0008, RFC-0010 and a real single-agent baseline
- **Decisions:** [2 (official containers), 4 (real end-to-end runs), 8 (host aliases)](README.md#decisions-2026-11-28)

## Summary

Show how many real task-1 builds a local engine can serve together, how long each takes, how many pass the gate and how many output tokens the batch delivers per wall-clock second. The board is separate from the score and from the single-agent process ranking.

## Motivation

The synthesis calls for a “Concurrency board: k agents on the local server.” Delivery placed it at 1.4 as “RFC-029 a concurrency board (k agents on the local server)”. The owner stopped the short synthetic request tests and asked what several omp agents could accomplish on real work at 256k. The measured engine reported room for 1.06 full 262,144-token requests. The ten earlier small coding tasks ran one at a time. Neither observation measures simultaneous viewer builds. [Council, delivery and 1.x synthesis](../docs/council/2026-11-28-v0-council.md) · [Prior art §1e](../docs/research/2026-11-28-prior-art.md)

## Specification

### Reserve the engine and register the sweep

Use the local Inkling-2-Mini row, omp in herdr, medium effort, and a configured context of at least 262,144 tokens. Paid systems are outside this pilot unless the owner provides access, quota and allowance. Other harnesses wait for RFC-0037. Require a real gated single-agent task-1 baseline on the same pins and record the RFC-0010 series and stability verdict. One batch is the only GPU workload in its reserved timed-run window. Confirm the owner's other clients are idle, the engine queue is empty and the approved window covers the batch. If those conditions fail, defer the start.

Use a distinct workspace, profile, disposable container and **dedicated lmark-relay for each run**. Never use the shared relay. Admit only registered batch members through their own relays. The existing timed-run guard refuses a second live run. Shipping the sweep requires a batch-aware reservation that permits those exact run IDs while continuing to refuse unrelated sessions. Record guard observations and request ownership throughout. Keep all counters read-only on the inference side. **Every engine restart or serving change, including a rollback, is a decision for the owner before it happens.** An exclusive window gives permission only for the agreed workload.

Pin task, starter and hidden-set digests, stall policy, gate, omp/profile, tokenizer, subagent policy, model, engine/patches, serving flags, hardware roles, resource allocation per container, warm-up and initial cache policy. Freeze the engine instance and time key. Start prepared agents together on the byte-identical public viewer brief, with independent sessions and separate outputs. Keep the full context setting as load increases. Record any reduced limit as a different configuration outside the 256k sweep. RFC-0009 classifies serving changes. A restart or changed serving configuration ends the series, including when old settings return. A new series starts with its own baseline.

### Increase the number of builds

The pilot tests requested levels **1, 2, 4 and 8**, in ascending order, with **five registered batches per level**. This brackets load without assuming how many full contexts fit. Prepare all k agents before releasing the prompts. Let each finish under RFC-0003, with no replacement inside a running batch. Record each actual start and end, maximum observed prompt length, compactions and gate result. Show the peak simultaneous live builds and time at each live count from those intervals. Separately show running and queued inference requests over time. A tool call can leave an active build with no request running, and a subagent can create several requests for one build.

After each batch check for foreign traffic, owner demand, service failure, OOM, preemption, relay loss, restart or configuration drift. On any such event, stop admitting work, record the affected attempts and close the sweep at that boundary. Defer to the owner for recovery affecting the engine. Preserve missing or unstarted slots and any linked retry in a new series. An ordinary broken submission consumes its attempt. Finish its registered level if the window remains valid. Advance only after five batches with all k builds overlapping, completing and passing the gate in each, and complete, attributable telemetry. Report the highest *tested* level meeting that rule. If 4 misses after 2 passed, report “2 passed, 4 missed, 3 untested”. If 8 passes, report “at least 8 under these settings”. This is a pilot capacity criterion. RFC-0010 separately determines stability, including its soak.

### Calculate rates and keep failures visible

Use a common monotonic batch clock. Map each session's first delivered user message (`t0`) and RFC-0003 `t_end` onto it and retain synchronization evidence. For a failure, use its recorded termination event and reason. Batch wall time runs from the earliest `t0` to the last end, including prompt delivery skew, queueing, tool calls and idle time. Exclude Prepare, warm-up, gate, scoring and post-run work. A member that never starts or lacks a boundary leaves that batch incomplete.

Let Oᵢ be the attributable RFC-0006 output-token count for build i across its main session and subagents. Count each generated token once under the pinned tokenizer. Disclose how reasoning is included and keep separate usage types. Input and cached prompt tokens do not enter the numerator.

| Board entry | Calculation and evidence |
|---|---|
| Agent effective output tokens/s | Oᵢ divided by its own elapsed seconds. List the count, elapsed time, end state, gate and failure reason for every attempt. Only a completed gated build supplies a successful completion time. |
| Aggregate effective output tokens/s | Sum Oᵢ over all batch members, including failed attempts with measured usage, divided by batch wall time. Report the gated completion count out of k beside it. For two builds starting together, 600 tokens in 60 s and 300 in 30 s give 10 tokens/s each and 15 tokens/s for the batch. |
| Completion and failures | List per-agent completion times, batch wall time, terminal states, gate failures, system and infra attribution and both RFC-0008 failure denominators. Record preemptions, OOMs, relay drops, crashes, restarts, active and waiting requests, cache and KV peaks. Include interrupted batches and missing observations. |

Apply RFC-0006 exclusivity literally to individual run records. Other agents on the engine make per-run engine-wide deltas unavailable. Use attributable session and per-run relay evidence for each numerator. Compare their sum with the exclusive **batch** engine counters using matching boundaries and token definitions. Keep engine-wide metrics once in the batch record. Never apportion them to agents. Record the source, coverage and discrepancy. If foreign requests appear or ownership cannot be reconciled, retain the attempt details and mark the affected batch comparison inconclusive. Missing readings stay null, including zero-length or unobserved time denominators.

Show each of the five batches. Summarize batch rates by their mean and RFC-0027's exact 95% interval, resampling the five **whole batches** (3,125 ordered draws). Preserve all simultaneous agents together. Show completion-time median and range across successful builds with their denominator and all failures alongside. With an incomplete batch rate the level's five-batch mean and interval are pending. Never substitute a single-agent run from this sweep into an official ranked cohort.

## What ships it

Complete a preregistered official-container sweep through the one-agent baseline and at least one attempted multi-agent level. Retain the signed attempts, reservation, per-run relay records, active-build intervals and batch counters. A second reader must recover the example, compute the real per-agent and batch rates and their uncertainty where defined, and identify the highest qualifying level or why none qualified. Demonstrate on controlled records that a failed build remains in the numerator when measured, that foreign requests invalidate attribution and that a restart ends a series. A measured limit is a valid result. Bubblewrap runs and every derivative stay private and unofficial. Public evidence requires RFC-0018 clearance and the owner's release authorization.

## Comparability note

No 1.0 number changes. Compare board rows only within the same task, model and tokenizer, harness, serving configuration, context, gate, isolation, workload policy and timed-series controls. Report each concurrency level separately. Single-agent tuning times, RFC-0030 process figures and the composite keep their existing definitions and records.

## Dissent

No lens disagreed with this scope.

## Open questions

Which registered levels can overlap and still finish the viewer builds? At what actual context lengths do queueing, tool time or preemptions account for the observed change in rate? Leave untested levels visible on the first sweep.

## References

- [Timing and end states](0003-clean-room-run-protocol.md) · [Telemetry and exclusivity](0006-process-and-serving-telemetry.md) · [Gate and failure rates](0008-app-gate-v1.md)
- [Tuning](0009-serving-tuning-protocol.md) · [Stability](0010-stability-bar.md) · [Uncertainty](0027-repeats-and-uncertainty.md) · [Process board](0030-process-efficiency-ranking.md) · [Harness rows](0037-harness-rows.md)


## Clarifications at acceptance (2026-11-29)

Accepted by the lmark Lead under the owner's delegation (owner veto stands).

- **Engine.** Every batch needs an exclusive window (the owner's terminals idle, no foreign load), each run on
  its own lmark-relay. Any engine restart or serving change, rollback included, is put to the owner through seat-8f5c69
  first. The 1, 2, 4, 8 sweep stops at the first level that does not qualify; the KV budget caps it before 8 at full
  context. Pilot values.
