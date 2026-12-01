# W62 Report: SM89 Zero-Reboot Push — CUDA Graph Trimming, Dynamic DSpark, NCCL PHB & SGLang

- **Date:** 2026-12-01
- **Operator:** lmark Lead (Antigravity / Gemini 4 Neon High)
- **Plan:** `sm89-optimization-plan.md` (Rev 3, owner-approved)
- **Workbench results dir:** `/models/results/w62-20261201/`
- **Pinned prompts:** `/models/results/w60-20261201/prompts-pinned.json` (identical across RFC-0060, RFC-0061, and W62; `temp=1.0`, `reasoning_effort=high`, `max_tokens=1024`, `200 ms` telemetry)

---

## 1. Executive Summary

1. **New Aggregate World Record on 2× RTX 4060 Ti 16GB (`200k-dspark-s16-dynspec`):** **`334.05 tok/s` steady decode / `201.68 tok/s` batch** at 16 simultaneous streams (**+35.6 tok/s / +11.9% steady** and **+8.9% batch** over `200k-dspark-s16-b2048`'s `298.5 / 185.2`), with **`86.41 tok/s`** at 1 stream (4k), **`85.51 tok/s`** (`50.43 s` TTFT) at 95k, and **`199,936`-token admission PASS (6/6)** at **`565 / 546 MiB` headroom** (more than 3× the old headroom!).
2. **New Full-262k Zero-Extra-Compaction Daily Champion (`262k-dspark-s8-dynspec` — NOW LIVE on `serve-agent`):** Trimming unused CUDA graphs (`136..256` never hit during decode) reclaimed ~250–400 MiB/card and **doubled** full-`262,144` DSpark concurrency from `MAX_SEQS=4` → **`MAX_SEQS=8`**! Passes `262,080`-token admission (`6/6`) with **`199 / 180 MiB` headroom**, hitting **`263.48 tok/s` steady (`171.81` batch)** at 8 streams (zero queueing; old 262k DSpark queued at `128.4` batch / `39.95 s` p95 TTFT!), **`85.37 tok/s`** at 1 stream (4k), and **`74.56 tok/s` (`83.55` peak)** at 95k.
3. **Empirical Compaction Proof (`relay.jsonl` across all 8 Series B + D59 runs):** `omp` compacts at ~85% of `contextWindow` (`~222k` at `262k`, `~170k` at `200k`) resetting to `~43k`. Total cumulative context growth on task 1 is `394.7k–563.4k` (median `466k`). `262k` keeps **8/8 runs at exactly 2 compactions**, whereas `200k` would trigger 1–2 extra compactions on 6/8 runs. Promoting `262k-dspark-s8-dynspec` gives both zero extra compactions and 8-stream high throughput.
4. **NCCL PHB Micro-Benchmark (`nccl_microbench.py`, 97× BF16 AllReduces/step):**
   - `default` (`Simple`+`Ring` via SHM): `M=1: 3.700 ms` · `M=8: 4.694 ms` · **`M=64: 19.338 ms`** · **`M=128: 35.094 ms`**.
   - `NCCL_PROTO=LL` regressed sharply at high `M` (`M=128: 60.95 ms`). `NCCL_ALGO=Tree` shaved `0.29 ms` at `M=8` (`4.404 ms`) but lost at `M>=64`.
   - Insight: slashing `M=128 → M=64` at 16 streams via `num_speculative_tokens_per_batch_size: [[1,4,7],[5,8,5],[9,16,3]]` saved ~15.8 ms/step of PCIe Gen 3 x4 AllReduce overhead — directly producing the `298.5 → 334.05 tok/s` jump!
5. **Other Arms Tested (Honest Negative / Nuanced Results):**
   - **Lossless block verification (`rejection_sample_method="block"`):** Beat standard at 4s (`186.5`) and 8s (`244.2`), slightly lower 1s acceptance (`27–30%` vs `33%` -> `74–79` vs `85–86 tok/s`); standard probabilistic kept for daily/peak profiles.
   - **`BATCH=4096` (`200k-s8-b4096`):** Needs `4.4 GiB` KV + large prefill activation scratchpad → OOM on 16 GB cards during 4k prefill even with trimmed graphs (`BATCH=2048` at 200k and `BATCH=1024` at 262k are the verified sweet spots).
   - **Selective `ll_gemm` (`M >= 9`):** Parity on `262k-s8` (`85.57` 1s / `235.41` 8s / `75.25` 95k), no net win over default `cuBLAS`.
   - **SGLang SM89 (`LMARK_SGLANG_NO_PDL=1` + `--moe-runner-backend marlin`):** Hits hard capability check in `sglang/srt/models/inkling_common/inkling2_moe.py:586` (`swizzle_nvfp4_scales`: `ValueError: NVFP4 expert computation requires an SM100, SM103 or SM107 GPU`).
6. **Live Daily `serve-agent` Verification (`262k-dspark-s8-dynspec`):**
   - `kv_capacity`: `262,438 tokens (1.00x)`, startup headroom `431 / 412 MiB`, `262,080`-token admission PASS (`199 / 180 MiB` headroom, 0 OOM, 0 preemptions).
   - Non-multiple-of-64 prefix cache (`12,619` tokens): `12,608` cached (**99.9% hit**).
   - Tool-call + `high` reasoning: `finish_reason: "tool_calls"`, `reasoning_len: 207`.
   - All 6 frozen vLLM site-packages patches confirmed identical SHA-256 (untouched).
   - Both `omp` profiles (`inkling` and `inkling-live`) synced to `contextWindow: 262144`, `maxTokens: 65536`, `defaultLevel: high`.
