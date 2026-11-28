# RFC-0009: Serving tuning protocol

- **Status:** Accepted (2026-11-29, lmark Lead under the owner's delegation; the owner can veto)
- **Version:** lmark/0.2 "Fast and stable"
- **Prerequisites:** RFC-0006, RFC-0008
- **Decision:** 4 (real end-to-end runs in the first speed loop)

## Summary

Time real task-1 runs under one serving change at a time. The headline for each configuration is the median end-to-end completion time of gated runs. Keep the candidate only when the gain exceeds observed variation and both output volume and gate pass rate hold up.

> "Change one knob at a time. Knobs that keep outputs identical (batched tokens, async scheduling, CUDA graphs, prefix cache, relay route) keep the system row. Output-changing knobs (quantisation, KV dtype, reasoning effort, speculative decoding until shown lossless with tool calls at 256k) create a new row. A change is kept only if the median end-to-end completion time over N>=3 gated runs (target 5) improves by more than the measured run-to-run spread, with no drop in output tokens or gate pass rate."

[Council synthesis, 0.2](../docs/council/2026-11-28-v0-council.md)

## Motivation

Ten small omp tasks finished in ten attempts, with a median of 64 s, roughly 40 output tok/s and a 91% prefix-cache hit rate. Across two tasks, output ranged from 732 to 4,912 tokens (6.7×). The reported one-stream async-scheduling difference was about 6%. Neither observation measures variation on repeated task-1 builds. The council cited METR treating 10–20% gaps as noise and AA measuring serving speed on fixed workloads. Task-1 repeats establish the relevant spread here. [First objective](../STATE.md#first-objective-the-owners) · [Council, synthesis (k) and dissent](../docs/council/2026-11-28-v0-council.md) · [Prior art §§1e and 4](../docs/research/2026-11-28-prior-art.md)

## Specification

### 1. Declare two arms before running either

Use one baseline and one candidate. Record the field, both values, expected bottleneck, class in §2 and the intended sample size. Run the exact task-1 prompt in clean omp sessions with the same brand subset, hidden-set hash, sandbox, hardware, limits, gate and watchdog. Pin the runner, omp binary/profile, engine build and patch set except for the one named intervention. Record effective settings and their source. Set the same initial cache/warm-up policy for both arms and record each arm's initial cache state. Keep the engine exclusive while timing. Use real agent turns and tool calls. As the council put it, “End-to-end completion time stays the headline.” Decision 4 excludes trace replay from the first loop, including as a screening or acceptance step.

Start from the measured serving setup when it is the registered baseline: Inkling-2-Mini NVFP4, BF16 KV, model length 262,144, 16 sequences, 5,600,000,000 KV bytes (277,692 tokens), batched tokens 1024, async off, prefix caching on, Inkling tool and reasoning parsers. Read back actual settings before each arm. A different setting is a new baseline. [STATE, First objective](../STATE.md#first-objective-the-owners) · [RFC-0002 §§3–5](0002-run-record-v1.md)

The council set “N>=3 to accept a tuning change, 5 as the target, with the real N set from measured variance”. Target **five system-charged attempts per arm**. At least **three completed, gated runs per arm** are required for any keep. Set equal attempt budgets before looking at the candidate. A pilot's task-1 variance can justify a larger fixed budget or a three-attempt screening pair. Log the pilot, chosen N and rationale. Evaluate once at the declared end. A later larger experiment gets a new ID and fresh arms. This keeps an early lucky median from stopping the experiment. [Council, conflict resolution 5](../docs/council/2026-11-28-v0-council.md)

Schedule comparable blocks with the order recorded in advance. For settings that require a serving-engine restart, **every other user of that engine must be idle and the operator must give the go-ahead before each restart**, including rollback. The runner's guard and an empty running/waiting queue provide evidence of idleness. Record approval and effective config after launch. Every restart ends its speed series. Compare intact predeclared arms from separately identified series for a planned restart, with the same warm-up and initial cache policy. An unplanned restart or configuration drift interrupts the experiment. Preserve it and start a new pair under controlled conditions. [STATE, Next](../STATE.md#next) · [RFC-0010](0010-stability-bar.md)

### 2. Classify the change

The council's rule is “Serving changes that keep outputs identical keep the system row. Output-changing ones (quantisation, KV dtype, reasoning effort, unproven speculative decoding) create a new row.” Dissent's candidates were “async, DSpark at 7 tokens, BATCH, KV bytes, relay vs direct route”. Product wrote, “The owner has already ruled out KV quantisation and Q3.” Keep the actual serving record and time key for both arms.

| Field | Class | How to use it |
|---|---|---|
| `max_num_batched_tokens` (BATCH) | Output-identical | Compare 1024 with one specified candidate. Larger batches at 256k are unmeasured. |
| `async_scheduling` | Output-identical | Compare off with on. The small-workload result leaves the 256k result open. |
| `cuda_graphs`, `prefix_caching` | Output-identical | Change one switch in its own experiment. Report prefill and cache hits. |
| `relay` | Output-identical | Compare an approved relay route with an approved direct route only if isolation, attribution and drop telemetry still hold. Preserve per-run relay identity. |
| `kv_cache_bytes` | Output-changing by default | Capacity differs from dtype. The council names KV bytes as a candidate. It is absent from RFC-0002's identical list, so a capacity change gets its own row pending evidence. |
| `speculative_decoding` | Output-changing until shown lossless | DSpark at seven draft tokens is a candidate on its own row. Reclassification needs evidence of equal output tokens and tool calls with matched inputs, sampling and seeds at 256k on SM89, including arguments and stop reasons. A faster median cannot establish losslessness. |
| `thinking`, `sampling`, `checkpoint`, `engine_version`, `patches` | Output-changing | Record separate rows. Pin effort during serving-only experiments. An engine or omp upgrade also starts a new series. SM89 patch effects on quality are unverified. |
| `quantisation`, `kv_dtype` | Output-changing | **Excluded by the owner:** Q3 weights and KV quantisation. Keep the approved NVFP4/BF16 baseline for this loop. |

Any unlisted change is output-changing until shown otherwise. Record a new row separately even when its result satisfies the keep rule. [RFC-0002 §§4–5](0002-run-record-v1.md) · [Council, product and dissent](../docs/council/2026-11-28-v0-council.md)

### 3. Compute a verdict from the attempt ledger

For each arm, keep every attempted run in start order, with its RFC-0003 end state, charge and `rerun_of`. An infra failure keeps its number and evidence. Its replacement takes a new run number and fills the same budget slot. A system failure consumes a slot. Resolve any verifier-infrastructure failure from documented evidence, show it with the infra attempts, and retain the original build end state. Missing evidence cannot become a success.

- Let **A** be the count of system-charged attempts with a functioning verifier, including broken submissions. Let **P** count those passing `app-gate/1`. Gate pass rate is **p = P/A**. Also report RFC-0008's all-attempt failure rate, infra counts and completion rate (system-charged `done` / A).
- Let **G** contain *all* completed, gate-passing runs in A. For these take `times.wall_s` from prompt delivery through `t_end` (no Prepare, gate or preview), and `telemetry.tokens.output` across the main session and subagents. Use the same token accounting in both arms. Show min, median and max wall time, median output tokens, and individual pairs. For an even N, median is the average of the middle two.
- Require a finished budget, two nonempty denominators, exclusive engine telemetry, positive measured times and measured output counts for every member of G. Missing required telemetry makes the experiment inconclusive. Log the reason and retain those runs.
- For each arm let **m = median(wall_s)**, **s = median(|wall_s − m|)** and **o = median(output tokens)**, all over G. The unscaled median absolute deviation (MAD) is in seconds. Use the larger arm's MAD so a noisy candidate cannot set an easier target by relying on a quiet baseline.

With B for baseline and C for candidate, **keep** exactly when all prerequisites hold and:

```text
|G_B| >= 3 and |G_C| >= 3
m_B - m_C > max(s_B, s_C)
o_C >= o_B
P_C * A_B >= P_B * A_C
```

Use unrounded values. A tie on time gain versus spread rejects. Equal output medians or pass rates satisfy their guard. For example, B times of 96, 100 and 104 s give m = 100 and s = 4. C times of 92, 96 and 100 give m = 96 and s = 4. Even with equal tokens and three passes on each side, a four-second gain equals the spread and is rejected. Mark insufficient N or interrupted evidence **inconclusive**. Mark a completed comparison that misses a numeric guard **reject**. A keep is a tuning decision. RFC-0010 separately establishes stability of the kept configuration.

### 4. Keep the experiment log

Store the plan, series IDs, dates, operator approval reference for each restart, run order, cache policy, field diff, task/gate/hidden hashes, system/config/time keys, host-role aliases and software pins. For every attempt link the immutable record and manifest. Include end state and attribution, gate checks, `wall_s`, output tokens, prefill/decode/tool/idle split, cache hit rate, KV peak, compactions, subagents, preemptions, relay drops, OOMs and restarts. Carry RFC-0006 sources, cross-checks and missing reasons. W2 observed a shared-engine window in which 16 foreign requests made engine counters ineligible. A zero from another workload cannot substantiate a tuning claim. Log all formula inputs, arm summaries, verdict and failed guards. [W2 telemetry report](../docs/reports/2026-11-28-w2-telemetry-go-report.md)

## What ships it

One predeclared one-knob experiment with a full ledger and at least three real gated completions per arm. A second reader can reproduce both medians, both MADs, output guards, pass rates, row classification and decision from the linked records. A measured rejection is valid ship evidence. Show that a failed gate stays in its denominator and a token drop prevents a keep. A keep claimed as stable also needs RFC-0010's evidence.

## Comparability note

Pool repeats only under the same task version, system row, serving block, omp version and time key. The controlled difference between two separately reported arm medians estimates the named intervention. Report the two medians separately across arms, upgrades and restarts. A bubblewrap comparison stays private and unofficial under RFC-0005.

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

## Open questions

How many attempts does measured task-1 variance warrant? What happens to prefill and decode at 150k–256k with batched tokens above 1024 or async enabled? Can DSpark be shown lossless with tool calls at 256k on SM89, and do the SM89 patches change output quality? Keep the conservative row classes until evidence answers those questions.

## References

- Single-run noise, real-run confirmation, knob candidates and the stricter repeat proposals. [Council, synthesis (k), conflicts 3 and 5 and lenses](../docs/council/2026-11-28-v0-council.md)
- Experiment inputs and eligibility. [RFC-0003 §§6–7 and 11](0003-clean-room-run-protocol.md) · [RFC-0006](0006-process-and-serving-telemetry.md) · [RFC-0008](0008-app-gate-v1.md) · [Decision 4](README.md#decisions-2026-11-28)

## Clarifications at acceptance (2026-11-29)

- **Section 3, output-token guard.** The guard is `o_C >= o_B - max(u_B, u_C)`, where `u` is the unscaled MAD of
  output tokens over G, computed like `s`. A literal `o_C >= o_B` rejects about half of the genuine gains of an
  output-identical knob by chance, given the token spread already measured (6.7x on small tasks, synthesis item k).
  The guard exists to catch "faster because it wrote less", which a drop larger than the token spread still shows.
  The gate pass-rate guard stays strict.
