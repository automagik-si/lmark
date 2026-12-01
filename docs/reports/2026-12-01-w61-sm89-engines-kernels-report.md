# W61 Report: RFC-0061 SM89 Alternative Engines (`ninfer-all`, `SGLang`) and vLLM SM89 Kernel Overlays

- **Date:** 2026-12-01
- **Operator:** lmark Lead (Antigravity / Gemini 4 Neon High)
- **Contract:** [rfcs/0061-sm89-engines-and-kernels.md](../../rfcs/0061-sm89-engines-and-kernels.md)
- **Overlay:** `tools/equivalence/overlay/sm89-opt/lmark_sm89_opt.py` (`SHA256: 6eabb4b7...`, commit `fcbfec6`, zero edits to the 6 frozen vLLM patches)
- **Workbench results dir:** `/models/results/w61-20261201/`
- **Workload:** Same pinned realistic coding prompts as RFC-0060 (`/models/results/w60-20261201/prompts-pinned.json`, exact 4,000-token short / 95,000-token long, `1,024` output tokens, `temperature=1.0`, `reasoning_effort="high"`, 2 repeats, `<= 200 ms` `nvidia-smi` sampling).

---

## 1. Executive Summary

1. **61A (`ninfer-all` SM89, `Inkling-2-Mini-UD-Q8_K_XL-ninfer-v3.ninfer`, BF16 KV):**
   - Extracted and benchmarked across `--spec none`, `--spec dspark`, and `--spec dflash2` (incoai's DFlash2 drafter). Boots in `8–12 s` with built-in RTX 4060 Ti SM89 profiles and passes coding sanity (`merge_intervals` + reasoning).
   - **DFlash2 gives +95% over `ninfer-all`'s own baseline** (`67.1` vs `34.5 tok/s` short, `37.6` vs `24.9 tok/s` at 95k).
   - **Architectural limitation on 2× 16 GB:** pipeline split is unsupported for Inkling 2 (`Inkling 2 runs on one device, or divides its routed experts over several with --tensor-parallel`), and `--tensor-parallel` places **all BF16 attention, KV cache, and `lm_head` on GPU 0** (`15,646 MiB` used on GPU 0 vs `7,966 MiB` on GPU 1; GPU 0 draws `126–138 W` while GPU 1 idles at `58–77 W`). Maximum BF16 context is **100,000 tokens at `c=1`** (cannot reach 200k–262k), and throughput trails vLLM TP2+EP2 by ~2× at 95k and ~3× under concurrency (`95.3 tok/s` steady at `8k c=4` vs vLLM C200 `166–298 tok/s`).
2. **61B (`SGLang` SM89 patched, `SGLANG_SM89_AS_SM90=1`):**
   - `ATTN=fa4`: fails cutlass SM90+ compilation (expected; FA4 is Hopper/Blackwell).
   - `ATTN=triton` / `ATTN=flashinfer` (default): loads NVFP4 weights + Marlin experts, then crashes in `capture_prefill_graph` (`ForwardMode.EXTEND` unsupported on triton / missing `cuda_graph_swa_out_cache_loc` on flashinfer).
   - `ATTN=triton` / `ATTN=flashinfer` with `--disable-prefill-cuda-graph`: bypasses prefill graphs, then fails **CuTe DSL PTX assembly** at `sglang/kernels/ops/layernorm/inkling2_cute_utils.py:346`: `Instruction 'griddepcontrol' requires .target sm_90 or higher`. The Nov 28 patch disabled PDL only in Triton (`TRITON_NO_PDL=1`), not in CuTe DSL.
3. **61C (`vLLM` SM89 non-destructive `PYTHONPATH` overlays — NEW OVERALL RECORD):**
   - **K2 (`LMARK_SM89_NO_TMA=1` + `BATCH=2048` on C200 DSpark, `KV_BYTES=4.32e9`):** Our TMA guard cleanly prevented the Hopper TMA crash in `linear.py:165` (`startup headroom 683 / 664 MiB`) and pushed 16-stream steady decode past 300 tok/s: **`298.48 tok/s` steady median (peak `310.63 tok/s`!)**, **`185.24 tok/s` batch**, cutting 16-stream TTFT (`17.99 → 17.28 s` p50, `33.23 → 31.30 s` p95) and 95k TTFT (`51.26 → 50.87 s`), with `89.27 tok/s` steady at 95k. Even at `BATCH=2048`, peak card power stays `100–103 W` (no thermal or power throttling).
   - **K1 (`LMARK_SM89_LL_GEMM=1`, enabling `ll_gemm_sm120` + `qkv_bmm` on SM89):** Compiles and runs natively on Ada SM89 (passes `merge_intervals` sanity). On plain Frozen 262k: `-4.9%` at `M=1` (`54.1` vs `56.9` due to `MP=16` tile underfill on 34 SMs), `+2.9%` at `c=4` (`131.4` vs `127.7`), `+1.0%` at `c=16` (`259.3` vs `256.8`), and `+3.6%` at 95k (`42.8` vs `41.3`). On C200 DSpark (`M=8`/stream): `87.7` median (`91.2` peak) at `c=1`, `285.6` median (`291.1` peak) at `c=16`, `77.3` (`80.2` peak) at 95k.
   - **K3 (`--async-scheduling` ON on C200 DSpark):** Rejected at `KV_BYTES=4.32e9` by 0.05 GiB (`4.07` vs `4.02 GiB`); **booted cleanly at `KV_BYTES=4.45e9`** (`203,451` KV tokens `1.02x`, startup headroom `585 / 566 MiB`, 0 preemptions/OOM), delivering `85.1` (`c=1`), `285.5` (`c=16`, peak `291.2`), `70.5` (`95k`) — essentially parity with `no-async` because each 38 ms DSpark step already amortizes the 0.83 ms CPU scheduling gap.

---

## 2. Full Results Tables

### 61A — `ninfer-all` SM89 (`2026-11-28.3+4d26602`, BF16 KV, `--devices 0,1 --tensor-parallel`)

| Mode / Config | Workload | Streams | Batch tok/s | Steady tok/s (peak) | TTFT p50 (s) | GPU0 / GPU1 W (steady) | Batch Peak W | GPU0 / GPU1 Util |
|---|---|---:|---:|---:|---:|---:|---:|---:|
| `--spec none` (100k, c=1) | short (4k) | 1 | 30.55 | 34.48 (34.49) | 3.82 | 91.9 / 48.8 W | 101.2 / 75.9 W | 90 / 25% |
| `--spec none` (100k, c=1) | long (95k) | 1 | 7.42 | 24.92 (24.95) | 97.02 | 92.2 / 44.2 W | 110.2 / 74.2 W | 91 / 19% |
| `--spec dspark` (100k, c=1) | short (4k) | 1 | 43.28 | 51.98 (52.53) | 3.96 | 130.4 / 66.1 W | 134.2 / 77.4 W | 93 / 36% |
| `--spec dspark` (100k, c=1) | long (95k) | 1 | 7.92 | 36.66 (39.72) | 101.18 | 135.5 / 57.7 W | 138.5 / 75.8 W | 93 / 29% |
| **`--spec dflash2` (100k, c=1)** | short (4k) | 1 | 52.41 | **67.14** (77.58) | 3.87 | 124.5 / 63.8 W | 127.5 / 72.8 W | 92 / 36% |
| **`--spec dflash2` (100k, c=1)** | long (95k) | 1 | 8.19 | **37.61** (38.31) | 97.73 | 131.6 / 60.3 W | 134.0 / 72.7 W | 92 / 32% |
| `--spec dflash2` (8k, c=4) | short (4k) | 1 | 43.96 | 52.28 (56.06) | 3.68 | 128.4 / 65.0 W | 131.1 / 76.5 W | 93 / 36% |
| `--spec dflash2` (8k, c=4) | short (4k) | 2 | 46.89 | 66.68 (67.91) | 7.09 | 105.2 / 58.0 W | 133.1 / 78.6 W | 91 / 32% |
| `--spec dflash2` (8k, c=4) | short (4k) | 4 | 63.47 | **95.31** (96.14) | 13.49 | 120.2 / 66.7 W | 134.3 / 79.4 W | 92 / 37% |

Pipeline mode (`--devices 0,1` without `--tensor-parallel`) at `262144`, `200000`, `131072`: refused at startup (`Inkling 2 runs on one device, or divides its routed experts over several with --tensor-parallel`).

### 61B — `SGLang` SM89 (`0.5.24.dev2291`, `SGLANG_SM89_AS_SM90=1`)

| Attempt | Backend | Flags | Outcome | Verbatim Root Cause |
|---|---|---|---|---|
| 1 | `fa4` | default | FAIL | Cutlass DSL SM90+ compile error |
| 2 | `triton` | default | FAIL | `capture_prefill_graph`: `ValueError: Invalid forward mode: ForwardMode.EXTEND for CUDA Graph replay` |
| 3 | `flashinfer` | default | FAIL | `capture_prefill_graph`: `AttributeError: 'FlashInferAttnBackend' has no attribute 'cuda_graph_swa_out_cache_loc'` |
| 4 | `triton` | `--disable-prefill-cuda-graph` | FAIL | `sglang/kernels/ops/layernorm/inkling2_cute_utils.py:346`: `ptxas ... Instruction 'griddepcontrol' requires .target sm_90 or higher` |
| 5 | `flashinfer` | `--disable-prefill-cuda-graph` | FAIL | Same CuTe DSL `griddepcontrol` PTX error on `sm_89` |

### 61C — `vLLM` SM89 Non-Destructive Overlays (Compared Against RFC-0060 Arms F & C200)

| Arm | Workload | Streams | Batch tok/s | Steady tok/s (peak) | Per-stream tok/s | TTFT p50 / p95 (s) | Accept | GPU0 / GPU1 W (steady) | Peak W |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|
| *Ref: Arm F (262k, no-spec)* | short / long | 1 / 4 / 16 / 95k-1 | 51.3 / 103.2 / 173.5 / 13.4 | 56.9 / 127.7 / 256.8 / 41.3 | 56.9 / 30.4 / 13.6 / 41.3 | 1.94 / 5.81 / 17.56 / 51.84 | - | 83–90 W | 104 W |
| **K1-F (`LL_GEMM=1`)** | short | 1 | 49.02 | 54.10 (54.12) | 54.05 | 1.96 / 1.96 | - | 75.3 / 73.9 W | 87.1 W |
| **K1-F (`LL_GEMM=1`)** | short | 4 | 105.73 | **131.42** (132.05) | 31.22 | 5.83 / 7.57 | - | 84.5 / 82.6 W | 91.7 W |
| **K1-F (`LL_GEMM=1`)** | short | 16 | 174.26 | **259.32** (259.40) | 13.51 | 17.56 / 30.65 | - | 87.8 / 89.6 W | 92.2 W |
| **K1-F (`LL_GEMM=1`)** | long (95k) | 1 | 13.52 | **42.79** (42.98) | 42.75 | 51.84 / 51.84 | - | 81.6 / 84.6 W | 104.3 W |
| *Ref: Arm C200 (`BATCH=1024`)* | short / long | 1 / 16 / 95k-1 | 73.8 / 183.5 / 15.6 | 85.8 / 285.0 / 71.0 | 85.7 / 15.4 / 71.0 | 1.92 / 17.99 / 51.26 | 30–33% | 82–92 W | 105 W |
| **K1-C200 (`LL_GEMM=1`)** | short | 1 | 75.22 | 87.66 (91.16) | 87.59 | 1.93 / 1.93 | 33.0% | 83.6 / 85.3 W | 89.5 W |
| **K1-C200 (`LL_GEMM=1`)** | short | 4 | 121.29 | 165.31 (169.72) | 39.71 | 5.33 / 7.58 | 29.0% | 86.9 / 88.0 W | 91.8 W |
| **K1-C200 (`LL_GEMM=1`)** | short | 8 | 156.20 | 236.81 (239.05) | 26.35 | 9.33 / 15.76 | 32.0% | 85.8 / 87.4 W | 93.3 W |
| **K1-C200 (`LL_GEMM=1`)** | short | 16 | 181.41 | 285.59 (291.10) | 15.80 | 18.00 / 33.23 | 29.0% | 82.4 / 85.0 W | 93.0 W |
| **K1-C200 (`LL_GEMM=1`)** | long (95k) | 1 | 15.89 | 77.32 (80.23) | 77.25 | 51.16 / 51.16 | 36.0% | 88.2 / 91.4 W | 105.0 W |
| **K2 (`NO_TMA` + `BATCH=2048`)** | short | 1 | 74.53 | 86.66 (92.78) | 86.57 | 1.92 / 1.92 | 34.0% | 84.0 / 85.7 W | 87.4 W |
| **K2 (`NO_TMA` + `BATCH=2048`)** | short | 16 | **185.24** | **298.48 (310.63)** | 15.54 | **17.28 / 31.30** | 31.0% | 81.7 / 83.9 W | 89.3 W |
| **K2 (`NO_TMA` + `BATCH=2048`)** | long (95k) | 1 | **16.42** | **89.27 (91.91)** | 89.18 | **50.87 / 50.87** | 44.0% | 88.9 / 91.6 W | 102.5 W |
| **K3 (`async`, `KV=4.45e9`)** | short | 1 | 73.28 | 85.12 (85.37) | 85.03 | 1.94 / 1.94 | 33.0% | 82.2 / 83.2 W | 87.5 W |
| **K3 (`async`, `KV=4.45e9`)** | short | 16 | 180.85 | 285.50 (291.21) | 15.87 | 17.87 / 32.97 | 30.0% | 80.5 / 81.8 W | 88.9 W |
| **K3 (`async`, `KV=4.45e9`)** | long (95k) | 1 | 15.63 | 70.45 (70.86) | 70.39 | 50.99 / 50.99 | 32.0% | 87.4 / 90.8 W | 104.7 W |
| **Combo (`async`+`LL_GEMM`)** | short | 1 / 16 | 74.66 / 178.08 | 87.01 / 281.96 | 86.93 / 15.22 | 1.95 / 18.16 | 33 / 30% | 81–85 W | 90.9 W |
| **Combo (`async`+`LL_GEMM`)** | long (95k) | 1 | 15.49 | 69.96 (71.47) | 69.90 | 51.47 / 51.47 | 31.0% | 87.6 / 91.0 W | 104.0 W |

Zero OOMs and zero preemptions on every booted 61C run.

---

## 3. Restore Verification Receipts (Every Window)

| Window | Restore Invocation | Config SHA | KV Line | `untouched` | Patches |
|---|---|---|---|---|---|
| 61A-1 (`ninfer` probe) | `d0aada3e972d435aa99ee8f8c9e975f9` | `f3c768c1...` | `277,692 @ 1.06x` | `true` | 6 |
| 61A-2 (`ninfer` full) | `1c0c5b579f49461ca1d48dd3fb7586ca` | `f3c768c1...` | `277,692 @ 1.06x` | `true` | 6 |
| 61B-1 (`SGLang` default) | `81ee03f38b764a5a8f44627ff15acaf3` | `f3c768c1...` | `277,692 @ 1.06x` | `true` | 6 |
| 61B-2 (`SGLang` nopg) | `9642edc0910647368c2358eb90a0de24` | `f3c768c1...` | `277,692 @ 1.06x` | `true` | 6 |
| 61C-1 (K1, K2, K3-432) | `38dbaf7408694554a4b0259292e6480f` | `f3c768c1...` | `277,692 @ 1.06x` | `true` | 6 |
| 61C-2 (K3-445, Combo) | `bf3be6ba33a94c61926d31e70db2bd12` | `f3c768c1...` | `277,692 @ 1.06x` | `true` | 6 |

---

## 4. Recommendation

- **Winning serving stack on 2× RTX 4060 Ti 16 GB (BF16 KV):** **vLLM TP2+EP2 + DSpark + `conv-tail-fix` + `LMARK_SM89_NO_TMA=1` + `BATCH=2048` (`MAX_LEN=200000`, `MAX_SEQS=16`, `KV_BYTES=4.32e9`)** — hits **`298.5 tok/s` steady decode median (peak `310.6 tok/s`)**, `185.2 tok/s` batch, and lowers TTFT across short and 95k prompts with `683 / 664 MiB` startup headroom.
- **Alternative engines settled:** `ninfer-all` is clean for single-card/short-context DFlash2 (`67 tok/s`), not competitive at 2×16GB 200k–262k BF16 KV; `SGLang` needs an additional CuTe DSL PDL patch (`inkling2_cute_utils.py`) to assemble on `sm_89`.
- **Hardware ceiling note:** Even with `BATCH=2048`, `ll_gemm_sm120`, and `async`, dual-card vLLM stays at `81–105 W` per card at max boost clocks (`2775–2790 / 2745 MHz`, 0% throttle) because AD106's 128-bit GDDR6 (`288 GB/s`) + GPU 0's PCIe Gen 3 x4 (`PHB`, no P2P) saturate well before 165 W TDP.
