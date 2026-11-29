# RFC-0058: Serving-stack equivalence and decode profile

- **Status:** Draft (stub, to be specified)
- **Version:** lmark/0.2
- **Prerequisites:** RFC-0006, RFC-0009, RFC-0010

## Summary

Before any speed work, prove that the local serving stack computes the same model as a reference, then measure where
each decoded token's time goes. A numerically wrong stack makes every speed number worthless.

## Scope (orchestrator seat seat-8f5c69, 2026-11-29, from the owner's words)

The owner, after opening the three Dusk Regatta games of his manual trio: "the inkling result was REALLY BAD"; on
speed: "eu preciso que a velocidade melhore tbm... 40tps em duas gpus nao faz sentido". 0.2 runs in this order:

1. **Equivalence gate (A).** NVFP4 on vLLM with the SM89 patches against a reference of the same model: the Q8 copy
   in the GPU container's model store, or BF16 if it fits. Same prompts; logprob or top-token agreement, plus a few
   short coding tasks. If they differ, find the patch at fault before any speed work. One GPU workload at a time;
   the agent-serving engine comes back afterwards. This gate must still pass after every later knob.
2. **Effort (B).** New Inkling runs use high effort (RFC-0028 clarification of 2026-11-29); a new baseline at high,
   N >= 3. Run 1 (medium) stays as it is.
3. **Decode profile (C).** Single-stream decode costs about 25 ms per token, roughly 8 times the memory-bandwidth
   floor for about 3B active parameters on 2 x 288 GB/s. Attribute those 25 ms at about 8k and about 150k context:
   emulated FP4 MoE kernels on Ada, the 48 tensor-parallel all-reduces per token across PCIe host bridges with no
   peer-to-peer, expert-parallel traffic, the sampler, CPU scheduling (async scheduling is off).
4. **Knobs (D)**, one at a time under RFC-0009, each judged by task-1 completion time (N >= 3, median) with (A) still
   passing, in this order: the DSpark drafter (speculative decoding, 7 tokens, already in the launch script and never
   used in an agent run); if it takes KV room below 262,144 tokens, move KV to CPU RAM (allowed; NVMe too), never
   below 256k context; then async scheduling, a larger prefill chunk (1024 today), and the all-reduce path. Each
   result goes into the 0.2 report.

To be specified: the agreement metric and its threshold, the prompt set and coding tasks, the profiler and its
overhead, and the record each check leaves. Every change happens inside the GPU container only; the engine is shared
with the owner, so engine work waits until his terminals are idle.

## Dissent

Added when the RFC is written in full.
