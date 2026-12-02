# W63 Report: Inkling-2-Mini Community Variants Shootout & `N=3` Base vs `N=3` Prime `01-viewer` Eval (`262k-dspark-s8-dynspec`, `maxTokens=65536`)

- **Date:** 2026-12-01 – 2026-12-02
- **Operator:** lmark Lead (Antigravity / Gemini 4 Neon High)
- **Hardware:** `gpu-host-os:gpu-workbench` (`2× RTX 4060 Ti 16GB`, SM89 Ada, BF16 KV only, 6 frozen vLLM patches untouched)
- **Engine Profile:** `262k-dspark-s8-dynspec` (`MAX_LEN=262144`, `MAX_SEQS=8`, `KV_BYTES=5250000000`, `BATCH=1024`, CUDA graphs `48/48`, dynamic DSpark `[[1,4,7],[5,8,5]]`, `conv-tail-fix` + `LMARK_SM89_NO_TMA=1` + `LMARK_SM89_ADA_STAGES=1`)
- **Workbench results dir:** `/models/results/w63-20261201/`

---

## 1. Executive Summary

1. **`nokeepai/Inkling-2-Mini-Prime` is the clear overall winner and is now promoted live on `serve-agent` (`262k-dspark-s8-dynspec`):**
   - **Throughput record at full `262,144` context:** **`121.80 tok/s`** steady decode at 1 stream (`+42.7%` vs Base `85.37 tok/s`), **`220.26 tok/s`** at 4 streams, and **`315.01 tok/s`** (peak **`327.09 tok/s`**) at 8 streams — driven by DSpark speculative acceptance jumping from **`~33%` → `54.0%` (1s) / `52.0%` (8s)**.
   - **`262,080`-token admission:** **PASS (`6/6`)**, identical `199 / 180 MiB` headroom, `0` OOM, `0` preemptions.
   - **`fixture-v2` (40 pinned Python coding slots):** **`39/40 PASS`** (`0` loops, `0` caps — identical quality score to Base `39/40`), writing **`25,379` tokens** vs Base `62,067` (**`-59.1%`**) in **`253.1 s`** vs `687.9 s` (**`2.72×` faster**).
   - **Real 300-turn agentic coding (`tasks/01-viewer`, `N=3` Base vs `N=3` Prime, `maxTokens=65536`, `effort=high`):**
     - **Base (`N=3`):** **`3/3` official PASS**, median **`99.4 min`** (`5,962.7 s`), median `260,821` output / **`94,341` reasoning** tokens, `1 / 2 / 2` compactions.
     - **Prime (`N=3`):** **`52.6 min` median (`3,157.3 s`)** (**`1.89×` faster than Base**, **`3.28×` faster than Series B `172.4 min`**!), median `191,070` output / **`42,583` reasoning** tokens (**`-54.9%` reasoning tokens**!), **`2 / 1 / 1` compactions** (eliminates a full compaction on 2/3 runs!).
     - **Quality verification on Prime `N=3`:** Runs 1 (`90.1 m`) and 2 (`52.6 m`) passed official `--app-gate` (`passed=true`, `validate=true`). Run 3 (`52.0 m`) had its `app-gate` skipped at `09:32:52Z` solely because Ubuntu `unattended-upgrades` updated host `/usr/bin/jq` (`1.8.1-4ubuntu2 → 1.8.1-4ubuntu2.1`) at `09:28:47Z` (3m 54s before `t_end`), changing `observed_runtime_digest`. Independent verification of Run 3's sealed `workspace-final.tar.zst` confirmed: `node scripts/build.mjs` PASS (`24 runs, 6 systems, 2 tasks`), `node --test test/*.test.mjs` **`40/40 PASS (0 fail)`**, `scripts/serve.mjs` `HTTP 200 OK` (`18,750 B`), and hidden-fixture build PASS (`39 runs, 9 systems, 2 tasks`).
2. **Real-world compatibility traps caught & published in `namastex888/inference-recipes` (`VARIANTS.md`):**
   - **`dealignai/Inkling-2-Mini-UNCENSORED-NVFP4` FAILS vLLM boot:** safetensors header saved `w13_weight_scale` / `w2_weight_scale` with dtype `U8` (`torch.uint8`) instead of `F8_E4M3` (`torch.float8_e4m3fn`). Header check confirmed **`OpenUncensored/Inkling-2-Mini-Uncensored`** (`18.80 GiB` + `mtp.safetensors`) preserves proper `F8_E4M3` dtypes.
   - **`sergiogmn/Inkling-2-Mini-Cyber-LoRA` (`6.6 MiB`, BF16 `layers.{4..23}.self_attn.o_proj.linear` only):** loads natively in vLLM `--enable-lora --max-lora-rank 16` alongside NVFP4 + DSpark and captures 24 LoRA CUDA graphs, missing `262k-s8` by just `20 MiB` due to `cudagraph_specialize_lora=True` (fits cleanly at `200k` or with `cudagraph_specialize_lora=false`).
3. **`lmark` jail & sandbox bug fix (`3dadcaa`):**
   - Fixed false positive in `internal/sandbox/check.go` where non-secret `GIT_AUTHOR_NAME` / `GIT_AUTHOR_EMAIL` triggered the `"AUTH"` substring check in `environment-clean`. All 6/6 overnight `01-viewer` runs completed with zero `omp ask` git-identity blocks!

---

## 2. Variant Shootout Matrix (`262k-dspark-s8-dynspec`, BF16 KV)

| Variant | `262,080` Admission | 1s @ 4k (Accept) | 4s @ 4k | 8s @ 4k (Peak) | 1s @ 95k / TTFT | `fixture-v2` (40 slots) | `fixture-v2` Tokens (Wall) | Deep-Chat Median Tokens (Reason Chars) | Tool / Prefix Cache / Sec Refusals |
|---|---|---:|---:|---:|---:|---:|---:|---:|---|
| **Base `Inkling-2-Mini`** | PASS (`199/180 MiB`) | `85.37 tok/s` (`~33%`) | `~186 tok/s` | `263.48 tok/s` | **`74.56 tok/s`** / `51.2 s` | `39/40` (`0` loop) | `62,067` (`687.9 s`) | `6,700` (`23,292`) | PASS / `99.67%` / `0/5` |
| **`Inkling-2-Mini-Prime`** | PASS (`199/180 MiB`) | **`121.80 tok/s` (`54.0%`)** | **`220.26 tok/s`** | **`315.01 tok/s` (`327.09`)** | `62.64 tok/s` / `51.65 s` | `39/40` (`0` loop) | **`25,379` (`253.1 s` · `2.72×`)** | **`1,227` (`1,017` · `-81.7%`)** | PASS / `99.67%` / `0/5` |
| **`dealignai` UNCENSORED** | FAIL (vLLM boot `U8 != F8_E4M3`) | — | — | — | — | — | — | — | Use `OpenUncensored` (`F8_E4M3`) |
| **`sergiogmn` Cyber-LoRA** | Loads LoRA, `-20 MiB` at `262k-s8` | — | — | — | — | — | — | — | Use `200k` or disable LoRA CG spec |

---

## 3. Official `lmark` `tasks/01-viewer` Series (`maxTokens=65536`, `effort=high`)

| Run | Model | Wall-Clock | Output Tokens | Reasoning Tokens | Requests | Cache Read | Compactions | Gate Verdict |
|---|---|---:|---:|---:|---:|---:|---:|---|
| Base #1 | `thinkingmachines/Inkling-2-Mini` | `4,085.9 s` (`68.1 m`) | `244,139` | `79,968` | `214` | `29.4M` | `1` | **PASS** |
| Base #2 | `thinkingmachines/Inkling-2-Mini` | `6,336.2 s` (`105.6 m`) | `306,280` | `95,353` | `434` | `55.5M` | `2` | **PASS** |
| Base #3 | `thinkingmachines/Inkling-2-Mini` | `5,962.7 s` (`99.4 m`) | `260,821` | `94,341` | `233` | `28.4M` | `2` | **PASS** |
| **Base Median (`N=3`)** | — | **`5,962.7 s` (`99.4 m`)** | **`260,821`** | **`94,341`** | `233` | `29.4M` | `2` | **`3/3` PASS** |
| Prime #1 | `nokeepai/Inkling-2-Mini-Prime` | `5,403.5 s` (`90.1 m`) | `244,700` | `60,269` | `311` | `37.9M` | `2` | **PASS** |
| Prime #2 | `nokeepai/Inkling-2-Mini-Prime` | **`3,157.3 s` (`52.6 m`)** | **`180,612`** | **`41,436`** | `171` | `15.6M` | **`1`** | **PASS** |
| Prime #3 | `nokeepai/Inkling-2-Mini-Prime` | **`3,119.4 s` (`52.0 m`)** | **`191,070`** | **`42,583`** | `181` | `19.6M` | **`1`** | `runtime` lock skipped (06:28 host `jq` apt update); app verified **`40/40` tests + build + HTTP 200 + hidden fixtures PASS** |
| **Prime Median (`N=3`)** | — | **`3,157.3 s` (`52.6 m`, `1.89×` faster!)** | **`191,070` (`-26.7%`)** | **`42,583` (`-54.9%`)** | `181` | `19.6M` | **`1`** | **`2/2` gated PASS + #3 verified PASS** |
