# RFC-0058: Serving-stack equivalence and decode profile

- **Status:** Accepted (2026-11-29)
- **Version:** lmark/0.2 "Fast and stable"
- **Prerequisites:** RFC-0006, RFC-0009, RFC-0010
- **Owner decisions:** 2 (jailed runs), 4 (real task times), 8 (hardware-role aliases). Arca scope approved 2026-11-29.

## Summary

Check the patched NVFP4 serving stack against a higher-precision copy of Inkling-2-Mini before tuning it. Establish a high-effort task-1 baseline, measure where a single decode stream spends its time, then test one serving change at a time. The tuning result is seconds to a finished, gated task-1 build.

## Scope (orchestrator seat, approved by the owner)

After opening the three Dusk Regatta games in his manual comparison, the owner wrote “the inkling result was REALLY BAD”. On speed he wrote “eu preciso que a velocidade melhore tbm... 40tps em duas gpus nao faz sentido”. He approved the order A, B, C, D below. A tests for serving errors. B fixes effort at high. C accounts for decode time at about 8k and 150k context. D starts with DSpark and ends with the all-reduce path.

## Motivation

Task-1 run 1 took **1 h 20 min 12 s** (4,811.8 s) across **119 turns and 145,270 output tokens**, with one compaction. It used medium effort and had the engine to itself. The build host was shared. The council's ten smaller tasks reached about 40 output tokens/s and a 91% prefix-cache hit rate. Neither that rate nor a single build tells us how much time a serving change saves on task 1. [0.1 release record](../releases/lmark-0.1.md) · [Council synthesis, first speed loop](../docs/council/2026-11-28-v0-council.md)

The P1–P4 functional checks exercised normal completion, a stalled agent, a dropped relay and session isolation. On P3 the agent retried for 6.5 minutes before the infra failure, and an end-only serving read lost the model length from the system key. Capture the effective configuration before each check and retain end evidence even on failure. Those smoke checks leave numerical accuracy and long-context decode cost open. [P1–P4 report](../docs/reports/2026-11-29-engine-tests-p1-p4.md)

## Specification

The engine also serves the owner. Work only while his terminals and other engine users are idle. Record the runner's idle guard, empty running/waiting queue and operator go-ahead before each restart, including restoration. Run one GPU workload at a time. Make engine changes only inside the GPU container. Save the agent-serving launch configuration before each check. At its end, including failure, restore it and verify health, model identity, context capacity and effective flags. Reserve an uninterrupted RFC-0010 block and its soak as one check. If the owner needs the engine, close the check, preserve partial evidence and return the service. Each restart starts a new series. Use hardware-role aliases in records. [RFC-0009 §1](0009-serving-tuning-protocol.md) · [Decisions 2, 4 and 8](README.md#decisions-2026-11-28)

### A. Check equivalence before speed

Compare the SM89-patched NVFP4 vLLM build with the Q8 copy of the **same model revision** in the GPU container's model store, or with BF16 if it fits the full check. Use a reference implementation independent of the patches under test. Select one reference before collecting candidate output and keep it across arms. Record the parent checkpoint, both weight digests and formats, engine builds, ordered patch hashes, tokenizer, vocabulary/ID mapping, chat template, special tokens, effective effort and decode settings. A different reference or fixture revision requires a fresh baseline check.

**Freeze the inputs.** Register a private manifest, `inkling-equivalence/1`, before the first comparison. It contains the exact rendered prompt bytes and token IDs, their hashes, the generator revision for long inputs, tests and scoring settings. Both engines receive the same IDs, including the assistant prefix. Use one stream, fresh request state, greedy decoding (argmax, lowest token ID on a tie), fixed seed and identical stop rules. Use explicit high effort for the diagnostic prompts. Use these three groups.

| Group | Fixed prompts |
|---|---|
| Short | One integer calculation, one JSON tool-call argument repair, one code completion and one instruction to copy an identifier verbatim. Include the expected tool schema where used. |
| 8k | Two prompts of 8,192 tokens each. In one, retrieve an early declaration by name after intervening source text. In the other, trace a final function call to its definition in the middle. |
| 150k | The same two questions with 150,000-token inputs. Extend the intervening text with distinct, indexed declarations. Retain the target, question and template in the counted tokens. |

**Score matched positions.** Once per prompt, save the reference's first 64 greedy token IDs, stopping earlier at EOS and counting that decision. At position `i`, feed both engines the prompt and the first `i − 1` *reference* tokens, even after a disagreement. Read normalized next-token log probabilities in natural logs before sampling. Take the reference's five most probable IDs (break ties by ID). Gather the candidate log probability for **each of those same IDs** from its distribution, even when an ID falls outside its own top five.

For each group let `n` be its number of scored positions. Top-1 agreement is the count of matching argmax IDs divided by `n`. Mean absolute logprob difference is the sum of `abs(logp_candidate − logp_reference)` over the five reference IDs at every position, divided by `5 × n`. Keep position-level IDs and values, each prompt's totals, all three group totals and the largest discrepancies. A missing prompt, incompatible IDs or unavailable required logits makes the check inconclusive. A candidate assigning zero probability to a scored reference ID gives infinite error.

The **pilot passes** the numerical check when **each group** has top-1 agreement **≥ 90%** and mean absolute logprob difference **≤ 0.20 nats**, using unrounded values. Top-1 allows some near-tie flips under NVFP4 but flags a changed greedy choice more than once in ten positions. The second limit catches moved probability mass even when the winner holds (0.20 nats corresponds to a factor of about 1.22 in probability). Five IDs sample plausible alternatives and 64 steps sample a short continuation at bounded cost. Separate length groups keep a short-context success from hiding a long-context defect. These are pilot tolerances for the frozen corpus. Any recalibration needs a dated rationale, a new gate revision and fresh comparisons.

**Test generated code.** Freeze the following five standalone function tasks, one prompt and one independent test file each. On each engine generate one solution per task from the original prompt under greedy decoding, with the same template, parser, stop rules and a 2,048-output-token cap per solution. Extract the final function using the pinned parser and run the task's tests offline in the same isolated interpreter. Save output tokens, extracted source, test hashes, exit statuses and failures.

| Function | Its tests cover |
|---|---|
| Parse signed decimal text to integer cents | Zero, negative cents, one fractional digit, refusal of a third digit |
| Merge half-open intervals | Unsorted input, overlap, disjoint ranges, adjacent ranges kept separate |
| Parse a single CSV row | Empty fields, commas inside quotes, doubled quotes, unmatched quote |
| Sort dependencies with a lexical tie-break | Empty graph, diamond, independent nodes, cycle rejection |
| Apply a line splice at a zero-based offset | Insert at start, delete through end, empty replacement, bounds error |

The reference must pass every test on all five tasks for the fixture to qualify. The candidate must also pass **5/5**, including every case. The cap bounds short diagnostics. A truncated or unparsable solution fails its task. A broken test runner leaves the check inconclusive. A candidate **differs** if either numerical bound fails on any group or it fails any qualified coding task. Only a complete passing A opens speed work.

**Localize a difference.** Preserve the first failing build and reference outputs. Bisect the ordered SM89 patch series with buildable prefix checkpoints on the same NVFP4 weights, prompts, forced tokens and tests. At the suspected boundary, revert one patch at a time against the failing build, then reapply it and reproduce the failure. Record the build, patch diff and verdict at every step. An unbootable revert supplies no accuracy evidence. If a prefix cannot run or patches interact, test compatible individual reversions, record dependencies and leave attribution open until a controlled change reproduces it. If no patch explains the difference, retain quantisation and engine differences as possible causes. Stop speed work until the whole gate passes. Repeat A on the effective configuration after **every** D knob.

### B. Establish the high-effort baseline

Register `omp-19.2.1_inkling-2-mini_nvfp4_think-high`. Pin and verify `--thinking high` and the effective request setting. The Inkling template maps high to 0.9 and medium to 0.7. Freeze the task, prompt, brand subset, sandbox, omp profile, limits and effective serving configuration. Obtain **N ≥ 3** fresh, completed, app-gated task-1 runs under RFC-0003. Record all attempts, time bounds, tokens and medians. Keep all six end states and their attribution. A system failure consumes a slot. An infra failure keeps its record and gets a new numbered `rerun_of` if retried. Preserve medium run 1 as 0.1 history. Only high-effort runs may form the two arms of a D comparison. [RFC-0028 clarification](0028-roster-and-budget.md#clarification-2026-11-29-inkling-effort-is-high) · [Run protocol](0003-clean-room-run-protocol.md)

### C. Attribute single-stream decode time

At about 40 tokens/s, a decode step costs about **25 ms/token**, roughly **8 times** the estimated memory-bandwidth floor for about **3B active parameters on 2 × 288 GB/s**. This estimate motivates the measurement. Capture one stream at both 8,192 and 150,000 prompt tokens on B's configuration, with its full context limit. Use the function-tracing prompt from each length group in A. Pin the prompt IDs, warm-up and cache state and record the actual starting context at the first measured step. Mark prefill end and successive token-ready boundaries inside the engine. Measure the same consecutive complete decode intervals after the first token in each pass. Save up to 64 intervals, ending earlier at EOS. A request with no complete interval leaves that context unmeasured. Exclude prefill and first-token latency and report both separately.

Use NVIDIA Nsight Systems inside the container to collect a common CUDA, NVTX and OS-runtime timeline from the scheduler and both GPU workers. Mark decode step, layer, collective, sampler and scheduler ranges. Correlate launches, waits, host-staged copies and kernels across ranks to each emitted token. For each length, report elapsed ms/token and percentage of elapsed time for:

- Emulated FP4 mixture-of-experts compute kernels on Ada.
- The expected 48 tensor-parallel all-reduces per token across PCIe host bridges without peer-to-peer. Verify the observed count and show bytes and exposed wait time.
- Expert-parallel dispatch and combine traffic, including host staging.
- Sampling and token selection.
- CPU scheduler work with async scheduling off, and other CPU work on the decode path.

Follow the dependency that delays the next token-ready boundary. Count overlapping activity once on that critical path. Show attention/other GPU work, idle gaps and unresolved intervals as separate residuals so each token's elapsed breakdown sums to its wall interval. Report raw busy durations per rank separately for inspection. Record ambiguities rather than assigning a host wait on an all-reduce to both CPU and TP.

For each context, bracket the profiled request with identical unprofiled diagnostic requests. Record token IDs and counts, interval mean and median and the profiler slowdown as `100 × (traced mean ms/token / mean of the two untraced means − 1)` percent. Compare the same decode positions across passes. Mark unmatched windows or unavailable counters and explain any timing distortion. Archive the raw trace, tool version and options, engine/patch and fixture hashes, warm-up policy, untraced timings, step-to-range mapping and per-context breakdown. Missing attribution leaves the profile incomplete. These instrumented and control passes are diagnostic only. RFC-0006 supplies the wall-time split for timed task runs. [Telemetry and exclusivity](0006-process-and-serving-telemetry.md)

### D. Compare one serving change at a time

Declare each pair before its first run. Keep task-1 inputs, high effort, hardware, engine and cache policy fixed except for the named field. Preserve BF16 KV and at least **256k (262,144 tokens)** of usable context per request on every arm. Verify the effective model limit and KV capacity, including draft reservations. A launch flag alone cannot establish usable capacity.

| Order | Named intervention and control |
|---|---|
| 1. DSpark | Off versus on with **7 draft tokens**, already in the launch script and never used in an agent run at the time of the proposal. Give DSpark a new system row until matched outputs, tool calls, arguments and stop reasons demonstrate losslessness at 256k on SM89. Check A on the actual speculative output path as well as its target-model logits. |
| 1a. KV offload if needed | If the drafter leaves less than 262,144 tokens, record that capacity failure and skip timing that configuration. Compare offload off/on with DSpark **off** at full capacity, then compare DSpark off/on with the **same** qualifying offload setting. CPU RAM is allowed, as is NVMe. Test each placement separately. Treat placement or a capacity change as output-changing pending evidence. |
| 2. Async scheduling | Compare off with on against the current qualifying baseline. Keep KV placement, capacity requirement and prefill chunk fixed. |
| 3. Prefill chunk | Compare the current **1024** batched tokens with one larger, predeclared value. Keep scheduling fixed. |
| 4. All-reduce path | Compare the current TP collective with one named container-supported alternative. Keep topology and EP fixed. If it needs a host or driver change, record it as unavailable. |

For each feasible candidate rerun A before timing. Use RFC-0009's output-identical class for async and batched tokens. An unlisted all-reduce change gets its own row pending evidence. For a DSpark check, compare its emitted greedy token IDs to the same-build non-speculative target on matched prefixes. A mismatch here fails the DSpark greedy check even if the target logits pass. The separate 256k tool-call proof governs row identity.

Use two predeclared, separately identified arms with equal attempt budgets (target five each) and **at least three completed, gated runs per arm**. Time real task-1 builds from prompt delivery to RFC-0003 end. Report each arm's median, min, max, output-token median and gate pass rate. Keep all attempts in the RFC-0009 ledger. Apply its accepted guards on unrounded values:

- The baseline median time minus the candidate median must exceed the larger arm's unscaled median absolute deviation (MAD) in seconds.
- The candidate's median output tokens must be at least the baseline median minus the larger output-token MAD. Its gate pass rate must equal or exceed baseline.
- Record the RFC-0009 verdict (keep, reject or inconclusive) and the RFC-0010 stability result separately. Promote only a candidate that passes A, earns a keep and passes stability. A failed gate, missing observations or insufficient N cannot yield a promotion.

Schedule RFC-0010 for each measured arm. To pass, it needs the declared consecutive gated runs and the real two-hour soak on the same uninterrupted engine instance. Require zero crashes, OOMs, preemptions, relay drops and restarts, sample CV ≤ 0.10 and worst/best time ≤ 1.25. Apply the accepted soak floors: qualifying requests at ≥ 75% of model length, their union covering ≥ 50% of the window, and at least one request at ≥ 90%. Record failed blocks and missing evidence. A failed stability series can document the experiment. [RFC-0009 and its output-token clarification](0009-serving-tuning-protocol.md) · [RFC-0010 and its soak clarification](0010-stability-bar.md)

## What ships it

The internal 0.2 report links the frozen A manifest, both distributions' scored values, per-task test outcomes and patch-isolation evidence for any failure. It links the B baseline's ordered records, both C traces, their overhead measurements and the per-token accounting. It lists **every** D arm in order, including rejected, infeasible and interrupted arms, with the control, single changed field, row class, series IDs, effective capacity, A result, run ledger, timing and token guards, stability evidence and verdict or reason it could not run. Include the idle, restart and restoration records. A reader can recompute the gate, time split, overhead and every measured verdict from these artifacts.

## Comparability note

Pool repeats only within the same task version, system row, serving block, omp version, time key and uninterrupted series. Compare registered baseline and candidate medians as separate arms. A passing pilot establishes agreement within its tolerances on its fixture. RFC-0009 requires separate evidence of output identity to reclassify a knob. Diagnostic tokens/s and 0.1 medium run 1 contribute no times to the high-effort comparison. Jailed results stay private and unofficial. The 0.2 speed series carries no score.

## Dissent

Added after the council synthesis.

## Open questions

Which differences, if any, trace to the SM89 patches? How much of the 25 ms estimate is exposed collective time at each context? Can seven-token DSpark retain full context and tool-call identity and improve gated task-1 time? The gate, traces and experiment ledger supply the answers.

## References

- [RFC index and delegated decisions](README.md) · [Council synthesis](../docs/council/2026-11-28-v0-council.md)
- [Run protocol](0003-clean-room-run-protocol.md) · [Serving telemetry](0006-process-and-serving-telemetry.md) · [App gate](0008-app-gate-v1.md)
- [Serving tuning protocol](0009-serving-tuning-protocol.md) · [Stability bar](0010-stability-bar.md) · [Roster and effort](0028-roster-and-budget.md)
- [Task-1 run record](../releases/lmark-0.1.md) · [P1–P4 functional checks](../docs/reports/2026-11-29-engine-tests-p1-p4.md)

## Clarifications at acceptance (2026-11-29)

Accepted by the lmark Lead under the owner's delegation (owner veto stands); the owner approved the plan itself
("go ahead", relayed by the orchestrator seat seat-8f5c69).

- **Pilot thresholds.** Top-1 agreement of at least 90% and a mean absolute logprob difference of at most 0.20 nats
  per length group, and five coding tasks passing on both engines, are uncalibrated pilot values. The first gate run
  records the measured spread; a change of threshold after that is a versioned clarification, never a silent edit.
- **Order is binding.** No speed arm (D) runs before (A) passes, and (A) reruns after every arm that changes the
  serving stack. A failing (A) stops speed work until the patch at fault is found.
- **Engine windows.** Engine work starts only while the owner's terminals are idle, keeps one GPU workload at a time,
  changes nothing outside the GPU container and restores the agent-serving engine afterwards.
- **First gate run (W38, 2026-11-29, `inkling-equivalence/1`): (A) did not pass.** Reference: UD-Q8_K_XL GGUF on
  llama.cpp b12774 (FP16 KV), independent of the SM89 patches. Top-1 agreement passed in every group (short 256/256,
  8k 127/128, 150k 127/128). Mean absolute logprob error failed in every group (0.212, 0.281, 0.285 nats against
  0.20); the largest single gap was on a far-tail reference token (-19.5 vs -30.9 nats). The coding fixture did not
  qualify: the reference hit the 2,048-token cap on three of five tasks at high effort (Q8 2/5, NVFP4 3/5).
  Patch isolation: every bootable single reversion (patches 3, 4 and 6) reproduced the candidate's 512 argmaxes,
  2,560 logprobs and coding tokens exactly; patches 1, 2 and 5 are needed to boot on SM89, so they give no accuracy
  evidence. No patch explains the difference; quantisation and engine differences remain the open causes. Speed
  work (D) stays stopped. The agent-serving engine was restored and verified (same argv, patches and config digest,
  `max_model_len` 262144). Report `docs/reports/2026-11-29-w38-equivalence-gate-report.md`.
- **Patch 5 is not vision (correction, 2026-11-29).** Patch 5 (`vllm/models/inkling2/nvidia/ops/conv_mix.py` and its
  `conv_mix.cu` kernel) runs inside the language model on every decoded token. Its revert does not boot on SM89, so
  its effect on accuracy is untested; with patches 1 and 2 it is the part of the patch set W38 could not isolate.

## Gate revision 2 (`gate/2`, published 2026-11-29, before any gate/2 measurement)

Decided by the orchestrator seat seat-8f5c69 with Gemini 4 Neon as approver, under the owner's delegation
(`~/lmark-notes/decisions/2026-11-29-rfc0058-gate2.md`). gate/1's FAIL above stays on record unchanged,
with its artifacts. Every value in this section was fixed and committed before the control ran and before any
gate/2 number was computed from the candidate's existing results. A change after that is gate/3.

**Inputs.** The eight numerical prompts, their token IDs and the frozen reference rows of `inkling-equivalence/1`
(`reference.json`, SHA-256 `1481a82dfbeb6b7c6308e27d5b38b6e524c32a2c3d2731c16a7412e7c1b586ed`) are reused as they
are; Q8 is not re-run on them. The candidate's gate/1 rows (`candidate.json`, SHA-256
`7b088249b3defa439b39f02b230cef53917a118b182cc6e3e68a653c312583d6`) are rescored, not regenerated, as long as the
agent-serving stack's argv, patch digests and config digest still match gate/1's.

**Metric.** At each scored position, let `p1..p5` be the reference probabilities of its five reference IDs and
`q1..q5` the candidate's (or control's) probabilities of the same IDs, `r_p = max(0, 1 - sum p)` and
`r_q = max(0, 1 - sum q)`. The 6-bin coarse-grained KL is `sum_k p_k ln(p_k / q_k) + r_p ln(r_p / r_q)`, natural
logs, `0 ln 0 = 0`, and infinite when a bin with positive reference mass gets zero candidate mass. It is never
negative and it counts mass that leaves the reference top five. Per group (short, 8k, 150k) report the mean, p95
and max over positions, the five largest positions with their IDs, and top-1 agreement.

**Control.** `Inkling-2-Mini-UD-Q4_K_M.gguf` from `unsloth/Inkling-2-Mini-GGUF` at revision `8078d149` (the same
revision and tokenizer as the Q8 reference), 16,610,544,608 bytes, SHA-256
`78fcedcf93c5d1bfe83e225513b71392bb52259be0eaa5f8899c856a2e5834ae`, served by the same llama.cpp b12774 adapter
and settings as the reference (FP16 KV, rolling sliding-window cache, 64-token prefill chunk, 36:64 split if it
fits, else the smallest split that fits, recorded). A digest mismatch voids the control. The control is scored
against the same frozen reference rows with the same metric.

**Pass rule, per group, all required.**
1. Top-1 agreement of the candidate at least 90%.
2. Relative: `mean_KL(candidate) <= mean_KL(control) + M` with **M = 0.02 nats**.
3. Absolute ceiling: `mean_KL(candidate) <= 0.10 nats`, whatever the control scores.

M and the ceiling are pilot values with these reasons: NVFP4 and Q4_K_M are both 4-bit formats, so NVFP4 should be
no worse than an ordinary 4-bit GGUF of the same parent, and 0.02 nats leaves room for two different 4-bit schemes
on two engines; the coarse-grained KL is never larger than the full-vocabulary KL, and published full KL for
4-bit K-quants against 16-bit weights sits well under 0.10 nats, so a mean above 0.10 marks a degraded stack even
if the control is also poor. p95 and max are reported, not gated; a max of infinity (zero mass on a reference bin)
fails the group.

**Coding.** Same five frozen tasks and tests, greedy, same template, parser and stop rules, cap raised to **8,192**
output tokens per solution. The Q8 reference runs first and must pass 5/5 for the fixture to qualify; only then the
candidate runs and must pass 5/5. If Q8 does not qualify, the coding check and A are inconclusive (A does not pass)
and the lead decides the next fixture revision before anything else runs.

**Verdict.** A passes under gate/2 only when all three groups pass and the coding check passes. Engine windows keep
every W38 guardrail: one GPU workload at a time; the owner's terminals idle and no lmark run live at each window
entry; zero running and waiting requests; the agent-serving engine restored after every window and verified by
argv, patch digests, config digest and `max_model_len` 262144.

**B and C meanwhile.** (B) and (C) may run before gate/2 passes, one GPU workload at a time and never overlapping
the gate/2 windows, each under the same guardrails, and every result from them is tagged **provisional** until A
passes under gate/2. (D) stays stopped until A passes.

### gate/2 result (W45, 2026-11-29, window 17:46-19:51 UTC): inconclusive; numerically failed as written

- Control pinned and verified (`78fcedcf...`); control mean 6-bin KL 0.0016 / 0.0015 / 0.0022 nats (short/8k/150k),
  top-1 equal to NVFP4's in every group (256/256, 127/128, 127/128).
- NVFP4 scored infinite in every group, from a defect in this spec: at 207 positions (94/64/49) the candidate's five
  recorded probabilities sum to at least 1 by float rounding (e.g. 1.000000000011905) while the reference keeps a
  positive residual (e.g. 4.67e-12), so `max(0, 1 - sum q)` gives zero candidate mass and infinite KL. Under the
  rules as published every group fails; that verdict stays on record. No finite NVFP4 KL was computed.
- Coding fixture did not qualify at 8,192: Q8 passed 4/5 (cents hit the cap again), so NVFP4 coding was skipped.
- The agent-serving engine was restored and verified (argv, six patch digests, config `f3c768c1...`, 262144).
- Any fix of the residual bin or the fixture is gate/3, to be decided and published before any rescoring.
  Report `docs/reports/2026-11-29-w45-gate2-report.md`.
- The defect that gave NVFP4 infinite KL was in the gate/2 spec as jointly decided (orchestrator seat seat-8f5c69 with Gemini 4
  Neon, written into this RFC by the lmark Lead). gate/2's verdict stays on record verbatim.

## Gate revision 3 (`gate/3`, published 2026-11-29, before any gate/3 scoring)

Decided by the orchestrator seat seat-8f5c69 with Gemini 4 Neon as approver, under the owner's delegation; followed verbatim from
`~/lmark-notes/decisions/2026-11-29-rfc0058-gate3.md`. gate/3 is the **last metric revision allowed**
on the frozen `inkling-equivalence/1` rows (`reference.json` `1481a82d...`, `candidate.json` `7b088249...`).
Before scoring, the live NVFP4 argv, patch digests and config digest must still match gate/1.

**(a) Numerical, offline, first.** Same six bins as gate/2, with these changes:
1. Validity guard on both sides, fixed and independent of tau: the five recorded probabilities must sum to at most
   `1 + 1e-5`; a position over it is invalid and fails its group.
2. Residual `r = max(0, 1 - sum)` on each side, then the floor **tau = 1e-6 on the residual bin only**:
   `r' = max(r, tau)`. The five reference-token bins are never floored: positive reference mass on a token with zero
   candidate mass is still infinite and fails the group.
3. Renormalise each side's six bins to sum 1, then `KL = sum p ln(p/q)`. Any NaN or infinity left fails the group.
4. The Q4_K_M control is rescored with the identical formula; its mean should move negligibly (a material shift is a
   red flag, reported). Pass rule per group unchanged: top-1 >= 90%, `mean_KL(NVFP4) <= mean_KL(Q4) + 0.02`,
   `mean_KL(NVFP4) <= 0.10`.
5. Reported, not gated: the same table at tau 1e-9 and 1e-4 (the verdict comes from 1e-6 alone, and any verdict flip
   across the three is flagged); per group, the count of positions floored on both sides (`r_p < tau` and
   `r_q < tau`) and floored on the candidate side only (`r_p >= tau`, `r_q < tau`), with the largest `r_p` among the
   latter; mean, p95 and max per group.
If (a) fails, gate/3 fails and no GPU window is spent on (b).

**(b) Coding, only if (a) passes.** Before any window, read the cents transcript in the saved `q8-coding.json` and
confirm the 8,192-token cap came from a thinking loop on the prompt, not a stop-token, template, EOS or
sliding-window defect; if it is a harness defect, stop and fix the harness. Cents is recorded as **disqualified:
reference hit the 8,192 cap**, with its diagnosed failure mode. The four tasks Q8 passed (intervals, csv,
dependencies, splice) are pinned as the 4/4 coding gate for Inkling-2-Mini, D-knob reruns of A included, without
re-running Q8. The ">= 4 of 5 qualify" fallback applies to `inkling-equivalence/1` only; fixture-v2 restores the
strict 5/5 reference bar before the next model. One exclusive W38-guarded window, serialised with B and C: NVFP4 on
all five tasks, greedy, 8,192 cap, one attempt per task, no reruns, same template, parser and stop rules; NVFP4 must
pass 4/4 qualified tasks; cents runs in its own slot, reported only.

**Verdict.** A passes only when (a) passes in all three groups and (b) passes 4/4. B and C stay provisional and D
stays stopped until then.

### gate/3 result (W47, 2026-11-29): (a) PASSED; (b) not measured, harness defect before generation

- Live stack matched gate/1 (argv, six patch records, config `f3c768c1...`). Numerical, tau 1e-6, every group
  passes: NVFP4 mean KL 0.00082 / 0.00158 / 0.00115 nats (short/8k/150k) vs Q4 0.00156 / 0.00148 / 0.00225; max
  0.018 / 0.032 / 0.036; top-1 256/256, 127/128, 127/128; no invalid position; no verdict flip at 1e-9 or 1e-4; Q4
  moved by at most 4.5e-7 nats from gate/2. Candidate-only floored positions: 0 / 2 / 0 (largest Q8 residual 1.8e-6).
- Cents audit: a thinking loop (a 16-token cycle from output token 1,505 to the cap), no stop, template, EOS or
  sliding-window defect. Cents is **disqualified: reference hit the 8,192 cap (thinking loop)**.
- The coding window (20:06:53-20:07:41 UTC) ended at the first request: vLLM returned HTTP 400 because the runner put
  `gate/3` (a slash) into `cache_salt`. Zero tokens were generated and no test ran; the engine was restored and
  verified. Fixed in the runner (`gate-3`, with a request-boundary test).
- **Lead ruling.** A request the server refused before generation is not an attempt: no output exists to keep or
  discard. One new exclusive W38-guarded window runs (b) exactly as gate/3 says (all five tasks, greedy, 8,192, one
  attempt each, cents in its own slot, 4/4 required), with the fixed runner and nothing else changed. A second
  harness failure stops (b) and goes to seat-8f5c69.

### gate/3 (b) result (W48, 2026-11-29, window 20:12:53-20:19:32 UTC): **A FAILS under gate/3**

NVFP4 passed 3/4 qualified tasks in one attempt each: intervals (673 tokens), dependencies (1,685) and splice
(1,018) passed; csv reached the 8,192-token cap before EOS (Q8 finished it in 2,272) and its test did not run. Cents,
reported only, also hit the cap. With (a) passed and (b) at 3/4, A fails. gate/3 was the last metric revision on
these rows, so this verdict is final for `inkling-equivalence/1`. D stays stopped; B and C stay provisional. The
engine was restored and verified (argv, launch digests, unit environment, config `f3c768c1...`, six patch records,
262144). Report `docs/reports/2026-11-29-w48-gate3-coding-report.md`.

## After gate/3: the road to D (decided 2026-11-29)

Decided by the orchestrator seat seat-8f5c69 with Gemini 4 Neon as approver, under the owner's delegation; followed verbatim from
`~/lmark-notes/decisions/2026-11-29-rfc0058-after-gate3-d.md`. Option (1), approved with changes.
The lead's W47 ruling (`bfd07a5`) is ratified and W48's gate/3 FAIL (coding 3/4) is final.

- (B) and (C) continue as **provisional**, one GPU workload at a time under the W38 guardrails.
- **D stays stopped, with no provisional D arms**, until three pre-D gates clear, built while B and C use the GPU:
  1. **Transcript audit (zero GPU).** csv and cents in the saved `q8-coding.json` and `nvfp4-coding.json`: the first
     token where they differ, the loop period and start, and whether it is a thinking loop or corruption. Corruption
     or a harness bug makes (2) the main track. Optional, NVFP4 only: its top-1/top-2 margin and the rank it gives
     Q8's token around the first difference, and a prefill-vs-decode logit check; `q8-coding.json` holds no
     logprobs, so Q8 is swapped in only if NVFP4 strongly rejects Q8's token despite passing the op test.
  2. **Patch 5 op test.** `conv_mix.cu` against a pure-PyTorch reference, on captured activations and synthetic edge
     cases, covering prefill, chunked prefill and multi-step single-token decode state updates past the 1,024-token
     sliding-window boundary. gate/3 (a) scored only `max_tokens=1` requests, so the decode path was never tested,
     and every NVFP4 task that passed ended by 1,685 tokens. A genuine kernel mismatch makes (2) the main track.
  3. **Fixture-v2, pre-registered and committed before NVFP4 runs.** At least 8 coding tasks, keeping the four
     qualified tasks of `inkling-equivalence/1` including csv; 3 to 5 seeds each, at least 30 trials per arm; pinned
     recommended sampling, high effort (0.9), 8,192 cap; an exact loop-or-cap detector; a Q8 qualification bar (pass
     rate floor, loop ceiling, per-task solvability); relative and absolute NVFP4 bars for pass rate and loop rate. A
     fixture-v2 FAIL keeps D stopped and makes (2) the main track.
- Once 1-3 clear, each D knob's re-gate is defined before timing: gate/3 (a) plus fixture-v2 against the frozen Q8
  baseline, plus the deterministic greedy token-ID match against non-speculative NVFP4 for D1 (DSpark).
- Every D result carries the label **"NVFP4 + SM89 patches; RFC-0058 A failed under gate/3, coding 3/4; D cleared
  via Patch 5 op-test + fixture-v2"** and is never presented as Inkling-2-Mini reference quality. Anything outward
  needs the owner's typed word.
- For the owner: this stack is his daily 262,144-token serving engine; a loop guard in serving is his decision.

## Fixture v2 (pre-registered 2026-11-29)

**Pre-registered by the lmark Lead under the owner's delegation, committed on main before any fixture-v2 Q8 or
NVFP4 collection.** Manifest SHA-256 `9bd1bb31487e95f1ec76f6ce1b7e176dfb4278693b072fada5cb9be3d88b2d95`
(`tools/equivalence/fixture-v2/manifest.json`). The model's files name no recommended sampling: temperature 1.0 comes
from its generation config and top-p 0.95 is the lead's pinned choice, both fixed here. Drafted by W51b
(`docs/reports/2026-11-29-w51-fixture-v2-report.md`).

This is the coding portion of `inkling-equivalence/2` for pre-D item 3. The lead must commit this specification
and the digested fixture on `main` before any fixture-v2 NVFP4 run. Freeze them before collecting Q8 as well.
A change to the inputs, settings, detector, or bars requires a new fixture revision and a fresh Q8 baseline.

### Inputs and collection

- The [manifest](../tools/equivalence/fixture-v2/manifest.json) freezes eight prompts, rendered UTF-8 bytes, token IDs,
  function names, independent test files, and SHA-256 digests. The intervals, CSV, dependencies, and splice prompts,
  IDs, and tests are byte-for-byte from `inkling-equivalence/1`. The four new fictional tasks cover first-fit crate
  packing, one simultaneous lantern-grid update, dispatch-ledger aggregation and ordering, and archive-path
  normalization.
- Each task has five distinct, preassigned seeds, for **40 slots per arm**. Use the listed task and seed order and
  pair arms by task and seed. Use the same frozen prompt IDs, one stream, isolated request state, a fresh RNG seeded
  per slot, and the same effective stop rules. The seed is a reproducible slot identifier across engines, whose
  PRNG outputs can differ. Use the same 40 slots against the frozen Q8 results for D re-gates.
- Pin **temperature 1.0 and top-p 0.95**, sampling enabled, with top-k and min-p disabled, repetition penalty 1,
  and zero presence and frequency penalties. Scale logits by temperature before nucleus sampling. The saved
  [Thinking Machines Lab model card](https://huggingface.co/thinkingmachines/Inkling-2-Mini) has no temperature
  or top-p recommendation. Its accompanying [generation config](https://huggingface.co/thinkingmachines/Inkling-2-Mini/blob/main/generation_config.json)
  sets sampling and temperature 1.0 and omits top-p. Temperature 1.0 preserves the checkpoint's default scaling.
  Top-p 0.95 is this fixture's proposed cutoff to limit the low-probability tail while retaining variation across
  seeds. The local source digests are in the manifest.
- Use the gate/1 Inkling template with `reasoning_effort="high"` (0.9) and the assistant prefix. Use the same
  `python-ast/1` final-function parser and isolated CPython 3.12 interpreter on both arms. The only stop token
  is EOS 200006, with no stop strings or minimum output. The 8,192-token budget includes thinking, final text and
  EOS if emitted. The active serving window follows the W38 guards.
- Before collecting Q8, verify the fixture digests and replay the committed prompts using
  `verify_fixture.py --model-dir <pinned-local-model-directory>`. Run the offline interpreter's isolation preflight.
  Verify the Q8 vocabulary mapping and a working
  sampled request path on both adapters, including sampling parameters, per-request seed, retained EOS and length
  handling. The old Q8 gate adapter generates greedily and needs a sampled path before it can collect these slots.
- Save the main commit, fixture digest, model revision, weights, vocabulary, builds, effective settings, attempts,
  raw token IDs including EOS, decoded text, stop evidence, detector result, extracted source, test digest, and
  interpreter result per slot. Freeze the complete Q8 evidence and its digest before collecting NVFP4.
  An infrastructure or harness failure that prevents a valid observation leaves the arm inconclusive. Preserve
  the failed attempt. A request refused before generation may be resubmitted at the same slot after correcting
  the harness. Each slot retains the first output it starts. A passing arm requires all 40 valid observations.

### Completion and scoring

Run [the detector](../tools/equivalence/fixture-v2/detector.py) on the raw generated token IDs. Require a nonempty
sequence within budget with EOS only at the end if present. No EOS at exactly the budget is a **cap**. EOS in
the last budget slot counts as a stop. An early end without EOS or malformed IDs leaves the slot without a
valid observation.

For repetition, exclude the final EOS and take at most the last **1,024 payload tokens**. Find the smallest
integer period `p >= 1` with a suffix of length `max(64, 8p)` in that window whose token at each offset from
`p` onward equals the token `p` positions before it. This requires eight complete cycles and at least 64
repeated-span tokens, and allows a partial cycle at either end of the reported run. The maximum detectable
period is 128. The exact comparison captures sustained short cycles and avoids counting brief repeated
syntax or a repeated span that the completion moved past. Extend the selected period back to its first mismatch
for reporting and save its one-based starting token. A match on an EOS-terminated output is a **loop**.
A capped output stays in the **cap** class and can carry a period and start as diagnostic fields. Apply detection
after the request terminates.

Loops and caps fail the coding slot. For other valid completions, strip terminal EOS, apply the gate/1 final
function parser, and run the named tests in the pinned offline interpreter. A parser rejection or failed
test is a slot failure. A successful test run is a pass. Report passes, loops, and caps separately, with
**loop-or-cap rate** defined as (loops + caps) / 40. A cap with a recorded period counts once.

### Qualification and comparison

Apply inclusive bounds to unrounded values. Each absolute bar uses the observed rate over 40 complete slots.
The Q8 reference must meet all three qualification bars before collecting NVFP4.

| Arm | Binding bar | Reason |
| --- | --- | --- |
| Q8 | Pass rate ≥ 90% (36/40) | The reference should usually solve these small standalone problems. Four failures leave room for isolated sampled misses. |
| Q8 | At least 4/5 passes on every task | A task that the reference cannot solve reliably would weaken the comparison even with a high overall rate. |
| Q8 | Loop-or-cap rate ≤ 5% (2/40) | At most two reference stalls can consume the full evaluation budget or leave repetitive output. |
| NVFP4 | Pass rate ≥ 85% (34/40) | A six-failure limit keeps the minimum pass count high across the eight-task suite. |
| NVFP4 | Loop-or-cap rate ≤ 10% (4/40) | A completion stall may affect at most one in ten slots even when the reference also stalls. |
| NVFP4 | Upper bound for Q8 pass rate minus NVFP4 pass rate ≤ 17.5 percentage points | At 40 paired slots this is the smallest whole-slot margin above the bound for one uncompensated lost pass. |
| NVFP4 | Upper bound for NVFP4 loop-or-cap rate minus Q8 loop-or-cap rate ≤ 17.5 percentage points | The same one-pair tolerance applies for a new stall, with the absolute stall ceiling also binding. |

Report marginal 95% two-sided Bernoulli KL-Chernoff intervals for each arm's pass and loop-or-cap rates. For
observed rate `x = k/n`, invert the Bernoulli KL `d(x || q)` on each side of `x` at
`n * d(x || q) = ln(1/alpha)`, with `alpha = 0.025` per tail and the usual zero-mass limits. Always include
the observed rate. These bounds apply to independent slots with possibly different task-specific probabilities
and describe this fixed task set at the pinned allocation.

For each adverse difference, count paired outcomes that harm NVFP4 and outcomes that favor it. For pass rate
those are Q8-only passes and NVFP4-only passes, respectively. For loop-or-cap they are NVFP4-only stalls and
Q8-only stalls. Divide each count by the full `n = 40`. Use the same KL inversion with `alpha = 0.0125`
for the upper bound on the adverse proportion and lower bound on the favorable proportion, then subtract the
lower bound from the upper bound. Report the point differences and these two one-sided upper bounds. Bonferroni
over the four directional tails gives at least 95% simultaneous coverage for both adverse differences without
requiring independence within pairs. This preserves uncertainty when there are no discordances. The bounds
are implemented in [confidence.py](../tools/equivalence/fixture-v2/confidence.py).

A complete Q8 arm that misses any qualification bar leaves fixture v2 unqualified. A complete NVFP4 arm that
misses any bar fails fixture v2 and keeps D stopped, with the Patch 5 op test as the main track. A passing
NVFP4 comparison clears only pre-D item 3.

### (C) result, provisional (W52, 2026-11-29, window 20:28:32-20:32:03 UTC)

Single stream, 64 matched decode intervals per length: **18.19 ms/token at 8,192 prompt tokens, 27.07 ms/token at
150,000** (bracketing unprofiled controls); longer relative attention explains most of the gap. Both ranks ran
**97 BF16 all-reduces per token** (48 attention, 48 expert-output combine, 1 other). Critical-path attribution is
partial: unresolved dependency intervals and no per-collective transport counters. The profiled copy ran at
`--gpu-memory-utilization 0.97` (KV bytes unchanged), a recorded diagnostic deviation; the agent-serving engine was
restored and verified. Provisional: A failed under gate/3. Report `docs/reports/2026-11-29-w52-decode-profile-report.md`.

### Pre-D gates 1 and 2 (W50, W50b, 2026-11-29): both clear

- Gate 1: csv first differs at output token 189, cents at 155; all three capped outputs are exact thinking loops
  (csv NVFP4 period 27 from 2,873; cents Q8 period 16 from 1,505; cents NVFP4 period 7 from 452); no malformed
  token, template, EOS, parser or harness defect.
- Gate 2: patch 5 `conv_mix` on SM89 matched the pure-PyTorch reference in 23/23 synthetic cases and 42/42 captured
  activation launches (320-token prefill; 512 + 510 chunked prefill; 18 single-token decodes across the 1,024-token
  boundary), every element inside the tolerances pre-registered at `f0a9fff`; cache pages byte-identical. Engine
  restored and verified. Reports `docs/reports/2026-11-29-w50-pre-d-audit-optest-report.md`, `...-w50b-optest-report.md`.
- Gate 3 (fixture-v2) is collecting (W53). D stays stopped until it passes.

### Pre-D gate 3 (W53, 2026-11-29, window 20:46:39-22:46:04 UTC): fixture-v2 PASSES; D is open

Q8 qualified at 40/40 (0 loops, 0 caps, 5/5 on every task). NVFP4 scored 40/40, 0 loops, 0 caps; both adverse
difference bounds 10.376 pp against 17.5 pp. One attempt per slot, temperature 1.0, top-p 0.95, effort 0.9, cap
8,192. Engine restored and verified (config `f3c768c1...`, 262144). With gates 1-3 clear, D opens under the
conditions of "After gate/3": each knob's re-gate (gate/3 (a) plus fixture-v2 against the frozen Q8 baseline, plus
the greedy token-ID match for D1) is defined before timing, and every D result carries the mandatory label.
Report `docs/reports/2026-11-29-w53-fixture-v2-run-report.md`.
