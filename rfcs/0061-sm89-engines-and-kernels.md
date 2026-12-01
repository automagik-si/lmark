# RFC-0061: SM89 alternative engines (`ninfer-all`, `SGLang`) and vLLM SM89 kernel overlays

- **Status:** Accepted (2026-12-01, owner `/goal` audit remediation)
- **Version:** lmark/0.2 diagnostic. No score, no system row and no daily-engine change follow from it alone.
- **Prerequisites:** RFC-0058, RFC-0059, RFC-0060

## Summary

Measure the two unbenchmarked SM89 serving engines already staged in `gpu-workbench` (`ninfer-all` SM89 with
`Inkling-2-Mini-UD-Q8_K_XL-ninfer-v3.ninfer`, including `dspark` and `dflash2` speculative decoding; and SM89-patched
`SGLang` with `SGLANG_SM89_AS_SM90=1`) and test three isolated vLLM SM89 kernel/config levers via non-destructive
`PYTHONPATH` plugin overlays without modifying any of the six frozen vLLM patch files.

## Motivation (2026-12-01 `sandbagging-audit` evidence)

1. **`ninfer-all` SM89 unmeasured:** `/models/engines/ninfer-all/dl/ninfer-linux-x64-cuda13.4-sm75-80-86-89-120a-4d26602349a9.tar.gz.001`
   (1.38 GB, compiled explicitly for SM89) and `/models/ninfer/Inkling-2-Mini-UD-Q8_K_XL/Inkling-2-Mini-UD-Q8_K_XL-ninfer-v3.ninfer`
   (19.07 GiB, supporting both `dspark` and `dflash2` drafters) were downloaded on 2026-11-28 and never extracted or run.
2. **`SGLang` SM89 patched, never run post-patch:** `SGLang` was built with Rust 1.92 and patched with
   `SGLANG_SM89_AS_SM90=1` (Marlin experts + Triton attention) on 2026-11-28 14:03 UTC (`/models/run/sglang-nvfp4-tp2-ep2-sm89.sh`),
   8 hours after its last recorded failure log (`06:01 UTC`), and never started after patching.
3. **vLLM SM89 kernel/config gaps verified in W52 SQLite (`w46-8192-trace.sqlite`):**
   - `vllm/models/inkling2/nvidia/ops/ll_gemm_sm120.py:255,342` gates `use_sm12x_bf16_ll_gemm` and `use_qkv_bmm` solely on
     `is_device_capability_family(120)`, forcing SM89 onto `cuBLAS internal::gemvx::kernel` (`5.61 ms/tok/rank`).
   - `vllm/models/inkling2/nvidia/ops/linear.py:165` invokes Hopper TMA `_k_group_tma_kernel` whenever `tokens >= 2048`
     without an SM89 capability check, blocking `--max-num-batched-tokens >= 2048` on Ada.
   - `--no-async-scheduling` leaves a `0.832 ms` mean GPU idle gap between decode steps (67 gaps > 0.5 ms over 65 decode
     tokens on GPU 0).

## Specification

### 61A. `ninfer-all` SM89 (`Inkling-2-Mini-UD-Q8_K_XL-ninfer-v3.ninfer`)

- Extract `/models/engines/ninfer-all/dl/ninfer-linux-x64-cuda13.4-sm75-80-86-89-120a-*.tar.gz.001` into
  `/models/engines/ninfer-all/bin/` (keep the original tarball untouched).
- Probe startup on both RTX 4060 Ti cards across modes supported by the binary:
  1. Plain (no speculation),
  2. DSpark (`--spec dspark` or equivalent CLI flag),
  3. DFlash2 (`--spec dflash2` or equivalent CLI flag).
- Record: boot/VRAM/headroom, max context supported (specifically whether 200k–262k BF16 KV fits), short (~4k) and
  long (~95k) single-stream & multi-stream throughput (RFC-0060 `bench_throughput.py`), 200 ms per-card watts/clocks,
  and a fast coding sanity check (subset of `fixture-v2` prompts) to verify output coherence and tool-calling.

### 61B. SM89-patched `SGLang` (`SGLANG_SM89_AS_SM90=1`)

- Probe `/models/run/sglang-nvfp4-tp2-ep2-sm89.sh` (and `-dspark.sh` if the base script boots) at short (`8,448`) and
  long (`262,144` / `200,000`) context with BF16 KV.
- Record exact boot outcome (or verbatim failure/OOM if blocked), VRAM, throughput on the RFC-0060 harness, and 200 ms
  per-card watts/clocks.

### 61C. vLLM SM89 non-destructive `PYTHONPATH` overlays

Zero edits to the six frozen vLLM patch files in `/models/engines/vllm/.venv/lib/python3.12/site-packages/`. Every
experiment runs through a versioned plugin overlay under `tools/equivalence/overlay/sm89-opt/` registered via
`vllm.general_plugins` (following W59's `lmark_conv_tail_fix.py` pattern), one lever at a time:

1. **Lever K1 (`ll_gemm_sm120` + `qkv_bmm` on SM89):** Monkey-patch `use_sm12x_bf16_ll_gemm` and `use_qkv_bmm` to accept
   SM89 (`capability >= (8, 9)`). Measure short (~4k) and long (~95k) single-stream and multi-stream decode speed,
   watts, and numerical sanity against the frozen baseline (verify PTX/Triton compatibility on SM89 first).
2. **Lever K2 (TMA guard + `BATCH >= 2048`):** Monkey-patch `vllm.models.inkling2.nvidia.ops.linear.k_group_partials`
   so TMA is only used when `current_platform.has_device_capability(90)`. Test `--max-num-batched-tokens 2048` (and
   `4096` if KV fits on C200) to measure prefill throughput and card power draw toward 165 W.
3. **Lever K3 (`--async-scheduling` on C200 / conv-tail):** Enable async scheduling when KV headroom allows (e.g. C200
   with conv-tail fix) to test whether eliminating the `0.83 ms/tok` inter-step GPU idle gap works with DSpark and
   improves decode speed and power draw.

## Rules for the windows

Identical to RFC-0060:
- Changes only inside `gpu-host-os:gpu-workbench` (`--project arcak-svc`); never touch `inkling-relay`, `seat-235ed3`, `seat-0e3257`,
  or host/Incus config.
- One GPU workload at a time, only while `seat-235ed3` and `seat-0e3257` are `idle`/`done`/`blocked`.
- Restore and verify frozen `serve-agent` at the end of every GPU window (invocation, argv, 6 frozen patch digests,
  config SHA `f3c768c1...`, KV line `277,692 @ 1.06x`).
- Owner constraints remain binding: BF16 KV only (no KV quantization), Q4+ weights only (no Q3).

## Report

`docs/reports/2026-12-01-w61-sm89-engines-kernels-report.md`: full results for 61A, 61B, and 61C, exact failure logs
for anything that refuses/OOMs, restore verification receipts, and a recommendation summary for the owner.
