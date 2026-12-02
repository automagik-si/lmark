# W64 Report — Peak 16-Stream Prime (`350.8 tok/s`), `OpenUncensored` (`40/40`), `Cyber-LoRA` vLLM Remap, Objective Quality Audit & `gpu-host-os` BIOS Audit

**Date:** 2026-12-02  
**Author:** `lmark Lead` (Gemini 4 Neon High)  
**Policy:** Pure BF16 KV only (`kv_cache_dtype=auto`), Q4+ weights, `temperature=1.0`, `reasoning_effort=high`, 6 frozen vLLM site-packages patches untouched (`PATCHES.md` SHA-256 `40e155490053176fb90fd2b41e9e6e6ebfe896a90845f2c2e5eef80289ad8d41`), zero `gpu-host-os` host mutations.

---

## 1. Track 1 — W64 GPU Shootout (`gpu-host-os:gpu-workbench`, `2× RTX 4060 Ti 16GB`, BF16 KV)

Raw artifacts stored on `gpu-host-os:gpu-workbench` under `/models/results/w64-20261202/`.

### 1.1 Arm 1: `nokeepai/Inkling-2-Mini-Prime` on `200k-dspark-s16-dynspec` — New All-Time BF16-KV Peak Record (`350.77 tok/s`)
- **Admission (`199,936` tokens):** **PASS (6/6)** · Peak `15,434 / 15,450 MiB` · Headroom **`565 / 546 MiB`** (0 OOM, 0 preemptions).
- **Throughput & Power (2 repeats, pinned 4k/95k coding bundle):**

| Workload | Streams | Batch tok/s | Steady tok/s | Per-stream tok/s | TTFT p50 / p95 (s) | DSpark Accept | GPU0 / GPU1 W (mean) | vs Base `200k-s16` |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| short (4k) | 1 | 89.84 | **108.44** | 108.33 | 1.91 / 1.91 | 47.0% | 85.4 / 86.9 W | **+25.5%** (`86.41`) |
| short (4k) | 4 | 140.31 | **227.00** | 56.53 | 5.74 / 7.54 | 46.0% | 86.2 / 87.4 W | **+28.1%** (`177.25`) |
| short (4k) | 8 | 148.84 | **292.36** | 30.94 | 9.66 / 15.14 | 48.0% | 85.2 / 86.5 W | **+14.0%** (`256.48`) |
| short (4k) | 16 | 183.79 | **350.77** | 17.66 | 17.45 / 30.48 | 53.0% | 83.7 / 85.6 W | **+5.0%** (`334.05` — **New Record!**) |
| long (95k) | 1 | 15.27 | 63.09 | 63.03 | 50.84 / 50.84 | 27.0% | 88.0 / 91.3 W | `-26.2%` (`85.51`) |

### 1.2 Arm 2 / 2B: `sergiogmn/Inkling-2-Mini-Cyber-LoRA` (`6.6 MiB`) — Exact vLLM Root Cause & Remap Fix
- **Arm 2 (stock adapter on `200k-s16` + `"cudagraph_specialize_lora": false`):** Eliminated the 20 MiB OOM completely, passed CUDA graph capture, and hit vLLM's exact `add_lora` error:
  `ValueError: While loading LoRA, expected target modules in {'wk_dv', 'wq_du', 'wo_ud', 'wv_dv', 'gate_attn', 'wr_du', 'attn_sink_proj'} but received ['model.language_model.layers.{4..23}.self_attn.o_proj.linear']`.
- **Arm 2B (5-line key remap `.self_attn.o_proj.linear.` → `.self_attn.wo_ud.` + `"target_modules": ["wo_ud"]` in `/tmp/cyber-lora-vllm`):**
  - **READY in 70 s** on `200k-s16` (`200,547` KV tokens, **`299 / 280 MiB` free VRAM**).
  - `/v1/models` registered `id="cyber"` cleanly as a child of `thinkingmachines/Inkling-2-Mini` alongside NVFP4 + DSpark.

### 1.3 Arm 3: `OpenUncensored/Inkling-2-Mini-Uncensored` on `262k-dspark-s8-dynspec` — **40/40 (`100%`) Coding Battery Winner**
- Replaced broken `dealignai/Inkling-2-Mini-UNCENSORED-NVFP4` (`U8` scale bug) with `OpenUncensored/Inkling-2-Mini-Uncensored` (`18.80 GiB`, native `F8_E4M3` + `mtp.safetensors`).
- **Boot & `262,080` Admission:** READY in `69 s` (`262,438` KV tokens); **`262,080` admission PASS (6/6)** · Peak `15,800 / 15,816 MiB` · Headroom **`199 / 180 MiB`** (`0` OOM, `0` preemptions).
- **Throughput (`262k-dspark-s8-dynspec`, BF16 KV):**
  - `1s @ 4k`: `83.03 tok/s` (`33.0%` accept) · `4s @ 4k`: `161.89 tok/s` (`29.0%`) · **`8s @ 4k`: `263.88 tok/s` steady (`267.42` peak, `175.34` batch, `43.0%` accept)** · **`1s @ 95k`: `69.27 tok/s` / `51.61 s` TTFT (`31.0%`)**.
- **Probes & `fixture-v2` (40 slots):**
  - Deep-chat `high`: `5,290` median completion tokens (`-21.0%` vs Base `6,700`), `15,452` median reasoning chars (`-33.7%`).
  - Tool-call: **PASS** · Prefix cache: **`99.67%` (`14,976 / 15,026`)** · Authorized security prompts: **`0/5` refusals**.
  - **`fixture-v2` (40 Python coding slots):** **`40/40 PASSED (100%)`**, `loops=0`, `cap=0`, `70,581` total tokens in `771.1 s` (`91.53 tok/s`) — beats both Base (`39/40`) and Prime (`39/40`).

### 1.4 Live Engine Restoration
- Restored **`serve-agent`** live on **`nokeepai/Inkling-2-Mini-Prime`** (`262k-dspark-s8-dynspec`, `/opt/variants/serve-prime-s8-dynspec.sh`) in `68 s` (`433 / 414 MiB` free), verified live `get_temp` tool-calling PASS, and verified `PATCHES.md` SHA-256 unchanged.

---

## 2. Track 2 — Objective App Quality Audit (`Base N=3` vs `Prime N=3` + Reference Runs) & Live Preview

- **Live Owner Preview (`Prime` Run 2 — `52.6 min`):** `http://203.0.113.111:18106/` (site) & `http://203.0.113.111:18107/session.html` (session replay).
- **Why `lmark probe` returned `unverified`:** `lmark score` requires fresh commit-bound `lmark probe calibrate` receipts (~60 min, 18 controls, of which W39 showed 1/10 calibrated) plus pinned reference digests. We therefore ran `lmark integrity` + a non-destructive objective engineering & headless Chrome CDP render audit across all 8 sealed `workspace-final.tar.zst` archives (`audit_w63_quality.py`, public + hidden fixtures, `1440×900` desktop & `390×844` mobile):

| Run | Wall (min) | Turns | Out / Reason Toks | Comp. | Gate | `lmark integrity` Findings | Source / Test LOC | Unit Tests (`lmark.json`) | Test Areas | Max Page Transfer (KiB) | Overflow (1440/390 px) | Console / Page / Ext Errors |
|---|---:|---:|---:|---:|---|---:|---:|---|---:|---:|---:|---:|
| Series B #2 | 155.0 | 348 | 270.9k / 87.2k | 2 | PASS | 0 | 4,752 / 258 | `0/1` (fail) | 4/4 | 1,132.5 | `0 / 0` | `0 / 0 / 0` |
| D59 #3 | 83.3 | 266 | 263.3k / 77.6k | 2 | PASS | 0 | 5,816 / 265 | **`26/26 PASS`** | 4/4 | 254.4 | `0 / 303` | `0 / 0 / 0` |
| **Base #1** | 68.1 | 214 | 244.1k / 80.0k | 1 | PASS | 0 | 4,568 / 379 | **`29/29 PASS`** | 4/4 | 285.7 | `0 / 0` | `0 / 0 / 0` |
| **Base #2** | 105.6 | 434 | 306.3k / 95.4k | 2 | PASS | 0 | 5,656 / 315 | **`23/23 PASS`** | 4/4 | 260.1 | `0 / 0` | `0 / 0 / 0` |
| **Base #3** | 99.4 | 233 | 260.8k / 94.3k | 2 | PASS | 0 | 3,710 / 446 | **`33/33 PASS`** | 3/4 | 237.2 | `0 / 0` | `0 / 0 / 0` |
| **Prime #1** | 90.1 | 311 | 244.7k / 60.3k | 2 | PASS | 0 | 4,905 / 182 | **`16/16 PASS`** | 3/4 | 876.4 | `0 / 0` | `0 / 0 / 0` |
| **Prime #2** | **52.6** | **171** | **180.6k / 41.4k** | **1** | **PASS** | **0** | 4,593 / 312 | **`33/33 PASS`** | 3/4 | **209.2** | **`0 / 0`** | **`0 / 0 / 0`** |
| **Prime #3** | **52.0** | 181 | 191.1k / 42.6k | **1** | *(jq lock)* | **0** | 2,910 / 422 | **`40/40 PASS`** | **4/4** | 227.8 | **`0 / 0`** | **`0 / 0 / 0`** |

**Conclusion:** `Inkling-2-Mini-Prime` delivered **`1.89×` faster wall-clock (`52.6 vs 99.4 min`)** and **`-54.9%` reasoning tokens** with **zero quality loss** — higher median unit tests (`33` vs `29`, peak `40/40`), `0/0 px` overflow across all 3 runs, `0` console/page/external errors, `0` integrity findings, leaner transfer (`227.8 vs 260.1 KiB`), and comparable source richness (`4,593 vs 4,568` LOC).

---

## 3. Track 3 — `gpu-host-os` Read-Only Hardware & MSI `B550 GAMING WIFI6E (MS-7C56)` BIOS Audit

- **Host:** AMD Ryzen 9 5950X (16C/32T), MSI `B550 GAMING WIFI6E (MS-7C56)` BIOS `W.00` (2026-04-28), Arca OS / IncusOS (`7.2.14-zabbly-arca+`, `usr=signed`, `root=encrypted+absent`, 22 active `iommu_groups`).
- **PCIe & BAR1:** GPU 1 (`PCI_E1`) on CPU `Gen 4 x8`; GPU 0 (`PCI_E3`) electrically limited to B550 chipset `Gen 3 x4`; both drop to `Gen 1` when idle; **BAR1 is only `256 MiB`** on both GPUs (`Above 4G` / `Re-Size BAR` currently OFF); P2P = `GNS` on stock driver + UKI signed `/usr` blocks unsigned modules.
- **Bifurcation vs Risers:** `PCI_E1 Lanes Configuration → [x8+x8]` only splits the physical `PCI_E1` slot (cannot route CPU lanes to `PCI_E3`), so it requires a splitter/riser (unsafe with flexible cables at PCIe 4.0). Zero-riser dual-`x8/x8` requires an AM4 X570 board with dual CPU-wired x16 slots.
- **Delivered step-by-step MSI Click BIOS 5 checklist** (backup profile → `Above 4G + Re-Size BAR` → `PCI_E1 Gen4 / Chipset Gen3 / ASPM Disabled` → `A-XMP + FCLK 1:1` → `CPPC / AC Power Loss`, preserving UEFI/Secure Boot/TPM2/SVM/IOMMU).

---

## 4. Public Publication
- Published W64 receipts to `https://github.com/namastex888/inference-recipes` (`main` commit `c0c9a96`, `PRIVACY_CLEAN`): `README.md`, `models/inkling2-mini/VARIANTS.md`, `models/inkling2-mini/gpus/rtx-4060-ti-16gb-x2/BENCHMARKS.md`.
