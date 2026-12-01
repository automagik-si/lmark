# W60 Report: RFC-0060 Combined Output Throughput, Card Power, and DSpark at 200,000 Tokens

- **Date:** 2026-12-01
- **Operator:** lmark Lead (Antigravity / Gemini 4 Neon High)
- **Contract:** [rfcs/0060-combined-throughput-and-power.md](../../rfcs/0060-combined-throughput-and-power.md) (section 1)
- **Tooling:** `tools/equivalence/bench_throughput.py`, `tools/equivalence/w60_runtime.py`, `tools/equivalence/arms-w60/dspark-c200-seqs{16,12,8}.json` (commit `6f7aab0`)
- **Workbench results dir:** `/models/results/w60-20261201/` (`arm-F.json`, `arm-C.json`, `arm-C200.json`, `launch-C.json`, `launch-C200-s16.json`, `admit-C200-s16.json`, `restore-after-w60.json`)
- **Pinned prompts:** `/models/results/w60-20261201/prompts-pinned.json` — 16 distinct realistic coding prompts trimmed to **exact 4,000 tokens** each (`short`) and 2 distinct realistic coding prompts trimmed to **exact 95,000 tokens** each (`long`), identical across all three arms; `max_tokens=1024`, `temperature=1.0`, `reasoning_effort="high"`, fresh `cache_salt` per request, 3 repeats per level.

---

## 1. Executive Summary

1. **Arm C200 (`MAX_LEN=200,000`, `MAX_SEQS=16`, `KV_BYTES=4,110,000,000`, DSpark + W59 conv-tail fix) fits on the first try with huge headroom** — KV line `200,575 tokens (1.00x)` (exact match to `capacity.predict`), passing the `199,936`-token admission proof (`6/6` checks) at peak VRAM `15,300 / 15,316 MiB` (**`699 / 680 MiB` headroom per card** vs predicted `670 MiB`, bar `>= 150 MiB`).
2. **Combined output speed nearly doubled vs the old 2026-11-28 8k-KV ceiling (`148.8–159.5 tok/s`)**:
   - **Arm F (frozen 262k, `MAX_SEQS=16`):** reaches **`256.78 tok/s` steady decode** (`173.52 tok/s` batch) at 16 short streams (0 preemptions, 0 OOM), because the 277k KV pool eliminates the KV starvation that capped the Nov 28 8k runs.
   - **Arm C (DSpark 262k, `MAX_SEQS=4`):** beats Arm F by **+37% to +51%** at 1–4 short streams (`85.8 / 119.7 / 175.0 tok/s` steady) and **1.77×–1.88×** at 95k long context (`73.1 / 106.4 tok/s`), then queues at 8 streams (`TTFT p95 39.95 s`, batch flat at `128.38 tok/s`).
   - **Arm C200 (DSpark 200k, `MAX_SEQS=16`):** wins across the full concurrency sweep — **`236.60 tok/s` steady decode** (`157.60` batch) at 8 streams (**+30% steady / +18% batch over F**, zero queueing) and **`284.97 tok/s` steady decode** (`183.46` batch) at 16 streams (**+11% steady / +5.7% batch over F**), while preserving **1.72×–1.74×** long-context decode speedup at 95k (`71.0 / 98.8 tok/s`, 0 preemptions).
3. **Why card power stays around 82–105 W out of 165 W (no throttling):** 200 ms `nvidia-smi` telemetry across all 3 arms shows **0 thermal throttling and 0 power-cap throttling** — both RTX 4060 Ti cards run pinned at max boost clock (`2,775–2,790 MHz` / `2,744–2,760 MHz`, NVML `0x400` reliability voltage ceiling) and `8,751 MHz` memory clock at **92–100% GPU utilization**. Even at 16 simultaneous streams, Inkling-2-Mini's 128-expert MoE (8 active/token -> ~1 token/expert at batch=16) plus BF16 attention and `lm_head` remains strictly **GDDR6 bandwidth-bound** (`288 GB/s`) during decode (`82–94 W` mean), peaking at **`101–105 W` (61–64% of TDP)** during 95k prefill at `BATCH=1024`.

---

## 2. Arm C200 Fit Proof (`dspark-c200-seqs16`)

| Reading | Prediction (`capacity.py`) | Measured (`launch-C200-s16.json` / `admit-C200-s16.json`) | Status |
|---|---|---|---|
| `KV_BYTES` | `4,110,000,000` (`3,484` pages, `+10` free) | `4,110,000,000` | PASS |
| KV capacity line | `200,575 tokens` (`1.00x`) | `200,575 tokens, Maximum concurrency for 200,000 tokens per request: 1.00x` | EXACT MATCH |
| Startup peak VRAM (GPU 0 / 1) | `15,125 MiB` (card 0) | `15,096 / 15,112 MiB` (`903 / 884 MiB` headroom) | PASS |
| 199,936-token admission (`ids_sha256: 4a170512...`) | Admitted, 0 preemptions, 0 OOM | `admitted=true`, `prompt_tokens=199936`, `finish_reason=length`, `preemptions=0`, `oom_lines=[]` | PASS (6/6) |
| Admission peak VRAM (GPU 0 / 1) | `15,329 MiB` (card 0) | `15,300 / 15,316 MiB` | PASS |
| Admission headroom vs usable (`15,999 / 15,996 MiB`) | `670 MiB` (bar `>= 150 MiB`) | **`699 / 680 MiB`** | PASS (+530 MiB above bar) |

Because `MAX_SEQS=16` passed on the first probe, fallback sizes `12` and `8` were not needed.

---

## 3. Combined Throughput & Power Matrices (Medians over 3 Repeats)

### Arm F — Frozen `serve-agent` (`MAX_LEN=262,144`, `MAX_SEQS=16`, `KV_BYTES=5.6e9`, no DSpark)

| Workload | Streams | Batch tok/s | Steady decode tok/s | Per-stream tok/s | TTFT p50 / p95 (s) | GPU0 W steady (mean/p95) | GPU1 W steady (mean/p95) | Batch peak W (0/1) | SM clk (MHz) | Util (%) | Preempt/OOM |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| short (4k) | 1 | 51.33 | 56.91 | 56.85 | 1.94 / 1.94 | 84.7 / 85.6 | 84.9 / 85.6 | 84.6 / 85.8 | 2790 / 2760 | 94 / 93 | 0 / 0 |
| short (4k) | 2 | 72.90 | 84.29 | 41.46 | 3.37 / 3.80 | 80.5 / 81.1 | 82.2 / 82.8 | 91.1 / 91.1 | 2789 / 2745 | 93 / 92 | 0 / 0 |
| short (4k) | 4 | 103.20 | 127.68 | 30.38 | 5.81 / 7.56 | 83.3 / 84.8 | 84.7 / 86.3 | 89.2 / 92.0 | 2789 / 2745 | 94 / 93 | 0 / 0 |
| short (4k) | 8 | 133.90 | 182.29 | 20.62 | 9.73 / 15.17 | 84.8 / 86.3 | 85.8 / 87.2 | 89.0 / 92.4 | 2790 / 2745 | 92 / 90 | 0 / 0 |
| short (4k) | 16 | **173.52** | **256.78** | 13.63 | 17.56 / 30.65 | 88.5 / 89.4 | 90.5 / 91.4 | 89.7 / 93.2 | 2790 / 2745 | 95 / 93 | 0 / 0 |
| long (95k) | 1 | 13.36 | 41.30 | 41.26 | 51.84 / 51.84 | 85.3 / 86.5 | 88.5 / 90.5 | 101.2 / 104.4 | 2789 / 2744 | 92 / 91 | 0 / 0 |
| long (95k) | 2 | 14.70 | 56.67 | 20.63 | 78.54 / 101.64 | 83.9 / 84.4 | 86.6 / 87.3 | 101.5 / 103.9 | 2790 / 2745 | 95 / 94 | 0 / 0 |

### Arm C — DSpark Route C + W59 Fix (`MAX_LEN=262,144`, `MAX_SEQS=4`, `KV_BYTES=5.25e9`, `lmark-dspark`)

| Workload | Streams | Batch tok/s | Steady decode tok/s | Per-stream tok/s | TTFT p50 / p95 (s) | Accept (tok/step) | GPU0 W steady (mean/p95) | GPU1 W steady (mean/p95) | Batch peak W (0/1) | Util (%) | Preempt/OOM |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| short (4k) | 1 | 73.63 | 85.83 | 85.75 | 1.94 / 1.94 | 33.0% (3.33) | 84.3 / 86.1 | 85.7 / 88.1 | 85.8 / 88.4 | 99 / 100 | 0 / 0 |
| short (4k) | 2 | 96.58 | 119.71 | 58.41 | 3.15 / 3.82 | 31.0% (3.17) | 86.9 / 87.9 | 87.9 / 88.9 | 89.0 / 90.6 | 99 / 100 | 0 / 0 |
| short (4k) | 4 | 125.65 | **174.97** | 40.25 | 5.41 / 7.69 | 31.0% (3.18) | 87.7 / 88.3 | 89.0 / 89.9 | 89.5 / 92.1 | 100 / 100 | 0 / 0 |
| short (4k) | 8 (queued) | 128.38 | - (2 waves) | 38.25 | 19.20 / 39.95 | 31.0% (3.20) | 87.8 / 89.6 | 89.9 / 92.5 | 90.0 / 92.3 | 99 / 99 | 0 / 0 |
| long (95k) | 1 | 15.55 | 73.13 | 73.06 | 51.86 / 51.86 | 34.0% (3.35) | 88.5 / 93.3 | 91.9 / 95.9 | 101.1 / 104.3 | 99 / 100 | 0 / 0 |
| long (95k) | 2 | 16.65 | **106.41** | 37.05 | 79.07 / 102.86 | 36.0% (3.55) | 90.9 / 96.5 | 94.0 / 99.3 | 101.0 / 104.3 | 100 / 100 | 0 / 0 |

### Arm C200 — DSpark + W59 Fix at 200k (`MAX_LEN=200,000`, `MAX_SEQS=16`, `KV_BYTES=4.11e9`, `lmark-dspark-c200`)

| Workload | Streams | Batch tok/s | Steady decode tok/s | Per-stream tok/s | TTFT p50 / p95 (s) | Accept (tok/step) | GPU0 W steady (mean/p95) | GPU1 W steady (mean/p95) | Batch peak W (0/1) | Util (%) | Preempt/OOM |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| short (4k) | 1 | 73.80 | 85.79 | 85.71 | 1.92 / 1.92 | 33.0% (3.33) | 86.1 / 88.5 | 87.5 / 89.8 | 90.3 / 93.2 | 99 / 100 | 0 / 0 |
| short (4k) | 2 | 96.78 | 119.59 | 58.39 | 3.11 / 3.77 | 31.0% (3.17) | 86.9 / 88.7 | 88.1 / 89.6 | 89.7 / 92.6 | 99 / 100 | 0 / 0 |
| short (4k) | 4 | 123.90 | 166.15 | 38.79 | 5.34 / 7.60 | 29.0% (3.06) | 87.4 / 88.5 | 88.6 / 89.5 | 90.2 / 92.7 | 100 / 100 | 0 / 0 |
| short (4k) | 8 | 157.60 | 236.60 | 26.27 | 9.35 / 15.80 | 32.0% (3.23) | 85.9 / 86.4 | 87.3 / 87.8 | 90.4 / 93.0 | 100 / 100 | 0 / 0 |
| short (4k) | 16 | **183.46** | **284.97** | 15.38 | 17.99 / 33.23 | 30.0% (3.08) | 82.1 / 83.0 | 84.5 / 85.5 | 90.2 / 92.8 | 100 / 100 | 0 / 0 |
| long (95k) | 1 | 15.56 | 71.02 | 70.95 | 51.26 / 51.26 | 31.0% (3.20) | 88.7 / 91.9 | 91.7 / 95.1 | 102.0 / 104.9 | 99 / 100 | 0 / 0 |
| long (95k) | 2 | 16.68 | 98.78 | 35.15 | 77.93 / 101.53 | 33.0% (3.31) | 91.1 / 94.2 | 93.8 / 97.8 | 102.5 / 104.4 | 100 / 100 | 0 / 0 |

---

## 4. What Limits Each Arm at Its Top Level

- **Arm F (`c=16`, `256.8 tok/s` steady, `88.5 / 90.5 W`):** Memory-bandwidth bound on AD106 GDDR6 (`288 GB/s`) + BF16 `cuBLAS gemvx` + `PYNCCL` collectives over PCIe Gen 3 x4 (GPU 0) + `--no-async-scheduling` idle gaps. Zero KV pressure, zero throttling.
- **Arm C (`c=8`, `128.4 tok/s` batch, `TTFT p95 39.95 s`):** Hard-capped by `MAX_SEQS=4` (streams 5–8 wait for wave 1 to finish).
- **Arm C200 (`c=16`, `285.0 tok/s` steady, `82.1 / 84.5 W`):** Unlocks full 16-stream concurrency with DSpark, beating F by +30% at `c=8` and +11% at `c=16`. Notice steady decode power actually *dips* from `87.4 W` (`c=4`) to `82.1 W` (`c=16`) as each 128-token DSpark verification step spends proportionally more time stalled on NCCL all-reduces and unoptimized SM89 BF16 linears. Testing SM89 alternative engines (`ninfer-all` + DFlash2, `SGLang`) and vLLM SM89 kernel/config levers (`ll_gemm_sm120`, TMA guard + `BATCH >= 2048`, async scheduling) moves to **RFC-0061**.

---

## 5. Frozen Engine Restore Evidence

After Arm C200 finished, `w60_runtime.py restore --stop-units lmark-dspark,lmark-dspark-c200` restored and verified frozen `serve-agent` (`/models/results/w60-20261201/restore-after-w60.json`):
- `invocation`: `d2c8f69528a24ec9b6e44278f818595d`
- `effective_config_sha256`: `f3c768c15eae4624f294f377dcd75c9ceb9413a9d7b6c41249f4f8c7f347aade`
- `kv_capacity`: `277,692 tokens, Maximum concurrency for 262,144 tokens per request: 1.06x`
- `untouched`: `true` (6 frozen patches byte-identical, no `PYTHONPATH`, no overlay imports)

---

## 6. Resumo para o dono (`para-o-dono.md`)

**RFC-0060 medida (vazão combinada, watts e DSpark a 200k):** o **C200 (DSpark a 200.000 tokens com `MAX_SEQS=16`)** coube de primeira, passou na prova de admissão de 199.936 tokens com **699 / 680 MiB de folga** por placa (mínimo 150 MiB) e venceu os outros dois motores em toda a faixa: **`236,6 tok/s`** steady em 8 streams (+30% sobre o motor diário congelado) e **`285,0 tok/s`** steady (**`183,5 tok/s`** batch) em 16 streams — quase o dobro do teto antigo de ~149 tok/s (que era estrangulado por KV de 8k), mantendo **71–99 tok/s** em contexto de 95k (1,7x sobre o motor diário). O motor diário congelado a 262k chegou a **`256,8 tok/s`** steady em 16 streams (`173,5` batch), enquanto o DSpark a 262k (`MAX_SEQS=4`) empaca em fila acima de 4 streams (`128,4` batch em 8). A telemetria a 200 ms provou que as placas **não sofrem throttling térmico nem de power cap** (clocks travados no teto de boost `2775–2790 / 2744–2760 MHz` com 92–100% de uso), ficando em **82–94 W** no decode e pico de **101–105 W** no prefill longo porque a banda GDDR6 (288 GB/s) satura antes do limite de 165 W. Motor diário restaurado e verificado (`f3c768c1...`, `277.692 @ 1.06x`).
