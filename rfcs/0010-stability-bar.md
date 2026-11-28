# RFC-0010: Stability bar

- **Status:** Accepted (2026-11-29, lmark Lead under the owner's delegation; the owner can veto)
- **Version:** lmark/0.2 "Fast and stable"
- **Prerequisites:** RFC-0006. Ship evidence also uses the RFC-0008 app gate.
- **Decisions:** 2 (sandbox), 4 (real runs), 8 (public aliases)

## Summary

A stable task-1 configuration completes a declared block of at least three consecutive gated runs, keeps wall-time spread within both limits below and survives a two-hour near-256k soak. A crash, OOM, preemption, relay drop or engine restart breaks the claim.

> "N>=3 consecutive gated runs with 0 crashes, OOMs, preemptions and relay drops; the coefficient of variation of wall time and the worst-to-best ratio; one soak run near 256k. An omp or engine upgrade starts a new speed series." (Synthesis, 0.2.)

[Council synthesis, 0.2](../docs/council/2026-11-28-v0-council.md)

## Motivation

The ten small tasks reached 47,269 tokens at most. The patched vLLM nightly holds 277,692 KV tokens, enough for 1.06 full 262,144-token requests, with about 1 GB free per card. A short run with zero preemptions leaves open what happens over hours of tool use, compaction and competing subagent requests. The council also identified host drift across a campaign, including driver changes, activity in shared containers and pending OS work. A mid-stream relay drop may end an omp turn or stall it. What actually happens still needs live smoke evidence. [Council, synthesis and evidence gaps](../docs/council/2026-11-28-v0-council.md) · [RFC-0006](0006-process-and-serving-telemetry.md)

Architecture asked for a ratio “in the spirit of 3DMark's frame rate stability”, with “an infra-failure count of 0”. 3DMark divides its worst loop's frame rate by its best loop's. Task-1 time has the opposite direction, and the agent can write a different number of tokens on each run. Measure the slowest run as well as dispersion around the mean. [Prior art §2, stress tests](../docs/research/2026-11-28-prior-art.md)

## Specification

### 1. Open and close a series

Before the first attempt, assign a series ID, record its start and purpose, name the exact configuration and choose the length of the consecutive block (minimum three, target five). Schedule the soak on that same engine instance after the block. Start with all other engine users idle, an empty queue, checked collectors and the declared warm-up/cache policy. Capture the engine instance identity and observe restart and health events between runs as well as during them. Reserve the engine for this work. Ordinary tools and subagents of the same run count as its own load.

End the series after its declared block and soak, at an operator stop, on loss of exclusive observation, or at the first change to a controlled input. Record the end time, last attempt, cause and outcome. An omp upgrade, engine upgrade **or any engine restart** starts a new series even after rollback to identical settings. A driver, patch, hardware, task, gate, isolation, protocol, cache policy or serving change also needs a new baseline. An unexpected event or failing run closes a failed block. New attempts may start a fresh logged series. Never take the best three runs from a longer block or bridge an interrupted block.

### 2. Count consecutive completions and events

Every attempted task-1 run in the block must be `done`, pass `app-gate/1` at both widths and have a valid RFC-0002 record. A system failure, infra failure, missing verdict or replacement run breaks the sequence. An RFC-0003 infra failure still keeps its record, consumes no system N and gets a linked rerun if retried. The rerun cannot erase the break in stability.

Require **zero** of each event from series start through the end of the soak. Read per-run counter deltas from bracketing samples and timestamped logs. Cover gaps between attempts with engine counters, service identity and health logs. Track each per-run relay over its own lifetime. Keep the evidence from a failure even when the agent recovers.

| Event | Evidence |
|---|---|
| Crash | Unexpected exit of the engine, relay, sandbox or omp, failed health or fatal log, or a runner-reported infrastructure failure. Exclude a recorded orderly teardown. Inspect RFC-0003 end evidence as well as service logs. |
| OOM | RFC-0006 `oom_events`, including CUDA OOM, service OOM kill or observable kernel OOM evidence. State which logs were readable. |
| Preemption | RFC-0006 `preemptions` delta. One preemption fails even when the request later completes. |
| Relay drop | RFC-0006 `relay_drops` from the run's own relay, including an interrupted stream. Save request and close evidence. |
| Engine restart | RFC-0006 `engine_restarts`, instance identity changes or startup records during the series. A manual restart can leave the service restart counter at zero. |

Check telemetry exclusivity, counter resets and log coverage. An unavailable required count is `null` with a missing reason. It cannot certify zero. Mark the series **inconclusive** for missing evidence unless an observed failure already proves it failed. W2 measured a null relay-drop count on the old relay, and excluded preemptions during foreign load. Its one-second KV sampling can miss a short peak, and its inference-side kernel log was inaccessible. Retain these coverage limits when stating the result. [W2 telemetry report](../docs/reports/2026-11-28-w2-telemetry-go-report.md)

### 3. Bound variation in completion time

Use every `times.wall_s` in the declared consecutive block, measured as in RFC-0003. All must be positive. For times t₁ … tₙ, compute:

- **CV = sample standard deviation / mean**, where sample variance is the sum of squared deviations from the arithmetic mean divided by N − 1. Require **CV ≤ 0.10**. Ten percent is a proposed internal repeatability limit at the low end of the council's cited 10–20% noise range. Task-1 runs must establish whether it is attainable.
- **Worst-to-best wall-time ratio = max(t) / min(t)**. Require **≤ 1.25**. Equivalently, 3DMark's higher-is-better convention applied to completion rates gives **100 × min(t) / max(t) ≥ 80%**. This caps the slowest completion at 25% over the fastest even when one slow run has little effect on CV. The cutoff is proposed for variable agent work. 3DMark's own 97% threshold measures fixed rendering loops. [Council, product and architecture](../docs/council/2026-11-28-v0-council.md) · [Prior art §2](../docs/research/2026-11-28-prior-art.md)

Compare unrounded values, accept equality and show both ratios with units or direction. For 90, 100 and 110 s the sample deviation is 10 s, CV is 0.10 and the wall-time ratio is about 1.222. Both pass. Keep per-run output tokens next to times so a reader can see behavioural variation. Exclude the separately labelled soak from this distribution.

### 4. Sustain near-full context

Use one real, tool-using omp workload on the same configuration, declared in the series plan. Record its prompt and workspace hashes, profile, initial context and run ID. It must exercise the task-1 viewer and finish with the same app gate. A long real working session can supply the context. Do not use trace replay, synthetic token padding or a sequence of short runs. The soak is a separate observation even if it happens to have an ordinary task-1 duration.

1. Define a qualifying request as one with **235,930–262,144 prompt tokens**, inclusive, counted per request with the pinned tokenizer or reported prompt usage (cached tokens included). This is at least 90% of the configured 262,144-token context. Record the count and source. The margin allows responses and tool calls near the capacity that the council identified as untested.
2. Begin the window at the start of the **first qualifying request**. Observe **two continuous hours** on the same engine. At least **90% of those 7,200 seconds** (6,480 s) must overlap qualifying in-flight requests. Compute the union of their request intervals clipped to the window, including prefill and decode, with overlapping subagents counted once. Use joined request start/end and prompt-count evidence from RFC-0006. A peak context value or a server left idle for two hours cannot establish coverage. Two hours exercises the council's multi-hour failure case. The 10% allowance leaves time for real tool calls. [Council, evidence gaps](../docs/council/2026-11-28-v0-council.md)
3. Keep the full run and the window's raw samples, request intervals, context counts, cache and KV peaks, compactions, time split, event deltas and exclusivity evidence. Require the zero-event rule for the whole soak run. Let the agent finish naturally. The two hours are a minimum exposure for the verifier, never an agent time limit. A healthy run ending before the window qualifies leaves the soak **unproven**. If measurement fails, mark it inconclusive. A known event or failed gate fails the series.

### 5. Series log and verdict

Record series ID, start/end times and reason, declared N, operator, ordered run IDs and rerun links, engine instance and restart approvals, task and hidden-set hashes, gate version, system/config/time keys, omp/profile and engine/patch hashes, sandbox and toolchain digest, driver, hardware-role aliases, limits and any competing workloads or maintenance. Include environment changes and idle/warm-up evidence. Link the manifests and raw event evidence. Show every end state, gate verdict, time, output count, missing reason, the five event totals, both spread calculations and the soak coverage. Keep unsuccessful and interrupted series alongside successful ones.

Pass only when the full declared consecutive block, both spread limits, all zero-event checks and the soak pass in one series. An observed violation fails. Insufficient exposure or missing required evidence leaves stability unproven. Only passing series may carry the stability claim.

## What ships it

A series log links at least three consecutive gated task-1 records and one qualifying soak, with the same pins and uninterrupted engine identity. A reader recomputes CV, both ratio conventions, soak coverage and all five zero counts. Show on a retained failure or test record that one nonzero event breaks the block and that a missing counter prevents a pass. Link the separate RFC-0003 relay-drop smoke evidence when available. W1 recorded the final live drop test as pending. An induced outage belongs to that smoke test, outside the stability series. [W1 runner report §6](../docs/reports/2026-11-28-w1-runner-go-report.md)

## Comparability note

The stability verdict describes one task, configuration, gate, exposure and uninterrupted series. Keep series IDs separate across restarts and upgrades, even when a recorded time key repeats. Fix N and soak rules for comparisons. A new spread limit or exposure definition needs a labelled verdict under its own rule. Private bubblewrap results retain their RFC-0005 label.

## Dissent

- **delivery** is stricter on N and different on preemptions: "RFC-008 Stability bar (needs 005): N≥5 runs with 0
  server crashes or OOMs, preemptions reported, CV and p90 of wall time, and a soak run."
- **dissent**: "S-4: stability means 3 consecutive real runs with 0 preemptions, engine restarts and relay drops."
- **product**: "Stability means zero crashes or preemptions and a stated spread limit."

## Open questions

Can a real tool-using session sustain the required context and time on the patched nightly? Does the host stay stable through a whole campaign, and how does omp end after a mid-stream relay drop? The series log, soak and separate relay smoke test supply the evidence.

## References

- Stability, repeats, hardware headroom and host drift. [Council, 0.2 synthesis and lenses](../docs/council/2026-11-28-v0-council.md) · [STATE, First objective](../STATE.md#first-objective-the-owners)
- Failure attribution, telemetry and the real-run gate. [RFC-0003](0003-clean-room-run-protocol.md) · [RFC-0006](0006-process-and-serving-telemetry.md) · [RFC-0008](0008-app-gate-v1.md) · [RFC-0009](0009-serving-tuning-protocol.md)

## Clarifications at acceptance (2026-11-29)

- **Section 4, soak floors.** A qualifying request has at least **75%** of the configured model length in prompt
  tokens (196,608 at 262,144). The window is **two hours** from the first qualifying request; qualifying in-flight
  requests must cover at least **50%** of it (3,600 s); and at least one request must reach **90%** (235,930). Every
  other section 4 rule stands. Reason: real tool time and harness compaction sit between requests, so the drafted
  90%-context and 90%-coverage floors are not known to be reachable by any real omp session, and a soak no real
  workload can meet would block the stability claim forever. The council's concern (a multi-hour run near full KV)
  is still exercised. Log the context profile of the first soak attempts; a stricter floor is a later clarification
  backed by those logs.
- **Spread limits.** CV <= 0.10 and max/min <= 1.25 stand as proposed. RFC-0010 ships on a complete series log,
  pass or fail; a failed series means the stability claim is not made, not that the RFC is unshipped.
