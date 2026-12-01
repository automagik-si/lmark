# lmark experiment ledger: GPU setup to series D59 (2026-11-26 to 2026-12-01)

Compiled 2026-12-01 for the agent that takes over from the lmark Lead. It records every experiment on the serving
stack, the GPUs and the timed agent runs, from the NVIDIA driver install on gpu-host to the end of series D59. Every number
comes from a source file named next to it. Nothing here was re-measured; the compiler ran nothing on a GPU.

## How to read this file

- **Hardware.** Host `gpu-host` (Arca OS on IncusOS), board MSI B550 (MS-7C56), 130 GiB RAM, no iGPU; two RTX 4060 Ti
  16 GB (AD106, SM89 / compute capability 8.9) at PCI 0000:04:00.0 and 0000:2b:00.0, joined only through the PCIe host
  bridge (no P2P). Container `gpu-workbench` in Incus project `arcak-svc`.
  Source: `RYZ` L33-35, L205-211; `rfcs/0058-serving-equivalence-and-decode-profile.md` L541-569.
- **Model.** Inkling-2-Mini: 26.4B parameters, MoE with 128 experts and 8 per token, 24 layers with the middle 12 run
  three times, sliding window 1,024 on 20 of 24 layers. NVFP4/MXFP8 checkpoint ~20 GB plus `mtp` 0.64 GB; GGUF
  UD-Q3_K_XL 13.6 GB, UD-Q4_K_XL 17.6 GB, mmproj 0.64 GB, DSpark drafter 0.5 GB. Source: `RYZ` L123-133; exact bytes and
  SHA-256 in `VER` L105-114.
- **Harness.** omp 19.2.1, profile `inkling` (later `inkling-bench-high` for high effort), jailed with bubblewrap,
  one lmark relay per run.
- **Abbreviations for sources outside this repository:**
  - `RYZ` = `~/ops-notes/gpu-host-state-20261126.md` (orchestrator seat's running state file for
    gpu-host and the workbench, 2026-11-26 to 2026-11-28).
  - `UNL` = `~/ops-notes/nvidia-unlock-pack-report.md` (gpu-unlock pack worker report).
  - `VER` = `~/ops-notes/gpu-workbench/VERSIONS.md` (copy of `/models/VERSIONS.md`).
  - `REC <system>/<n>` = run record `~/.local/share/lmark/runs/01-viewer/<system>/<n>/measurements.json` on the build
    host. System ids: `MED` = `omp-19.2.1_inkling-2-mini_nvfp4_think-medium`, `HIGH` =
    `omp-19.2.1_inkling-2-mini_nvfp4_think-high`, `DSP` = `omp-19.2.1_inkling-2-mini_nvfp4-dspark_think-high`.
- **Paths.** Repo-relative paths are in the lmark repository. Paths under `/models/` are inside `gpu-workbench`.
  Workbench scripts are mirrored at `~/ops-notes/gpu-workbench/run/`.
- **Labels on numbers.** "Measured" numbers are as the source records them. "Estimate" marks arithmetic or inference
  that no reading confirmed. "Computed for this ledger" marks figures the compiler derived from run records (method
  given). "Not recorded" means no source read for this ledger holds the value.
- **Who.** Workers are numbered W##. The GPU workers W38-W53 ran on Codex `gpt-6.2-sol` per their reports; W54-W59 ran
  on Claude Fable 5.2. The lmark Lead is a herdr bot seat; the orchestrator seat (`seat-8f5c69`) ran the 2026-11-28 campaign through workers
  and its own agent. The owner's own terminals are `seat-235ed3` and `seat-0e3257`.
- **Times** are UTC throughout.

## 1. Summary

| ID | Date (UTC) | Question | Result in one line | Verdict |
|---|---|---|---|---|
| H1 | 2026-11-26 | Install the NVIDIA driver on gpu-host | 620.70.06 (pack 202611132028) installed; live load refused by lockdown; needs a reboot | Done; loaded at the H4 reboot |
| H2 | 2026-11-26 | Build the community gpu-unlock into the driver pack | Pack 202611262121 built, 4 VM proofs PASS; unlock on the real cards unprovable in a VM; staged, never published | Never applied |
| H3 | 2026-11-26 21:08 | Create `gpu-workbench` and install the engines | Container up; llama.cpp mainline b12774 + Unsloth b12649, vLLM nightly 0.34.1rc1.dev230; SGLang after a Rust install | Done |
| H4 | 2026-11-27 20:10 | Reboot to load the driver (and unlock) | Stock driver active, both cards bound, CC 8.9; `nvidia-prepare` shows no gpu-unlock lines | **Unlock not active** |
| H5 | 2026-11-28 05:10-05:23 | Attach both GPUs to the container | `GPU devices are forbidden` (restricted project); owner allowed GPUs by hand; torch sees 2 x (8, 9) | Done |
| E1 | 2026-11-28 ~05:23-05:41 | How to fit llama.cpp on 2 x 16 GB | `-ngl auto`; f16 KV: Q4 fits 20 slots; q8_0: 32; tensor split not implemented | Sizing rules |
| E2 | 2026-11-28 05:48 | Does each llama.cpp build batch streams? | Unsloth 40 -> 171 tok/s at 1 -> 20 streams; mainline 16 -> 10 (no batching); cards 50-70 W | Mainline dropped |
| E3 | 2026-11-28 05:58 | Do vLLM, SGLang and tensor split start on SM89 as shipped? | All refused (capability 90; NVFP4 experts need SM100+; split mode not implemented) | Led to the SM89 patches |
| E4 | 2026-11-28 06:02-07:14 | Baseline: Unsloth Q4 layer split, f16 KV, 20 slots | 28.2-60.4 tok/s total (4k), 19.9-36.6 (8k); 42 tok/s per stream | Baseline |
| E5 | 2026-11-28 07:15-08:20 | q8_0 KV instead of f16 | 32.3-64.5 (4k), 24.1-38.9 (8k); "7-32% faster" later corrected | KV quantisation later refused by the owner |
| E6 | 2026-11-28 08:18-09:08 | Two Q3 replicas, one per card | Plateau ~89 tok/s (4k), ~63 (8k) from 4 streams; 46 tok/s per stream | Fastest llama.cpp; Q3 rejected by the owner |
| E7 | 2026-11-28 09:08-10:54 | llama.cpp with the DSpark drafter | Slower at every level; 25 vs 42 tok/s per stream | Rejected |
| E8 | 2026-11-28 10:54-12:03 | 16 slots without drafter (control for E7) | 29.1-61.0 (4k), 20.1-36.7 (8k); drafter costs 30-45% | Corrected the E5 reading |
| E9 | 2026-11-28 12:03-13:49 | KV in host RAM (`--no-kv-offload`) | 0.38 tok/s | Aborted |
| E10 | 2026-11-28 ~14:00 | Save and restore llama.cpp KV on NVMe | Save 0.22-0.26 s, restore 0.46-0.74 s vs cold prefill 3.6-7.6 s | Works; page-cache caveat |
| E11 | 2026-11-28 to 14:13 | Can vLLM NVFP4 run on SM89 with patches? | Boots; quick bench 51.2 tok/s (1 stream), 94.8 (4 streams) at 4k | Patches kept |
| E12 | 2026-11-28 14:17-14:47 | Full vLLM row, TP2 + EP2, async on | 51.3 / 95.2 / 118.8 / 148.8 / 146.8 (4k); 42.6-89.5 (8k); KV-bound | Highest combined tok/s measured |
| E13 | 2026-11-28 14:50 | FlashInfer PCIe IPC all-reduce | Workers die: peer access not supported | Blocked (needs P2P) |
| E14 | 2026-11-28 14:50-14:57 | Async scheduling off | Same KV bytes hold 35,156 tokens vs 19,669; 141.7 vs 148.8 tok/s at 16 streams | Adopted later for 256k |
| E15 | 2026-11-28 to 15:39 | Phase A vLLM tuning at 16/32 streams (vt01, vt02) | 147.1 (async) vs 153.7 (no async) at 4k, 32 streams | Stopped by the owner at vt05 |
| E16 | 2026-11-28 16:21 | Does 262,144 context fit? | KV 277,692 tokens, 1.06x concurrency, 15.05 GB per card | Became the daily engine |
| E17 | 2026-11-28 16:49-17:02 | Real agent tasks on the 256k engine (agentbench l1) | 10/10 tasks, median 64 s, 40.4 tok/s, cache hit 91.3% | Handed to lmark |
| R1 | 2026-11-28 18:50-18:59 | lmark runner and telemetry first light on the engine | Smoke run done in 3.778 s; idle cards ~17.3 W total | Tooling proven |
| R2 | 2026-11-29 03:55-04:10 | P1-P4 engine tests (smoke, watchdog, relay drop, new session) | P1 done, P2 stalled by watchdog, P3 infra-fail, P4 works | Three runner findings |
| R3 | 2026-11-29 05:59-07:19 | First timed task-1 run (lmark 0.1) | 4,811.8 s, done, 145,270 output tokens, 1 compaction | 0.1 shipped |
| R4 | 2026-11-29 before 12:10 | W37 fixes: P1 rerun, think-high smoke | Both done | High effort used from then on |
| R5 | 2026-11-29 | W5 "tuning series" | Tooling only (`lmark experiment verdict`, `series verdict`), synthetic records | No timed RFC-0009 experiment ever ran |
| Q1 | 2026-11-29 14:53-17:29 | gate/1: NVFP4 vs Q8 log-probs; patch isolation | Mean abs dlogprob 0.212 / 0.281 / 0.285 vs bar 0.20 | A fails gate/1 |
| Q2 | 2026-11-29 17:46-19:51 | gate/2: KL vs a Q4_K_M control | NVFP4 KL infinite from rounding at 207 positions; Q4 0.0015-0.0022 | Metric revised (gate/3) |
| C1 | 2026-11-29 19:59-20:01 | Decode profile (W46) | Blocked at admission: 15.30 GiB free vs 15.31 needed | Retried at 0.97 |
| Q3 | 2026-11-29 ~20:06 | gate/3 (a) numerical | NVFP4 mean 0.00082 / 0.00158 / 0.00115 vs Q4 control 0.0016 / 0.0015 / 0.0022 | Pass; coding window refused (HTTP 400) |
| Q4 | 2026-11-29 20:12-20:19 | gate/3 (b) coding | 3/4 qualified tasks | **A fails (final)** |
| C2 | 2026-11-29 20:22-20:24 | Decode profile retry (W49) | 18.01 ms/token at 8k; `nsys` option rejected | Partial |
| C3 | 2026-11-29 20:28-20:32 | Decode profile (W52) | 18.99 / 27.51 ms per token traced at 8,192 / 150,000; full breakdown | (C) done |
| Q5 | 2026-11-29 20:37-20:38 | Pre-D gate 1 + Patch 5 op-test (W50) | Loops in both engines; synthetic op-test 23/23; live capture failed | Partial |
| Q6 | 2026-11-29 20:43-20:44 | Patch 5 op-test capture (W50b) | 42/42 captured within tolerance | Pass |
| Q7 | 2026-11-29 20:46-22:46 | fixture-v2 sampled coding (W53) | Q8 40/40, NVFP4 40/40, 0 loops, 0 caps | Pre-D gate 3 pass; D cleared |
| R6 | 2026-11-30 01:58-10:54 | Series B: frozen engine, high effort, N=3 | Median 10,346.3 s, MAD 1,043.6 s, 3/3 done and gated | Baseline for D |
| D1 | 2026-11-30 ~03:06 | D plan (W54, no GPU) | Page arithmetic: 299 of 5,340 pages free at 262,144 | Plan |
| D2 | 2026-11-30 10:56-11:06 | D probes (W55) | Async, DSpark, BATCH 2048 refused; BATCH 1280 and KV offload boot; PCIe IPC dies | No timed arm at 262,144 |
| S1 | 2026-11-30 11:14-11:19 | DSpark diagnostic at 8,448 (W56) | 1.49x median speed-up; acceptance 33.2%; greedy output diverges | RFC-0059 written |
| S2 | 2026-11-30 12:34-12:38 | DSpark at 262,144, routes A and B (W57) | KV fits; every probe OOM at CUDA graph capture | Route C (A+B) |
| S3 | 2026-11-30 12:52-14:04 | Route C, `MAX_SEQS` 4 (W58) | Boots, headroom 378-397 MiB, 1.56x; prefix cache never hits | Fix needed |
| S4 | 2026-11-30 17:02-17:42 | conv-tail prefix-cache fix (W59) | Cached 150k prompt in 0.16-0.30 s vs 87 s; fixture-v2 39/40 | Series cleared |
| R7 | 2026-11-30 19:13 to 2026-12-01 03:05 | Series D59: DSpark route C + fix, N=5 | 4/5 gated, median 5,376.6 s, **1.92x faster than B**; RFC-0010 not met | Fastest measured |
| S5 | 2026-11-30 (commit 22:43) | Streaming output speed by context, B vs DSpark | Weighted 37 vs 92 tok/s | DSpark ~2.5x per stream |
| P1 | 2026-12-01 | Combined tok/s and watts by streams; DSpark at 200k (RFC-0060, W60) | Planned, not run | Pending |

## 2. Host and GPU setup (2026-11-26 to 2026-11-28)

### Did the GPU unlock do anything?

**No.** The pack carrying gpu-unlock (build 202611262121) was built and proven in VMs but was never published to
gpu-host's live update tree, so the owner's reboot on 2026-11-27 loaded the stock driver pack 202611132028 without it.
The orchestrator seat's reading on 2026-11-28 05:10 UTC (`RYZ` L210-211):

> **the gpu-unlock pack (202611262121) was never published, so this reboot loaded the stock driver without the
> unlock.** The unlock still costs one more reboot. `nvidia-prepare` log shows no gpu-unlock lines.

Even if loaded it would not have helped this workload (`RYZ` L186-187):

> The unlock only helps FP16/BF16/TF32 matmul: nothing for int4, int8, fp8 or memory-bound decode.

The pack report adds that the unlock itself was never proven on real hardware: in the VMs gpu_unlock logged
`no supported card at "0000:04:00.0"` and `"0000:2b:00.0"`, and gpu-unlock's README calls Ada support "Experimental"
(`UNL` L25-27). No later source records a second reboot with the pack. `docs/reports/para-o-dono.md` L53-55 and L71-72
repeat the same conclusion for the owner.

### H1. NVIDIA driver install on gpu-host

- **When / who:** 2026-11-26, time not recorded in the lines read; orchestrator seat with the owner's "pode" (`RYZ` L14).
- **Question:** install the NVIDIA driver on gpu-host and make it part of Arca OS.
- **Configuration:** Arca OS `nvidia` application, NVIDIA 620.70.06, pack 202611132028; arca-os draft PR 4
  (`feat/nvidia-default`) makes a machine with an NVIDIA card install it by default (`RYZ` L15-18).
- **Measured:** `needs_reboot: true`; a live load was refused with "Lockdown: insmod: unsigned module loading is
  restricted"; the driver loads only at boot in `nvidia-prepare.service` (`RYZ` L30-32). Cards at 0000:04:00.0 (IOMMU
  group 15) and 0000:2b:00.0 (group 16) (`RYZ` L33-34). gpu-host `auto_reboot` false (`RYZ` L73).
- **Verdict:** installed, not active until a reboot (H4).
- **Source:** `RYZ` L14-18, L30-35, L73.

### H2. gpu-unlock pack build and VM proofs

- **When / who:** 2026-11-26; a pack worker under the orchestrator seat (`UNL` header; `RYZ` L65-72).
- **Question:** the owner asked for the community unlock `github.com/Zagitta/gpu-unlock` "in the same reboot" as the
  driver: "pode, monta o pacote com o desbloqueio" (`RYZ` L19-20).
- **Configuration:** build 202611262121 = NVIDIA 620.70.06 (same driver build as 202611132028) + gpu_unlock 2.0.0
  (commit 7eb51bcc) + its firmware + a hook that loads it from `nvidia-prepare.service`; `nvidia.raw` SHA-256
  `299ca25c…b60c`. Staged at `~/.cache/arca-os/installer/202611100434-gpu-host/updates-unlock-staging`, "not published
  to the live tree" (`RYZ` L65-67; `UNL` L8-14).
- **Measured:** proofs 1-4 PASS in throwaway VMs (install, hook order, no other boot differences, hook failure
  tolerated) and a Secure-Boot-off vTPM VM rebooted with root and swap `unlocked (TPM)` (`UNL` L19-23; `RYZ` L67-70).
- **Not proven:** the unlock on the real AD106 cards (no NVIDIA card in a VM); a hanging gpu_unlock init could hold
  `nvidia-prepare` up to 120 s (`RYZ` L71-72; `UNL` L320-335).
- **Verdict:** never published, never loaded on gpu-host (see H4).
- **Evidence:** `ops-notes/evidence/nvidia-unlock-pack/`; local branch `ops/gpu-host-nvidia-unlock` (`UNL` L32-40).
- **Source:** `RYZ` L19-20, L44-48, L65-73; `UNL` L1-40.

### H3. Workbench container and engine installs

- **When / who:** container created 2026-11-26 21:08 UTC; setup worker under the orchestrator seat (`RYZ` L135-146; `VER` L1-4).
- **Configuration:** 16 CPUs, 24 GiB RAM, 60 GiB root, 150 GiB `/models`, port 8000 (`RYZ` L135-146). Ubuntu 24.04.5,
  NVIDIA userspace 620.70.06 without kernel modules (driver API 13050 = CUDA 13.5), CUDA toolkit 13.2.2 (`VER` L6-37).
  - llama.cpp mainline b12774 (commit 17152752) and Unsloth b12649-mix-c7059d6; both contain sm_89; neither links
    NCCL; no expert-parallel mode in llama.cpp (`VER` L39-57).
  - vLLM 0.34.1rc1.dev230+g54b5e7fa6 (nightly of 2026-11-26), torch 2.14.0+cu132, triton 3.8.0, flashinfer-python
    0.7.4, nvidia-nccl-cu13 2.30.7 (`VER` L59-81).
  - SGLang first failed to build (cargo required) (`VER` L83-93); installed later as 0.5.24.dev2291+gffc106df9 after
    the owner approved a Rust 1.92.0 toolchain (`VER` L120-122; `RYZ` L158-161).
- **Expectations recorded before any GPU run:** vLLM would refuse (capability 90 vs 89); llama.cpp has no expert
  parallel (`RYZ` L148-156).
- **Source:** `RYZ` L135-161; `VER` L1-122.

### H4. Owner reboot of gpu-host

- **When / who:** gpu-host up since 2026-11-27 20:10 UTC; the owner rebooted it himself; read by the orchestrator seat on
  2026-11-28 05:10 UTC (`RYZ` L205-206).
- **Measured:** OS 202611172310, root and swap `unlocked (TPM)`; `active_driver nvidia`, 620.70.06, pack 202611132028,
  `needs_reboot false`; `nvidia0` 0000:04:00.0 and `nvidia1` 0000:2b:00.0, architecture 8.9, CUDA 13.5 (`RYZ` L207-209).
- **Verdict:** driver active; gpu-unlock not loaded (quote above, `RYZ` L210-211).
- **Source:** `RYZ` L205-212.

### H5. gpu_attach to the workbench

- **When / who:** 2026-11-28 05:10-05:23 UTC; orchestrator seat, owner decision.
- **Measured:** 05:14 `GpuWriteFailed`: "GPU devices are forbidden" because project `arcak-svc` is `restricted: true`.
  05:23 the owner chose "allow by hand" (`restricted.devices.gpu=allow`); attach done. In the container: `nvidia0`,
  `nvidia1`, `nvidiactl`, `nvidia-uvm`; torch reports `2 (8, 9)` (`RYZ` L214-231).
- **Verdict:** both cards usable from `gpu-workbench`.
- **Source:** `RYZ` L214-231.

## 3. Engine bring-up and the 2026-11-28 combined-throughput campaign

All entries in this section were run by the orchestrator seat and its workers inside `gpu-workbench` on 2026-11-28. The bench
(`/models/run/bench.sh`, `run-all.sh`, `metrics.py`) used `vllm bench serve` with wikitext prompts of 3,584 tokens
("ctx4k") or 7,680 tokens ("ctx8k") and 512 output tokens, at 1 / 4 / 8 / 16 / 32 simultaneous streams; prompt sets and
hashes in `VER` L95-103. "Total tok/s" is combined output tokens per second across all streams; "per-stream" is the
decode rate of one stream. Every number below is measured unless marked.

### The owner's standing constraints (as they accumulated)

| When (UTC) | Words | Source |
|---|---|---|
| 2026-11-28, during E1 (time not recorded) | "sem quant no kv, use o nvme for kv if needed", "we can even load on ram too" | `RYZ` L232-241 |
| 2026-11-28 ~14:00 | "keep digging it must be possible somehow to use all of them... and no q3, its too shitty. q4 minimum." | `RYZ` L353-356 |
| 2026-11-28 ~14:57 | "approved, conduct all experiments sequentially, autonomously, until you reach maximum performance speed"; standing goals: many streams, highest combined tok/s, weights 4-bit or better (no Q3), no KV quantisation (BF16/f16 KV), NVMe may hold KV | `RYZ` L456-475 |
| 2026-11-28 16:19 | "nao da pra usar com menos de 256k de contexto na pratica ... esse benchmark com numeros teoricos de 4k tokens sao ridiculos, pare imediatamente" | `RYZ` L528-543 |
| 2026-11-29 | "the inkling result was REALLY BAD"; "40tps em duas gpus nao faz sentido"; KV to RAM/NVMe allowed but never below 256k | `STATE.md` L256-268 |
| 2026-11-30 ~13:10 | "não quero abrir mão de qualidade ou velocidade; quantizar KV deixa o modelo burro" | `STATE.md` L99-104 |
| 2026-12-01 | "tentar chegar mais proximo dos 165w ... diminuindo o contexto pra 200k pra ganhar em mais streams de dspark" | `rfcs/0060-combined-throughput-and-power.md` L6-8 |

RFC-0009 also lists quantisation and `kv_dtype` as "Excluded by the owner" from tuning (`rfcs/0009-serving-tuning-protocol.md` L36-45).

### E1. llama.cpp sizing probes

- **When:** 2026-11-28, between the attach (05:23) and the matrix start (05:41:54); exact times not recorded.
- **Configuration / script:** `/models/run/probe.sh`; UD-Q4_K_XL over both cards, UD-Q3_K_XL one per card; KV f16 or
  q8_0; 8,448-token slots.
- **Measured:**
  - `-ngl all -ts 1,1` put 15.9 GB on card 0 and 0.5 GB on card 1 and the KV allocation failed; fix `-ngl auto`.
  - `-kvu` (unified KV) made a 6.7 GB compute buffer per card at 8 slots: removed.
  - q8_0 KV: Q4 over both cards fits 32 slots of 8,448 tokens; 24 with the drafter (mainline needs `-fitt 1536,1024`);
    one Q3 per card fits 4 slots.
  - f16 KV (after the owner's "sem quant no kv"): Q4 fits 20 slots; 16 with the drafter; one Q3 per card fits 2 slots.
  - `--slot-save-path /models/kv-slots` set for later NVMe tests.
  - `-sm tensor`: "LLAMA_SPLIT_MODE_TENSOR not implemented for architecture 'inkling2_loop'".
- **Verdict:** sizing rules for E4-E9; tensor split impossible on this architecture.
- **Source:** `RYZ` L232-246. Research on KV quantisation (q8_0 under 5% slower in community reports; quality is
  model-specific): `RYZ` L247-251.

### E2. Stream batching: Unsloth vs mainline (`conc.sh`)

- **When:** 2026-11-28, reported 05:48.
- **Configuration:** `/models/run/conc.sh`, decode only, short prompts, f16 KV, Q4 over both cards.
- **Measured (combined tok/s):** Unsloth 40 / 63 / 85 / 106 / 150 / 171 at 1 / 2 / 4 / 8 / 16 / 20 streams; mainline
  16 / 12 / 10 / 10 at 1 / 2 / 4 / 8 ("it does not batch streams"); in the f16 matrix mainline decoded 2.5 tok/s per
  stream with 4 streams. **Power:** "Cards draw 50 to 70 W of 165 W in both: the engine, not the GPU, is the limit."
- **Verdict:** mainline dropped from the matrix except one reduced row (never finished, see E9 note).
- **Source:** `RYZ` L252-255.

### E3. vLLM, SGLang and tensor split as shipped

- **When:** matrix restarted 2026-11-28 05:58:36 with `PROMPTS_PER_STREAM=2 MIN_PROMPTS=16 READY_SECS=900`.
- **Measured (errors, logs in `/models/logs/serve-<config>.log`):**
  - vLLM: "The quantization method inkling2 is not supported for the current GPU. Minimum capability: 90. Current
    capability: 89."
  - SGLang: "ValueError: NVFP4 expert computation requires an SM100, SM103 or SM107 GPU"
    (`inkling_common/inkling2_moe.py`, `swizzle_nvfp4_scales`), plus "peer access is not supported between these two
    devices".
  - llama.cpp tensor split: not implemented for `inkling2_loop` in both builds.
- **Verdict:** vLLM led to the SM89 patches (E11). SGLang got an SM89 patch (`SGLANG_SM89_AS_SM90=1`, Marlin expert
  path, `RYZ` L392-413) and start scripts (`sglang-nvfp4-tp2-ep2-sm89.sh`, `-dspark.sh`) but no source records a
  SGLang benchmark after it.
- **Source:** `RYZ` L256-264.

### E4. Baseline `llama-unsloth-q4-layersplit`

- **When:** 2026-11-28 06:02:38 (dir timestamp) to 07:14 UTC; ~1 h 12 min per configuration.
- **Configuration:** Unsloth b12649, UD-Q4_K_XL over both cards (layer split), f16 KV, 20 slots, output 512.
- **Results:** 0 errors.

  | Streams | 1 | 4 | 8 | 16 | 32 |
  |---|---|---|---|---|---|
  | ctx4k total tok/s | 28.2 | 37.1 | 45.0 | 53.7 | 60.4 |
  | ctx8k total tok/s | 19.9 | 24.9 | 27.1 | 33.5 | 36.6 |

  Per-stream decode at 1 stream 42 tok/s. TTFT p50 7 s (4k) and 13 s (8k) at 1 stream; 102 s and 197 s at 32 (12
  requests queue behind 20 slots). Card memory 15,224 / 14,140 MiB (from the E5 comparison, `RYZ` L271-286).
- **Evidence:** `/models/results/20261128T060238Z-llama-unsloth-q4-layersplit`; print with `/models/run/table.sh`.
- **Source:** `RYZ` L265-269.

### E5. q8_0 KV (`kvq8`)

- **When:** 2026-11-28 07:15:12 (dir) to 08:20.
- **Configuration:** as E4 with q8_0 KV (32 slots possible per E1).
- **Results:** cards 12,404 / 13,588 MiB (f16: 15,224 / 14,140).

  | Streams | 1 | 4 | 8 | 16 | 32 |
  |---|---|---|---|---|---|
  | ctx4k total tok/s | 32.3 | 49.1 | 52.8 | 59.2 | 64.5 |
  | ctx4k TTFT p50 / p95 s | 4 / 4 | 10 / 16 | 15 / 35 | 15 / 69 | 79 / 200 |
  | ctx8k total tok/s | 24.1 | 32.6 | 34.5 | 37.5 | 38.9 |
  | ctx8k TTFT p50 / p95 s | 9 / 10 | 16 / 35 | 21 / 75 | 24 / 144 | 163 / 347 |

  Per-stream: 42 tok/s at 1 stream; 4.7 (4k) and 3.1 (8k) at 32.
- **Reading at the time:** "7% to 32% faster" than f16 (`RYZ` L284). **Corrected later (12:03, `RYZ` L330-334):** part
  of the gap was the 20-slot f16 run being slow with card 0 at 15.2 of 16 GB; what remains is q8_0 1-stream TTFT 4 s vs
  7 s (4k) and 9 vs 13 s (8k), within 6% in 4k, and q8_0 4-25% ahead in 8k.
- **Verdict:** irrelevant after the owner's no-KV-quantisation rule.
- **Evidence:** `/models/results/20261128T071512Z-llama-unsloth-q4-layersplit-kvq8`.
- **Source:** `RYZ` L271-286, L330-334.

### E6. Two Q3 replicas (`q3-replicas`)

- **When:** 2026-11-28 08:18:59 (dir) to 09:08.
- **Configuration:** Unsloth, one UD-Q3_K_XL per card, 2 slots per card, f16 KV; cards 14,866 / 14,882 MiB.
- **Results:**

  | Streams | 1 | 4 | 8 | 16 | 32 |
  |---|---|---|---|---|---|
  | ctx4k total tok/s | 34.9 | 89.0 | 88.7 | 89.3 | 87.1 |
  | ctx4k per-stream tok/s | 46.5 | 31.6 | 30.8 | 30.7 | 29.7 |
  | ctx4k TTFT p50 s | 4 | 7 | 28 | 73 | 167 |
  | ctx8k total tok/s | 26.7 | 63.1 | 62.6 | 63.1 | 62.7 |
  | ctx8k per-stream tok/s | 45.3 | 25.7 | 25.1 | 24.5 | 24.0 |
  | ctx8k TTFT p50 s | 8 | 12 | 43 | 106 | 234 |

- **Verdict:** the fastest llama.cpp layout measured; rejected by the owner at ~14:00 ("no q3, its too shitty. q4
  minimum").
- **Evidence:** `/models/results/20261128T081859Z-llama-unsloth-q3-replicas`.
- **Source:** `RYZ` L290-302, L353-356.

### E7. llama.cpp with the DSpark drafter (`dspark`)

- **When:** 2026-11-28 09:08:18 (dir) to 10:54 (1 h 45 min).
- **Configuration:** Unsloth Q4 layer split, f16 KV, 16 slots, drafter `dspark-Inkling-2-Mini-Q8_0.gguf`; cards 14,992
  / 14,088 MiB.
- **Results:**

  | Streams | 1 | 4 | 8 | 16 | 32 |
  |---|---|---|---|---|---|
  | ctx4k total tok/s | 19.1 | 28.7 | 32.7 | 33.1 | 35.8 |
  | ctx4k per-stream tok/s | 25.0 | 8.8 | 5.0 | 2.6 | 2.6 |
  | ctx4k TTFT p50 s | 7 | 6 | 13 | 28 | 227 |
  | ctx8k total tok/s | 14.7 | 16.8 | 19.0 | 25.5 | 24.8 |
  | ctx8k per-stream tok/s | 24.4 | 5.4 | 3.2 | 2.2 | 1.9 |
  | ctx8k TTFT p50 s | 14 | 14 | 36 | 35 | 336 |

- **Verdict:** slower at every level (25 vs 42 tok/s per stream). The campaign's prompts were wikitext; a later owner
  research note says DSpark needs realistic prompts (`RYZ` L433-438, not verified).
- **Evidence:** `/models/results/20261128T090818Z-llama-unsloth-q4-layersplit-dspark`.
- **Source:** `RYZ` L306-316.

### E8. 16 slots without drafter (`np16`, control for E7)

- **When:** 2026-11-28 10:54:16 (dir) to 12:03.
- **Configuration:** as E4 with 16 slots; cards 13,160 / 14,200 MiB.
- **Results:**

  | Streams | 1 | 4 | 8 | 16 | 32 |
  |---|---|---|---|---|---|
  | ctx4k total tok/s | 29.1 | 46.4 | 50.6 | 61.0 | 60.1 |
  | ctx4k per-stream tok/s | 42.5 | 16.2 | 8.7 | 5.2 | 4.6 |
  | ctx4k TTFT p50 s | 7 | 10 | 15 | 16 | 147 |
  | ctx8k total tok/s | 20.1 | 26.2 | 31.4 | 35.9 | 36.7 |
  | ctx8k per-stream tok/s | 41.2 | 10.4 | 6.3 | 3.5 | 3.0 |
  | ctx8k TTFT p50 s | 13 | 23 | 29 | 30 | 234 |

- **Verdict:** the drafter costs 30-45% at 16 slots; also exposed that the 20-slot f16 baseline was slowed by memory
  pressure (correction to E5).
- **Evidence:** `/models/results/20261128T105416Z-llama-unsloth-q4-layersplit-np16`.
- **Source:** `RYZ` L318-334.

### E9. KV in host RAM (`kvram`)

- **When:** 2026-11-28 12:03:34 (dir) to 13:49 (stopped).
- **Configuration:** Unsloth Q4 layer split, `--no-kv-offload` (KV in RAM), 32 slots.
- **Measured:** 0.38 tok/s (512 tokens in 1,331 s; prefill 179 tok/s); `llama-server` held 22 of 24 GiB container RAM;
  cards at 0% utilisation.
- **Verdict:** aborted as too slow.
- **Note:** at 13:59 gpu-host restarted because someone else published OS 202611280623; the reduced mainline row planned
  after it was cut off and never rerun (`RYZ` L358-363).
- **Evidence:** `/models/results/aborted-20261128T120334Z-llama-unsloth-q4-layersplit-kvram-kv-in-ram-too-slow`.
- **Source:** `RYZ` L338-351, L358-363.

### E10. KV save and restore on NVMe (`kv-nvme.py`)

- **When:** 2026-11-28; logged between the 13:59 and 14:13 entries (exact time not recorded).
- **Configuration:** Unsloth Q4, 16 slots, f16 KV; `/models/run/kv-nvme.py`; slot files under `/models/kv-slots`.
- **Measured:**

  | Step | 3,584-token prompt | 7,680-token prompt |
  |---|---|---|
  | Cold prefill (TTFT) | 3.6 s (984 tok/s) | 7.6 s (1,044 tok/s) |
  | Save to NVMe | 0.22 s, 604 MiB | 0.26 s, 732 MiB |
  | Restore and ask again | 0.46 s | 0.49 s |
  | Restore into another slot | 0.62 s | 0.74 s |
  | RAM cache | 0.47 s | 0.63 s |
  | Cold prompt while 8 others generate | 3.7 s; others 115 -> 8.6 tok/s | 8.0 s; others 121 -> 6.0 tok/s |
  | Restore while 8 others generate | 0.87 s; others 18 tok/s | 1.0 s; others 16 tok/s |

- **Caveat:** `/models` is ZFS and the page-cache drop was only requested, so restores may have read from RAM.
- **Verdict:** llama.cpp slot save/restore works; never carried into vLLM (vLLM's native KV offload was later probed by
  W55, D2). Note `metrics.py` computes single-stream prefill from bench TTFT as 546-584 tok/s vs llama.cpp's own counter
  984-1,044 (`RYZ` L516-519).
- **Evidence:** `/models/results/kv-nvme-20261128.jsonl`.
- **Source:** `RYZ` L370-390.

### E11. vLLM NVFP4 on SM89: the patches and the quick bench

- **When:** 2026-11-28, done by 14:13.
- **The walls met, in order, and their fixes** (originals kept as `.orig`; lists in
  `/models/engines/{vllm,sglang}/PATCHES.md`; `RYZ` L392-413):
  1. Capability gate 90 -> 89 in `vllm/models/inkling2/quant_config.py`.
  2. Triton PDL off below SM90: `TRITON_NO_PDL=1`, `gdc` functions as no-ops, `launch_pdl` forced off in
     `triton/backends/nvidia/compiler.py`.
  3. Vision FA3 -> FA2 unless SM90 in `vllm/models/inkling2/nvidia/vision.py`.
  4. `torch.ops._C.inkling2_conv_mix` has no SM89 image (`csrc/inkling2/conv_mix.cu:978`): Triton `short_conv` +
     `attn_res` fallback in `vllm/models/inkling2/nvidia/ops/conv_mix.py`.
  5. Memory: weights 9.0 GiB per card text-only (9.6 with vision); explicit `--kv-cache-memory-bytes 4700000000`
     (4.38 GiB = 19,669 tokens), `--language-model-only`, `--max-num-batched-tokens 1024`.
- **The six patch files as numbered later by RFC-0058 / W38** (this numbering is the one every later source uses):
  1 `vllm/models/inkling2/quant_config.py`, 2 `triton/language/extra/cuda/gdc.py`, 3
  `triton/backends/nvidia/compiler.py`, 4 `vllm/models/inkling2/nvidia/vision.py`, 5
  `vllm/models/inkling2/nvidia/ops/conv_mix.py`, 6 `vllm/models/inkling/nvidia/sconv_swa_attn.py` (the conv-tail
  KV layout, active only with `INKLING_CONV_TAIL=1`). Patch isolation results are in Q1.
- **Quick bench (ctx4k):** 1 stream 51.2 tok/s total (61.4 while generating, TTFT 1.7 s); 4 streams 94.8 (30.1 per
  stream, TTFT p50 4.4 s). llama.cpp at the same levels: 29 and 46. The answer text was checked (`RYZ` L402).
- **Start script:** `/models/run/vllm-nvfp4-tp2-ep2-sm89.sh` (later `try-serve.sh`).
- **Evidence:** `/models/results/quick-20261128T141332Z-vllm-sm89`.
- **Source:** `RYZ` L392-419; patch numbering `rfcs/0058-serving-equivalence-and-decode-profile.md` L135-147 and
  `docs/reports/2026-11-29-w38-equivalence-gate-report.md`.

### E12. Full vLLM row `vllm-nvfp4-tp2-ep2-sm89`

- **When:** 2026-11-28 14:17:01 (dir) to 14:47.
- **Configuration:** TP 2 + EP 2, BF16 KV 4.38 GiB per card (`KV_BYTES` 4.7e9, 19,669 tokens), text only,
  `MAX_LEN` 8,448, `max-num-seqs` 32, batched tokens 1,024, async scheduling on (default).
- **Results:**

  | Streams | 1 | 4 | 8 | 16 | 32 |
  |---|---|---|---|---|---|
  | ctx4k total tok/s | 51.3 | 95.2 | 118.8 | 148.8 | 146.8 |
  | ctx4k per-stream tok/s | 61.4 | 27.6 | 18.1 | 11.7 | 10.4 |
  | ctx4k TTFT p50 / p95 s | 2 / 2 | 3 / 6 | 3 / 13 | 6 / 24 | 58 / 79 |
  | ctx8k total tok/s | 42.6 | 69.6 | 82.0 | 88.5 | 89.5 |
  | ctx8k per-stream tok/s | 60.4 | 22.0 | 13.8 | 10.3 | 9.4 |
  | ctx8k TTFT p50 / p95 s | 4 / 4 | 5 / 12 | 6 / 26 | 22 / 77 | 102 / 153 |

  At 32 streams in 4k: 18 running, 14 waiting (KV 62%).
- **Verdict:** the highest combined tok/s measured on this hardware (148.8 at 16 streams, 4k); KV-bound. No power was
  recorded for this row.
- **Evidence:** `/models/results/20261128T141701Z-vllm-nvfp4-tp2-ep2-sm89`.
- **Source:** `RYZ` L421-431; restated in `rfcs/0060-combined-throughput-and-power.md` L20-25.

### E13. FlashInfer PCIe IPC all-reduce

- **When:** 2026-11-28 14:50.
- **Configuration:** `VLLM_ALLREDUCE_USE_FLASHINFER_PCIE_IPC=1` on the E12 launch.
- **Measured:** workers die: "CUDART error: peer access is not supported between these two devices".
- **Verdict:** blocked without P2P; the community P2P driver patch would be a host change, not done. W55 repeated it at
  262,144 with the same error (D2). Claimed gain from the owner's research report: +4% (`RYZ` L433-438, not verified).
- **Source:** `RYZ` L440-446.

### E14. Async scheduling off: KV bytes and speed

- **When:** 2026-11-28 14:50 (KV reading) and 14:57 (speed, in flight).
- **Measured:** with `--no-async-scheduling` the same 4.38 GiB per card holds 35,156 tokens vs 19,669 (concurrency
  4.16x vs 2.33x). Speed `vllm-sm89-noasync` ctx4k: 1 stream 48.3 tok/s, 16 streams 141.7 (async on: 51.3 and 148.8).
- **Explanation recorded:** the owner's research report said no-async cuts a 3.9 GiB reservation to 1.1 GiB (`RYZ`
  L433-438). RFC-0058's page arithmetic later reproduced both token counts exactly from the formula
  `pages = cdiv(L,64) + 5*(cdiv(1023+F,64)+1) + 6*(cdiv(7+F,8)+1)` with `F` = 1,024 (no async) or 2,048 (async):
  8,448 / 1,024 -> 1,077 pages, 35,156 tokens, 4.16x; 8,448 / 2,048 -> 1,925 pages, 19,669 tokens, 2.33x; pool 4,482
  pages at 4.7e9 bytes (`rfcs/0058-serving-equivalence-and-decode-profile.md` L438-497).
- **Verdict:** no-async adopted for the 256k engine (E16) because it saves KV; in this 4k test it was 5.8% slower at 1
  stream and 4.8% slower at 16 (percentages computed for this ledger from the numbers above).
- **Source:** `RYZ` L447-454, L456-475.

### E15. Phase A vLLM tuning (vt01, vt02)

- **When:** 2026-11-28, reported 15:39 UTC. The first agent stopped after two experiments on a Fable usage limit.
- **Configuration:** runner `/models/run/exp.sh`; LEVELS 16 32, `PROMPTS_PER_STREAM=2`, `MIN_PROMPTS=32`, KV 4.38 GiB,
  BATCH 1,024, `MAX_SEQS` 32.
- **Results:**

  | Run | KV tokens | Peak running | Peak MiB | 4k C16 | 4k C32 | 8k C16 | 8k C32 |
  |---|---|---|---|---|---|---|---|
  | vt01-async | 19,669 | 18 (KV 100%) | 14,618 / 14,634 | 146.9 (TTFT 6 s) | 147.1 (58) | 87.5 (23) | 88.3 (104) |
  | vt02-noasync | 35,156 | 24 (KV 98%) | 14,622 / 14,638 | 141.0 (3) | 153.7 (21) | 91.4 (7) | 90.8 (97) |

  About 1.7 GB free per card.
- **vt03-vt05:** not recorded; "last step: vt05, conv-tail patch, unfinished" when the owner stopped the synthetic
  benchmarks at 16:19 (`RYZ` L533).
- **Verdict:** no-async trades TTFT and capacity for a few % at 16 streams; both arms KV-bound.
- **Source:** `RYZ` L477-492, L528-543.

### E16. 256k probe

- **When:** 2026-11-28 16:21, right after the owner's 16:19 stop ("nao da pra usar com menos de 256k ...").
- **Configuration:** `MAX_LEN=262144`, `MAX_SEQS` 8, `KV_BYTES` 5.6e9, async off.
- **Measured:** "GPU KV cache size: 277,692 tokens", "Maximum concurrency ... 1.06x"; cards 15.05 GB.
- **Verdict:** 256k fits with ~one full-length request; became the daily engine (E17).
- **Evidence:** `/models/logs/probe-vllm-256k.log`.
- **Source:** `RYZ` L528-543.

### E17. Agent bring-up on the 256k engine (agentbench l1)

- **When:** 2026-11-28; server window 16:49:12-17:02:01 (770 s); reported 17:05.
- **Configuration (the engine every later "frozen" run uses):** systemd unit `serve-agent`: `try-serve.sh ...
  MAX_LEN=262144 MAX_SEQS=16 KV_BYTES=5600000000 "EXTRA=--no-async-scheduling --enable-auto-tool-choice
  --tool-call-parser inkling --enable-prompt-tokens-details"`; effective: `vllm serve /models/nvfp4`, TP 2,
  `--enable-expert-parallel`, `--reasoning-parser inkling`, `--language-model-only`, `--max-model-len 262144`,
  `--max-num-seqs 16`, `--max-num-batched-tokens 1024`, `--gpu-memory-utilization 0.98`,
  `--kv-cache-memory-bytes 5600000000`; KV 277,692 tokens; prefix caching on; cards 15.13 / 15.15 GB after load, 15.37
  GB peak. `reasoning_effort` map none/minimal/low/medium/high/xhigh -> 0 / 0.1 / 0.2 / 0.7 / 0.9 / 0.99 (0.9 if none
  sent). omp 19.2.1, profile `inkling`; system prompt ~13k tokens.
- **Measured:**

  | Task | Wall s | Turns | Largest context | Output tokens |
  |---|---|---|---|---|
  | T01 | 38 | 7 | 17,558 | 1,636 |
  | T02 | 67 | 10 | 47,269 | 1,568 |
  | T03 | 60 | 10 | 22,954 | 2,095 |
  | T04 | 90 | 6 | 21,987 | 4,250 |
  | T05 | 112 | 9 | 23,166 | 4,815 |
  | T06 | 53 | 10 | 23,392 | 2,129 |
  | T07 | 43 | 6 | 25,520 | 928 |
  | T08 | 99 | 8 | 33,487 | 4,316 |
  | T09 | 40 | 5 | 33,511 | 732 |
  | T10 | 117 | 8 | 27,367 | 4,912 |

  10/10 passed; median 64 s, max 117 s. Server window: 31,123 output tokens = 40.4 tok/s (42.9 while running, 94% of
  the time); 105 requests; prompt 1.97M tokens, 165k computed (214 tok/s), 1.81M cached (hit 91.3%); TTFT mean 0.82 s;
  peak running 2; KV peak 28.7%; preemptions 0. KV ~7.3% at 20k context, spike 19% on an 11k prefill. First request
  read 12,672 tokens from the prefix cache.
- **Relay overhead (measured):** `/health` 0.3 ms inside the container vs 78-119 ms on a new connection, 1.6-1.8 ms kept
  alive; 16-token completion 0.31 vs 0.41 s; streamed first byte 2.5 ms vs 115 ms.
- **Not done:** concurrency 2+; levers async, DSpark `SPEC=1`, BATCH, effort (`RYZ` L615-618). Handed to the lmark Lead
  ~18:10 (`RYZ` L623-627).
- **Evidence:** `ops-notes/gpu-workbench/agentbench/results/l1/` (and `results-l1.out`).
- **Source:** `RYZ` L545-621.

### Notes from the campaign that are not experiments

- **ninfer-all:** release 2026-11-28.3 downloaded to `/models/engines/ninfer-all/dl` (unit `dl-ninfer`) with artifact
  `WaveCut/Inkling-2-Mini-UD-Q8_K_XL-NInfer-v3` under `/models/ninfer/`; planned as Phase C; "Candidate fourth engine,
  not installed" at 14:50; never benchmarked (`RYZ` L447-454, L456-475). W38 later found its raw endpoint rejects
  nonzero `logprobs` and `n_probs` and its chat logprobs omit reasoning and EOS, so the Q8 reference ran on llama.cpp
  with the UD-Q8_K_XL GGUF named by the stored NInfer artifact's conversion record
  (`docs/reports/2026-11-29-w38-equivalence-gate-report.md` L9-17). Its published numbers (238.5 tok/s for 4 requests
  on two 3090s; 52-56 tok/s on one 4060 Ti) are theirs, not ours (`RYZ` L447-454).
- **DeepInfer research (read-only):** adaptive verification `"enable_adaptive_verification": true` appears in vLLM docs
  v0.32.0, not checked on the nightly; a window-ring KV estimate of ~230 MB per 8,448-token request is an inference
  (`RYZ` L494-514). Agent-benchmark proposal estimated ~0.6 GB per card per 32k session (estimate, `RYZ` L521-526).
- **Owner research report claims, not verified:** vLLM PR #69165 (SM80/86/89), FlashInfer PCIe IPC +4%, no-async 3.9 ->
  1.1 GiB, FP8 KV works on Ada, DSpark needs exactly 7 draft tokens and realistic prompts, the aikitoria P2P patch +
  `iommu=pt` 6 -> 13 GB/s, maya-ik2, Strata (`RYZ` L433-438).

## 4. lmark timed task-1 runs and engine tests

All runs here use the frozen daily engine of E17 unless stated (systemd unit `serve-agent`, NVFP4 + six SM89 patches,
`MAX_LEN` 262,144, `MAX_SEQS` 16, `KV_BYTES` 5.6e9 = 277,692 tokens, `BATCH` 1,024, `GPU_UTIL` 0.98, async scheduling
off, BF16 KV, prefix caching on, no speculative decoding). Launch script SHA `0a94efbb…`, patch set SHA `102b6824…`,
checkpoint `3ddb07b2…`, driver 620.70.06 (`docs/reports/2026-11-28-w1-runner-go-report.md` L142-157; frozen invocation
`9c889593…` in `rfcs/0058-serving-equivalence-and-decode-profile.md` L438-497). Each run is jailed (bubblewrap, label
"jailed, unofficial") and gets its own lmark relay.

**What "series A" means here.** In lmark, "A" is RFC-0058's equivalence gate (section 5), not a timed series. The only
timed series are B (R6) and D59 (R7, detailed in section 6). No RFC-0009 tuning experiment and no RFC-0010 soak was ever
run (R5).

**Token accounting warning.** Each run record holds two output-token totals: `usage.output` (omp session usage) and
the relay's per-request sum (`telemetry.requests.items[].output_tokens`). The request sum is 7-18% higher on every
run except D59 run 1, where the two are equal (computed for this ledger).
RFC-0058 and `para-o-dono.md` quote `usage.output` for 0.1 and series B; RFC-0059 and STATE quote the request sum for
D59. Both are given below; compare like with like.

### R1. Runner and telemetry first light on the engine (W1, W2)

- **When / who:** 2026-11-28, 18:50-18:59 UTC; workers W1 (runner) and W2 (telemetry).
- **Measured:**
  - W2 live window 1: 150 s idle engine 18:50:17-18:52:47, exclusive, card energy 1,109.1 + 1,481.1 J (~17.3 W for
    both cards); idle baseline 7.46 + 9.80 W. Window 2: 240 s, not exclusive (16 foreign requests)
    (`docs/reports/2026-11-28-w2-telemetry-go-report.md` L103-131).
  - W1 smoke run 1 at 18:59Z: `done`, `wall_s` 3.778, tokens in 162 / out 166 / cache 22,912 / reasoning 75; run 3
    stopped with SIGSTOP: `stalled`, `wall_s` 59.917 (`docs/reports/2026-11-28-w1-runner-go-report.md` L159-197).
    Earlier Python runner smoke: `done`, `wall_s` 4.4 (`docs/reports/2026-11-28-w1-runner-python-findings.md`
    L121-128).
- **Verdict:** runner, watchdog and energy telemetry work against the live engine.

### R2. P1-P4 engine tests

- **When / who:** 2026-11-29 03:55-04:10 UTC, after the owner's `seat-0e3257` ended at 03:54 (8 h 56 min); lmark Lead,
  worktree `500838b`, relay port 18010.
- **Measured:** P1 (smoke, run 9) `done` in 11.0 s; P2 (watchdog, run 10) `stalled` by the 60 s watchdog; P3 (relay
  drop, run 11) `infra-fail` after omp retried for 6.5 min; P4 (`--new-session`, run 12) works. Findings F1-F3 fixed by
  W37.
- **Source:** `docs/reports/2026-11-29-engine-tests-p1-p4.md`; `STATE.md` L211-227.

### R3. First timed task-1 run (lmark 0.1 "First light")

- **When / who:** 2026-11-29; t0 05:59:33.864Z, end 07:19:45.682Z; lmark Lead; runner `e72d3c0`;
  terminals `seat-6c9a20` / `seat-4c6edc`.
- **Question:** can Inkling-2-Mini at 256k complete task 1 end to end, and in what wall time?
- **Configuration:** frozen engine; system `MED` (omp 19.2.1, thinking medium = effort 0.7); labels `nice=10`,
  `build_host_shared=w19-calibration-matrix` (the W19 calibration matrix shared the build host), `foreign_load: none
  seen`.
- **Results** (`REC MED/1`):

  | Field | Value |
  |---|---|
  | Wall | **4,811.8 s (1 h 20 min 12 s)**, end `done`, gate pass, `lmark validate` 6/6 |
  | Turns / requests | 119 turns; 121 relay requests; 119 tool calls |
  | Output tokens | `usage.output` 145,270 (reasoning 39,387); relay request sum 155,397; engine 155,437 |
  | Input / cache | `usage.input` 715,339, cache read 13,171,328; engine prefill computed 1,120,963, cached 13,255,488 (hit 0.922) |
  | Compactions | 1 |
  | Wall split | decode 4,062.8 s (84.4%), prefill 733.0 s (15.2%), tool 12.8 s, idle 3.2 s |
  | Peak context / KV | 222,894 tokens; KV peak 0.822 |
  | Events | crashes 0, OOM 0, preemptions 0, engine restarts 0, relay drops 0; exclusive true |
  | Card energy | 858,372.9 J (0.238 kWh); idle 7.357 / 9.591 W |

  Computed for this ledger from the same record: average card power over the run 178.4 W for both cards (87.9 / 90.5
  W); streaming decode 38.2 tok/s weighted (requests with >= 64 output tokens, first token to end).
- **Verdict:** 0.1 shipped. The owner opened the preview and wrote "great it just need ux polishing"
  (`docs/reports/para-o-dono.md` L93-110); then "the inkling result was REALLY BAD" and "40tps em duas gpus nao faz
  sentido", which started the 0.2 plan (`STATE.md` L256-268).
- **Evidence:** run dir `~/.local/share/lmark/runs/01-viewer/MED/1`; preview ports 18100 / 18101 on the build host's
  tailnet address.
- **Source:** `STATE.md` L229-237; `releases/lmark-0.1.md` L39-45; `REC MED/1`.

### R4. W37 runner fixes: P1 rerun and think-high smoke

- **When / who:** 2026-11-29, merged `f436ddb` 12:10 UTC; W37 (`gpt-6.2-sol`). Exact run times not recorded in the
  lines read.
- **What:** F1 `models-prepare.json`, F2 new-session default (commit `62ecd02`); P1 rerun
  `00-smoke/.../think-medium/13` done; think-high smoke `00-smoke/omp-19.2.1_inkling-2-mini_nvfp4_think-high/1` done
  with profile `inkling-bench-high`, `--thinking high`.
- **Verdict:** high effort (0.9) is the setting of every later timed run.
- **Source:** `STATE.md` L269-277; `docs/reports/2026-11-29-w37-runner-fixes-report.md`.

### R5. The W5 "tuning series"

- **When / who:** 2026-11-29; W5 (`gpt-6.2-sol`), branch `feat/tuning-go`, fast-forwarded at `ce3699a`.
- **What it is:** tooling only: `lmark experiment verdict <plan.json>` (RFC-0009 keep/reject) and
  `lmark series verdict <series.json>` (RFC-0010 stability), tested on synthetic records and one archived real record.
  "No model run or live soak was performed" (`docs/reports/2026-11-29-w5-tuning-series-report.md` L44).
- **Rules it implements:** RFC-0009: one knob at a time, keep only if `m_B - m_C > max(s_B, s_C)`, output-token guard
  `o_C >= o_B - max(u_B, u_C)`, gate pass-rate guard (`rfcs/0009-serving-tuning-protocol.md`). RFC-0010: at least 3 consecutive gated runs
  (target 5), zero crashes / OOM / preemptions / relay drops / restarts, CV <= 0.10, worst-to-best <= 1.25, plus a
  two-hour near-256k soak (`rfcs/0010-stability-bar.md` L10-12, L26-53).
- **Verdict:** no timed RFC-0009 experiment was ever run; no `plan.json` exists for a real knob.

### R6. Series B: frozen engine, high effort, N=3

- **When / who:** 2026-11-30 01:57:31 (run 1 prepare) to 10:54:29 UTC; lmark Lead; terminal `seat-e9ed48`,
  `series-b.sh 3`, worktree `.claude/worktrees/series-02-B`, runner `e3f4499`; log
  `~/.local/share/lmark/lead/series-b-20261130.log`; run 1 jail `seat-f2a83c`.
- **Question:** the baseline wall time of the frozen engine at high effort, for comparison with any D arm.
- **Configuration:** frozen engine (above); system `HIGH` (thinking high = effort 0.9); labels `series: 0.2-B`,
  `provisional: rfc0058-A-failed-gate3`, `nice: 10`; run 1 also `build_host_shared=w39-calibration-matrix` (W39 ran
  16/18 controls during it); runs 2-3 without the manual priority lowering of run 1 (`docs/reports/para-o-dono.md`
  L14-15).
- **Results** (`REC HIGH/1..3`; wall split, energy and request sums from the same records):

  | Run | t0 -> end (UTC) | Wall s | `usage.output` | Request sum | Requests (usage / relay) | Compactions | Decode / prefill / tool s | Peak ctx | KV peak | Card J (avg W, computed) |
  |---|---|---|---|---|---|---|---|---|---|---|
  | 1 | 01:58:38.7 -> 05:22:00.4 | 12,201.7 | 318,310 | 363,636 | 334 / 339 | 2 | 10,017.2 / 1,758.4 / 419.3 | 222,604 | 0.822 | 2,121,615 (173.9) |
  | 2 | 05:24:30.5 -> 07:59:33.2 | 9,302.7 | 270,873 | 301,454 | 348 / 351 | 2 | 8,063.5 / 1,202.3 / 29.3 | 234,114 | 0.857 | 1,658,457 (178.3) |
  | 3 | 08:02:03.3 -> 10:54:29.6 | 10,346.3 | 279,643 | 315,335 | 272 / 277 | 2 | 8,561.7 / 1,657.4 / 121.1 | 222,957 | 0.819 | 1,847,155 (178.5) |

  All three `done`, gate and app gate pass, exclusive, zero crashes / OOM / preemptions / restarts / relay drops. Cache
  hit 0.942 / 0.961 / 0.931. Decode share of wall 82.1% / 86.7% / 82.8%.
- **Series statistics:** median **10,346.3 s (2 h 52 min)**, MAD 1,043.6 s (10.1%) (`STATE.md` L51-54); output median
  279,643, MAD 8,770 by `usage.output` (`rfcs/0058-serving-equivalence-and-decode-profile.md` L727-735). Computed for
  this ledger: CV 0.138 and worst-to-best 1.31, so B would not meet RFC-0010's bars either; no source read records an
  RFC-0010 verdict for B, and no soak ran.
- **Other readings (computed for this ledger from the request items):** streaming decode 36.3 / 37.4 / 36.8 tok/s;
  median TTFT 0.99 / 0.74 / 0.83 s, max 722 / 683 / 702 s; at most 2 requests in flight (also `STATE.md` L99-104).
- **Verdict:** baseline for every D comparison; "decode ~80% of the time" (`para-o-dono.md` L13); effort high made ~2x
  the output tokens of the medium 0.1 run.
- **Evidence:** run dirs `~/.local/share/lmark/runs/01-viewer/HIGH/1..3`; preview of run 2 on ports 18102 / 18103.
- **Source:** `STATE.md` L40-54; `rfcs/0058-serving-equivalence-and-decode-profile.md` L727-735;
  `docs/reports/para-o-dono.md` L5-18; `REC HIGH/1..3`; `git show d983bbb:STATE.md` (decode busy 10,017 s and 8,063 s;
  "run 3 started 08:00:55Z", which is the record's `t_prepare_start`; t0 came 68 s later).

### R7. Series D59 (pointer)

Series D59 (2026-11-30 19:10 to 2026-12-01 03:08) is the only other timed series. It is detailed in section 6 under R7
because it depends on the DSpark work.

## 5. Equivalence and quality work (RFC-0058)

RFC-0058 (written by W36, accepted `e81559e` on 2026-11-29) split the 0.2 speed work into four parts
(`rfcs/0058-serving-equivalence-and-decode-profile.md`; `STATE.md` L256-277):

- **(A) Equivalence gate:** is NVFP4 on vLLM with the SM89 patches the same model as a Q8 reference? Gates in order:
  gate/1, gate/2, gate/3 (a) numerical and (b) coding.
- **(B) Series B:** the frozen engine's baseline time (R6).
- **(C) Decode profile:** where one token's time goes. Before any reading the lead estimated ~25 ms/token, ~8x the
  bandwidth floor of ~3B active parameters on 2 x 288 GB/s, and 48 TP all-reduces (estimate, `RFC-0058` L64;
  `STATE.md` L256-268).
- **(D) Knobs** at 262,144 tokens: DSpark, KV to RAM/NVMe, async scheduling, prefill chunk, all-reduce backend; the
  owner allowed KV in RAM or NVMe but never a context below 256k.

The Q8 reference throughout: llama.cpp mainline b12774 (commit `17152752`), UD-Q8_K_XL GGUF at revision `8078d149`
(weight SHA `2da51788…`), FP16 KV, rolling sliding-window cache, 64-token prefill chunk, 151,552-token limit, 36:64
layer-visit split over the two cards. The candidate: vLLM 0.34.1rc1.dev230+g54b5e7fa6, torch 2.14.0+cu132, triton
3.8.0, NVFP4 weights SHA `65e60f51…`. Tokenizer compared ID by ID (200,058 entries, EOS 200006); high effort rendered as
0.9; greedy with lowest-ID tie-break; seed 17 (`docs/reports/2026-11-29-w38-equivalence-gate-report.md` L5-30).

### Q1. gate/1: log-prob agreement, coding at 2,048, patch isolation (W38)

- **When / who:** 2026-11-29; W38 (`gpt-6.2-sol`); windows 14:53-14:55 (equal split: OOM, 20,029.86 MiB allocation),
  14:56-14:58 (30:70 split: KV allocation failed), 14:59-15:01 (36:64: prefill buffer 30,298.35 MiB), 15:02:25-17:00:02
  (completed), 17:00:17-17:29:19 (patch isolation). Merged `1cb66be` 17:30.
- **Question:** mean absolute difference of the chosen token's log-prob <= 0.20 nats and top-1 agreement >= 90%, at
  three prompt lengths.
- **Results:**

  | Prompt | Top-1 agreement | Mean abs dlogprob (bar 0.20) |
  |---|---|---|
  | short | 256/256 | 0.212380 |
  | 8k | 127/128 | 0.281228 |
  | 150k | 127/128 | 0.284844 |

  Largest single difference 11.427536 nats (token 150167: reference -19.516224, candidate -30.943760).
  Coding at a 2,048 cap: Q8 2/5 (intervals 940 tokens, splice 972), NVFP4 3/5 (intervals 673, dependencies 1,685,
  splice 1,018). Diagnostic walls: 8,192-token prompt Q8 59-60 s (137-139 tok/s) vs NVFP4 8-9 s (910-1,024 tok/s);
  150,000 Q8 47 min 05 s - 47 min 14 s (~53 tok/s) vs NVFP4 99-101 s (1,485-1,515 tok/s).
- **Patch isolation** (each patch reverted alone):

  | # | File | Reverted |
  |---|---|---|
  | 1 | `vllm/models/inkling2/quant_config.py` | does not boot |
  | 2 | `triton/language/extra/cuda/gdc.py` | does not boot (PTX `griddepcontrol`) |
  | 3 | `triton/backends/nvidia/compiler.py` | output matches exactly |
  | 4 | `vllm/models/inkling2/nvidia/vision.py` | matches |
  | 5 | `vllm/models/inkling2/nvidia/ops/conv_mix.py` | does not boot (`conv_mix.cu:978`) |
  | 6 | `vllm/models/inkling/nvidia/sconv_swa_attn.py` | matches |

  Six patch digests (prefixes) recorded by W55-W59: `44b45324`, `681e1565`, `3ba8086f`, `72f5c715`, `e680f4f8`,
  `2747daaf`. Restored invocation `b14bd36d…`; config SHA `f3c768c1…aade`.
- **Verdict:** A fails gate/1 at all three lengths (0.21 / 0.28 / 0.28 vs 0.20) (`STATE.md` L112-119). The lead then
  asked whether the bar itself was right, which produced gate/2. RFC-0058 L135-147 records the clarification that
  patch 5 is the `conv_mix` fallback, not vision.
- **Evidence:** `/models/results/w38-preflight.lhzNDQ/inkling-equivalence-1`.
- **Source:** `docs/reports/2026-11-29-w38-equivalence-gate-report.md`; `RFC-0058` L135-147.

### Q2. gate/2: KL against a Q4_K_M control (W45)

- **When / who:** 2026-11-29 17:46:40-19:51:32; W45; merged `6f27919` 19:53. Spec `6cf8e28` (17:34).
- **Question:** 6-bin KL divergence NVFP4 vs Q8, judged against a Q4_K_M control with margin M = 0.02 and ceiling 0.10
  (`RFC-0058` L149-200).
- **Configuration:** Q4_K_M control, 16,610,544,608 bytes, SHA `78fcedcf…`.
- **Results:** Q4 control KL 0.001563853 / 0.001479484 / 0.002249775 (short / 8k / 150k). NVFP4 KL **infinite** at all
  three, from 207 positions (94 / 64 / 49) where floating-point rounding made a term infinite (example values
  1.000000000011905 vs 4.67e-12).
  Q8 coding at an 8,192 cap 4/5 (cents hit the cap; intervals 940, csv 2,272, dependencies 2,571, splice 972), so the
  coding fixture did not qualify and NVFP4 coding was skipped (`RFC-0058` L202-215).
- **Verdict:** the KL formula, not the model, gave infinity; replaced by gate/3 with a residual floor tau = 1e-6 and a
  validity guard 1 + 1e-5 (spec `8acc87a`, scorer `26f2c0d`; `RFC-0058` L217-251).
- **Evidence:** `/models/results/w38-preflight.lhzNDQ`; invocation `953cd7cc…`.
- **Source:** `docs/reports/2026-11-29-w45-gate2-report.md`; `STATE.md` L120-123.

### C1. Decode profile, first attempt (W46)

- **When / who:** 2026-11-29 19:59:33-20:01:01; W46; merged `1e99465` 20:04.
- **Measured:** blocked at startup admission: GPU 1 had 15.30 GiB free vs 15.31 GiB needed at
  `--gpu-memory-utilization 0.98` with Nsight Systems 2025.6.3.541 attached.
- **Verdict:** lead ruling: the profiled copy runs at 0.97 (KV bytes unchanged) (`STATE.md` L145-148).
- **Evidence:** `/models/results/w46-decode.Updiqx`.
- **Source:** `docs/reports/2026-11-29-w46-decode-profile-report.md`.

### Q3. gate/3 (a) numerical, and the refused coding window (W47)

- **When / who:** 2026-11-29; W47; merged `73070db` 20:10. Coding window 20:06:53-20:07:41. No separate GPU window for
  part (a) is listed in the lines read.
- **Results at tau = 1e-6 (short / 8k / 150k):**

  | Arm | Mean | p95 | Max |
  |---|---|---|---|
  | NVFP4 | 0.000821845 / 0.001583047 / 0.001145395 | 0.003939 / 0.008074 / 0.005792 | 0.017897 / 0.031996 / 0.036330 |
  | Q4 control | 0.001563851 / 0.001479453 / 0.002249769 | - | - |

  Positions affected only by the floor: 0 / 2 / 0 (largest Q8 residual 1.791626e-6). Cents audit: the Q8 transcript
  falls into a 16-token cycle from token 1,505, one line repeated 417 times.
- **Coding window:** HTTP 400, a slash in `cache_salt`.
- **Verdict:** (a) passes (`RFC-0058` L253-267); (b) retried by W48.
- **Source:** `docs/reports/2026-11-29-w47-gate3-report.md`; `STATE.md` L124-126.

### Q4. gate/3 (b) coding (W48)

- **When / who:** 2026-11-29 20:12:53-20:19:32; W48; merged `99b38c8` 20:20.
- **Configuration:** 8,192 cap, one attempt per task, cents in its own slot (reported only), 4/4 qualified tasks
  required (`RFC-0058` L240-248, L266).
- **Results:** intervals pass (673 tokens); csv hit the 8,192 length cap (fail); dependencies pass (1,685); splice pass
  (1,018); cents hit the cap (reported only). **3/4.**
- **Verdict:** "With (a) passed and (b) at 3/4, A fails"; final, ratified by the orchestrator seat `seat-8f5c69` with Gemini 4 Neon as
  approver under the owner's delegation (`RFC-0058` L269-282). Every later D result carries the label "NVFP4 + SM89
  patches; RFC-0058 A failed under gate/3, coding 3/4; D cleared via Patch 5 op-test + fixture-v2". Invocation
  `1049731539c9…`.
- **Source:** `docs/reports/2026-11-29-w48-gate3-coding-report.md`; `RFC-0058` L269-305; `STATE.md` L127-129.

### C2. Decode profile retry (W49)

- **When / who:** 2026-11-29 20:22:37-20:24:20; W49; merged `0760d83` 20:27.
- **Configuration:** profiled copy at `--gpu-memory-utilization 0.97`.
- **Measured:** warm-up 4.968 s; first control 1.244 s with 8,128 tokens cached; admission to first token 82.56 ms;
  64 decode intervals at 8k, mean 18.01 ms, median 17.96 ms.
- **What failed:** `nsys start` rejected `--osrt-threshold=1000`, so no trace; fixed in `50e0d05`.
- **Evidence:** `/models/results/w49-decode.JSKsqU`.
- **Source:** `docs/reports/2026-11-29-w49-decode-profile-report.md`; `STATE.md` L130.

### C3. Decode profile (W52): where one token's time goes

- **When / who:** 2026-11-29 20:28:32-20:32:03; W52; merged `7941b09` 20:37.
- **Configuration:** frozen engine copy at 0.97, single stream, 64 matched decode intervals per length, Nsight trace.
- **Timing:**

  | Metric | 8,192 | 150,000 |
  |---|---|---|
  | Cached prompt tokens | 8,128 | 149,952 |
  | Cold warm-up | 4.971 s | 88.532 s |
  | Before trace: mean / median ms per token | 18.114 / 18.052 | 27.102 / 27.006 |
  | Traced: mean / median ms | 18.985 / 18.970 | 27.507 / 27.426 |
  | After trace: mean / median ms | 18.273 / 18.238 | 27.037 / 26.964 |
  | Profiler slowdown | +4.35% | +1.61% |
  | Admission to first token (before / traced / after) | 82.45 / 102.13 / 85.51 ms | 167.69 / 157.38 / 165.35 ms |
  | Traced cached prefill | 99.81 ms | 155.04 ms |
  | Device end to first token | 2.30 ms | 2.33 ms |

- **Attribution of the traced token (ms / share):**

  | Part | 8,192 | 150,000 |
  |---|---|---|
  | FP4 MoE | 3.350 / 17.64% | 3.349 / 12.17% |
  | TP attention + embedding all-reduces | 0.649 / 3.42% | 0.653 / 2.37% |
  | EP combine | 0.609 / 3.21% | 0.614 / 2.23% |
  | Sampling | 1.896 / 9.99% | 1.899 / 6.90% |
  | CPU scheduler | 0.196 / 1.03% | 0.159 / 0.58% |
  | Attention and other GPU work | 7.376 / 38.86% | 16.143 / 58.69% |
  | Idle | 0 | 0 |
  | Unresolved | 4.908 / 25.85% | 4.691 / 17.05% |
  | Traced wall | 18.985 | 27.507 |

  GPU busy unions 16.622 / 16.839 ms (8k) and 25.506 / 25.472 ms (150k) per rank. Relative-attention kernels grow from
  1.111 / 1.115 ms to 9.897 / 9.939 ms; the "Humming" kernels take 3.56-3.70 ms. Collectives per token per rank: 49 TP
  (225,792 bytes) + 48 EP (221,184 bytes) = 97 BF16 all-reduces, 446,976 bytes; one row is 2,304 BF16 elements = 4,608
  bytes; exposed collective time 1.258 / 1.267 ms, envelope 1.601 / 1.622 ms. CUDA graph 1043 per step; the logits
  all-gather is separate.
- **Verdict:** (C) done, provisional. Headline per-token cost 18.19 ms at 8,192 and 27.07 ms at 150,000 (bracketing
  controls, `RFC-0058` L409-416). Long-context growth is attention; collectives are ~1.3 ms, so all-reduce work is
  not the main lever; W52 pointed first to D1 (DSpark).
- **Evidence:** `/models/results/w52-decode.ZgWF6M`.
- **Source:** `docs/reports/2026-11-29-w52-decode-profile-report.md`; `RFC-0058` L409-416; `STATE.md` L131-132.

### Q5. Pre-D gate 1 (transcript audit) and Patch 5 op-test, synthetic part (W50)

- **When / who:** 2026-11-29 20:37:36-20:38:33; W50; merged `f59e57e` 20:41.
- **Question:** were the capped coding outputs corruption or thinking loops? Does the `conv_mix` fallback (patch 5)
  match a pure-PyTorch reference?
- **Results:** csv first differs at output token 189, cents at 155; all capped outputs are exact thinking loops (csv
  NVFP4 period 27 from token 2,873; cents Q8 period 16 from 1,505; cents NVFP4 period 7 from 452); no malformed token,
  template, EOS, parser or harness defect. Op-test synthetic 23/23; maximum BF16 error 9.765625e-4 (25.75%). Live
  activation capture failed at renderer init (`skip_tokenizer_init`).
- **Verdict:** gate 1 clear; capture retried by W50b.
- **Evidence:** `/models/results/w50-pre-d.EFVcLA`.
- **Source:** `docs/reports/2026-11-29-w50-pre-d-audit-optest-report.md`; `RFC-0058` L418-427.

### Q6. Patch 5 op-test, captured activations (W50b)

- **When / who:** 2026-11-29 20:43:35-20:44:54; W50b; merged `2997f11` 20:46.
- **Results:** 42/42 captured launches inside the tolerances pre-registered at `f0a9fff`: prefill 2/2 (max error
  0.015625, 77.11%), chunked prefill 4/4 (87.67%), decode 36/36 (0.0001220703125, 5.69%) across the 1,024-token window
  boundary; cache pages byte-identical.
- **Verdict:** pre-D gate 2 clear.
- **Evidence:** `/models/results/w50-pre-d.TDPkTP`.
- **Source:** `docs/reports/2026-11-29-w50b-optest-report.md`; `RFC-0058` L418-427.

### Q7. fixture-v2: sampled coding equivalence (W51 spec, W53 collection)

- **When / who:** spec by W51, pre-registered `5138784` (2026-11-29 20:35), manifest `9bd1bb31…`; collection by W53
  2026-11-29 20:46:39-22:46:04 (Q8 20:48:01-22:25:02, NVFP4 22:26:08-22:46:03); merged `f5b6005` 2026-11-30 01:57;
  pre-D gate 3 pass recorded in `e3f4499` (01:57).
- **Configuration:** 8 coding tasks x 5 seeds = 40 trials per arm, temperature 1.0, top-p 0.95, effort 0.9, cap 8,192,
  exact loop-or-cap detector, Q8 qualification bar, relative and absolute NVFP4 bars (`RFC-0058` L307-407).
- **Results:** Q8 40/40 (0 loops, 0 caps, 5/5 on every task); NVFP4 40/40, 0 loops, 0 caps; confidence interval
  91.19-100%; both adverse-difference upper bounds 10.376 pp vs a 17.5 pp bar. `Q8.json` SHA `f69219c9…`.
- **Verdict:** pre-D gate 3 passes; D opens with the mandatory label. Restored invocation `9c889593…`. The GPU then sat
  idle about 3 h (22:46-01:57) because the completion notice was lost in an account switch
  (`docs/reports/para-o-dono.md` L80).
- **Evidence:** `/models/results/w53-fixture-v2.UX0YZW`.
- **Source:** `docs/reports/2026-11-29-w51-fixture-v2-report.md`; `docs/reports/2026-11-29-w53-fixture-v2-run-report.md`
  L63-64; `RFC-0058` L429-436.

### D1. The D plan (W54, no GPU)

- **When / who:** 2026-11-30, during series B run 1; W54 (Claude Fable 5.2); merged `daa1f78`, rulings `b6d1f4a`
  (03:06).
- **What it established (arithmetic and logs, not new readings):**
  - Frozen launch: invocation `9c889593…`, script SHA `0a94efbb…e072`; the launch line is
    `exec vllm serve ... --max-model-len ${MAX_LEN:-8448} --max-num-seqs ${MAX_SEQS:-32} --max-num-batched-tokens
    ${BATCH:-1024} --gpu-memory-utilization ${GPU_UTIL:-0.98} --kv-cache-memory-bytes ${KV_BYTES:-4700000000} $EXTRA`,
    and `SPEC=1` adds `--speculative-config '{"method":"dspark","num_speculative_tokens":7,
    "draft_sample_method":"probabilistic"}'`.
  - KV groups (8,8,8,8,8,8,64,64,64,64,64,64); page formula
    `pages(L,F) = cdiv(L,64) + 5*(cdiv(1023+F,64)+1) + 6*(cdiv(7+F,8)+1)`; 1 MiB per page; pool 4,482 pages at 4.7e9
    bytes and 5,340 at 5.6e9. At 262,144 / 1,024: 5,041 pages, 277,692 tokens, 1.06x, **299 of 5,340 pages free**.
  - Memory per card: 15.31-15.33 GiB free at start; weights 8.88 GiB; KV 5.22 GiB; ~1.2 GiB for activations, graphs
    and NCCL.
  - Knob predictions: async at 1,024 -> 5,889 pages (0.91x, ~237,700 tokens, does not fit); chunk 1,280 -> 5,253 pages
    (1.017x); chunk 1,344 -> 5,306 (largest that fits); DSpark draft needs 512-1,024 pages (+0.59 GiB) against 299 free.
  - All-reduce chain on this hardware: CUSTOM disabled (no P2P), SYMM_MEM unsupported at capability 8.9, NCCL_SYMM_MEM
    needs world size 4, FLASHINFER not enabled, fused all-reduce needs CC 9/10 + NVLink: **PYNCCL only**
    (`RFC-0058` L541-569).
  - Series protocol: ~9 h per arm (`RFC-0058` L628-664). Open question: the conv-tail layout would save ~750 pages,
    0.79 GB per card (estimate, `RFC-0058` L666-696). W54 estimated series B run 1's decode share at 55-82%
    (estimate; the record later gave 82.1%).
- **Verdict (this ledger's summary of the knob table):** at 262,144 with BF16 KV, every D knob is short of memory or
  unavailable except the prefill chunk.
- **Source:** `docs/reports/2026-11-30-w54-d-plan-report.md`; `RFC-0058` L438-569; `STATE.md` L105-108.

### D2. D probes at 262,144 (W55)

- **When / who:** 2026-11-30 10:56:36-11:06:27, right after series B; W55; merged `b983c10` / `0ce1463` 11:10.
- **Results:**

  | Probe | Reading | Peak MiB (card 0 / 1) |
  |---|---|---|
  | Async scheduling | refused: 5.75 GiB KV needed vs 5.21; max 226,944 tokens | 11,264 / 11,972 |
  | DSpark at 262,144 | refused: 5.58 GiB needed; max 241,088 tokens | 11,974 / 11,990 |
  | `BATCH` 1,280 | boots, 266,485 tokens, 1.02x | 15,172 / 15,188 |
  | `BATCH` 2,048 | refused: 5.75 GiB, 226,944 | 11,956 / 11,972 |
  | Native KV offload 4 GiB | boots, 277,692 tokens, 1.06x; 2.15 GB file per rank in `/dev/shm`; container cgroup 4 MiB free of 24,576 MiB | 15,134 / 15,150 |
  | FlashInfer PCIe IPC | dies: "peer access is not supported" | 15,120 / 15,136 |
  | DSpark at 8,448 | 36,096 tokens, 4.27x, then OOM at CUDA graph 26 of 35 | 15,986 / 15,994 |
  | Frozen (control) | boots; a 262,080-token request admitted 11:03:30-11:06:26, 0 preemptions, 0 OOM | 15,334 / 15,350 |

  DSpark model load 9.33 GiB per card, drafter 0.59 GiB; vLLM warns "Add 7 padding layers, may waste at most
  350.00%". Conv-tail facts: on 2026-11-28 at 8,448 / 5.6e9 bytes the patch-6 layout took the pool from 41,887 (4.96x)
  to 140,536 tokens (16.64x), 321 pages instead of 1,077, but it was tested only on 3 short prompts (byte-identical
  output) plus one 32-stream level with 0 errors. Inferred at 262,144 with conv-tail: 4,285 pages, 1,055 free, 1.246x
  (estimate).
- **Verdict:** "D's table therefore yields no timed arm on this hardware at 262,144 with BF16 KV"; `BATCH` 1,280 and
  KV offload are feasible but not timed; RFC-0058 notes series B's prefix hit rate was 94-96% (`RFC-0058` L738-758).
  Restored invocation `939668a7…`. W55 used `rm -rf` once, on its own scratch copy.
- **Evidence:** `/models/results/d-probe.0EaAaK`.
- **Source:** `docs/reports/2026-11-30-w55-d-probe-report.md`; `RFC-0058` L738-758; `STATE.md` L55-59.

## 6. DSpark (RFC-0059)

DSpark is Inkling's speculative drafter: the draft head proposes 7 tokens per step, sampled probabilistically, and the
target model verifies them (`--speculative-config '{"method":"dspark","num_speculative_tokens":7,
"draft_sample_method":"probabilistic"}'`, `RFC-0058` L438-497). On llama.cpp it was slower (E7). On vLLM it did not fit
at 262,144 next to the frozen KV (D2). W56 measured whether it is worth fitting; the owner said "go" on RFC-0059 at
~11:35Z on 2026-11-30 (accepted `2bb9747` 12:14), noting the shortage is VRAM, not RAM (`STATE.md` L63-66;
`rfcs/0059-dspark-at-256k.md` L6-7).

### S1. DSpark diagnostic at 8,448 tokens (W56)

- **When / who:** 2026-11-30 11:14:24-11:19:16; W56 (Claude Fable 5.2); merged `e9500f3` / `a3b2369` 11:22.
- **Question:** how much faster is DSpark per stream, what is its acceptance, does it reproduce greedy output, and
  what memory does it cost?
- **Configuration:** `MAX_LEN` 8,448, `KV_BYTES` 2e9, the five gate/3 coding prompts, greedy target; non-spec vs
  `SPEC=1`. Non-spec KV 14,958 tokens (1.77x), peak 11,956 / 11,972 MiB; DSpark KV 12,888 tokens (1.53x), peak
  12,992 / 13,008 MiB.
- **Results:**

  | Prompt | Non-spec tokens / tok/s | DSpark tokens / tok/s | Ratio |
  |---|---|---|---|
  | intervals | 673 / 58.92 | 757 / 87.60 | 1.49 |
  | csv | 1,024 / 58.80 | 1,024 / 101.13 | 1.72 |
  | dependencies | 1,024 / 58.72 | 1,024 / 73.55 | 1.25 |
  | splice | 1,018 / 58.64 | 1,024 / 82.67 | 1.41 |
  | cents | 1,024 / 58.67 | 1,024 / 96.42 | 1.64 |

  Overall 87.13 vs 58.74 tok/s = 1.48x; median ratio 1.49. One draft-and-verify step 38.1 ms (37.7-38.3) vs 17.0 ms for
  a plain step (2.24x); break-even 1.24 tokens accepted per step. Acceptance: 1,461 drafts, 10,227 draft tokens, 3,397
  accepted = **33.2%**, 2.33 tokens per draft; per prompt 33.6 / 41.2 / 25.3 / 31.0 / 38.3%; by draft position 72.2 /
  51.3 / 37.4 / 26.8 / 20.6 / 13.9 / 10.4%.
- **Greedy check: fails.** First divergence from non-spec greedy output at token 220 (intervals), 176 (csv), 128
  (dependencies), 313 (splice), 97 (cents). Non-spec at 8,448 reproduced W48 exactly.
- **Memory:** +1,036 MiB per card; graphs 35 piecewise + 16 full + 16 speculator = 0.98 GiB; at the frozen KV bytes
  that would be ~16,425 MiB per card (arithmetic, against a card later measured to hold 15,999 MiB, S2). vLLM warns that
  `max_num_scheduled_tokens` 1,024 with speculative decoding "may lead to suboptimal performance".
- **Verdict:** 1.49x is worth fitting; DSpark output is not the target's greedy output, so it is a new system row, not
  a tuning knob (`STATE.md` L60-62). Restored invocation `9bfc60d3…`.
- **Evidence:** `/models/results/d-diag.yuEjxA`.
- **Source:** `docs/reports/2026-11-30-w56-dspark-diagnostic-report.md`; `RFC-0058` L760-773.

### S2. DSpark at 262,144: routes A and B (W57)

- **When / who:** 2026-11-30 12:34:05-12:38:28; W57; merged `8484df5`, clarification `d481b38` (12:42).
- **Configuration:** route A: fewer sequences (`MAX_SEQS` 4, 2, 1), which drops most CUDA graphs, and `KV_BYTES`
  6.0e9 (pool 5,086 pages, need 5,075, 11 free). Route B: conv-tail
  layout (`INKLING_CONV_TAIL=1`, patch 6) with `KV_BYTES` 5.14e9 (pool 4,357, need 4,343, 14 free). With DSpark a page
  is 9/8 MiB and the drafter group needs 34 pages (`rfcs/0059-dspark-at-256k.md` L27-43, L88-96).
- **Results:** every KV line was exactly as predicted (A 262,712 tokens; B 262,989); every probe died at CUDA graph
  capture:

  | Probe | Where it died | Peak MiB |
  |---|---|---|
  | A, `MAX_SEQS` 4 | piecewise graph 5 of 11 | 15,986 / 15,994 |
  | A, `MAX_SEQS` 2 | full graph 1 of 2 | 15,986 / 15,990 |
  | A, `MAX_SEQS` 1 | after 7 graphs | 15,980 / 15,994 |
  | B | drafter graph 0 of 16 | 15,996 / 15,990 |

  A card holds **15,999 MiB**, not 16,380 (reserved 381 / 384 MiB). Model load at 262,144: 9.41-9.42 GiB (A), 9.45 GiB
  (B) vs 9.33 at 8,448; 7 graphs cost 184 MiB. Short of booting: A 232 / 123 / 69 MiB, B 109 MiB.
- **Verdict:** neither route alone fits (A drops graphs but adds KV; B shrinks KV but keeps all 67 graphs). Route C =
  A and B together: `SPEC=1 INKLING_CONV_TAIL=1 KV_BYTES=5140000000` with `MAX_SEQS` 4, then 2, then 1; predicted
  headroom 343 / 452 / 506 MiB (8 sequences: 124 MiB, below the 150 MiB bar), arithmetic from
  `capacity.predict_memory`. A DSpark series must run as unit `serve-agent` because the pinned runner reads the engine
  only from that unit (`STATE.md` L67-70; `RFC-0059` L98-112). Restored invocation `5a3e06f0…`.
- **Evidence:** `/models/results/d-fit.XGdf3j`.
- **Source:** `docs/reports/2026-11-30-w57-dspark-fit-report.md`; `RFC-0059` L88-112.

### S3. Route C at `MAX_SEQS` 4 (W58)

- **When / who:** 2026-11-30; probe 12:52:04-12:57:28, quality gate 12:58:32-14:04:58; W58; merged `5dd3841` /
  `e380ac1` 14:15.
- **Configuration:** `SPEC=1 INKLING_CONV_TAIL=1`, `MAX_LEN` 262,144, `MAX_SEQS` 4, KV 262,989 tokens (1.00x); config
  SHA `0af8cff4…c121`.
- **Results:** ready 15,348 / 15,364 MiB; peak 15,602 / 15,618; during a request 15,590 / 15,606; headroom 397 / 378
  MiB (predicted 343; predicted peak 15,656). Acceptance 3,409 / 10,171 = 33.52%, 2.346 per draft; per-prompt tok/s
  91.80 / 101.38 / 73.55 / 82.90 / 96.68; ratio vs W56 DSpark 1.003, vs non-spec **1.558** (1.253-1.724). gate/3 (a)
  pass: 0.00082 / 0.00160 / 0.00101.
- **What failed:** the prefix cache never hit: all 7 requests read 0 cached tokens and took 87-88 s; gate/3 collection
  took 51 min 37 s vs 6 min 7 s on the frozen engine (W38). 8,192-token prompts did hit (74%). W58's reading: conv-tail
  hits only when the prompt length mod 64 is 0 or 1. Without conv-tail the same bytes would hold 225,056 tokens.
- **Verdict:** fits, fast, gate passes, but unusable for an agent without prefix caching; the owner said "pode
  corrigir" ~14:30Z, recorded as the RFC-0059 amendment `bd75bb8` (16:19) (`RFC-0059` L137-163; `STATE.md` L71-79).
  Restored `1aa011e3` / `40adaf1f`.
- **Evidence:** `/models/results/d-fitc.Z5iWur`, `/models/results/d-dspark-fit-c-seqs4.cwPCTy`; leftover
  `/models/results/d-fitc.zQRISC`.
- **Source:** `docs/reports/2026-11-30-w58-dspark-route-c-report.md`; `RFC-0059` L114-135.

### S4. conv-tail prefix-cache fix (W59)

- **When / who:** 2026-11-30; window 1 17:02:48-17:08:19 (stopped by the log-proof rule; fix digest `f62185f5…3e57`),
  window 2 17:08:50-17:42:11; W59; merged `f39c152` / `cbe63ae` 17:46-17:47.
- **Diagnosis:** the miss is at residues 0-2 (W58 said 0-1); the deeper cause is that the tail-only allocation never
  backs the boundary block.
- **Fix:** overlay `lmark_conv_tail_fix.py` (SHA `2129100c…d33b`) loaded through a `vllm.general_plugins` PYTHONPATH
  overlay at `/models/overlays/lmark-conv-tail-fix.2129100c37056297`. Pages: frozen layout 5,075; patch 6 4,343; fixed
  4,445 (+102). `KV_BYTES` 5,250,000,000 = 4,450 pages, 5 spare, **262,438 tokens** at 1.00x (unfixed patch 6 would read
  268,602).
- **Results (window 2):** ready 15,454 / 15,470 MiB; peak 15,708 / 15,724; during a request 15,696 / 15,712; headroom
  **291 / 272 MiB** (predicted 238); the fix costs 106 MiB. gate/3 (a) 0.00082 / 0.00160 / 0.00115 (max 0.0179 / 0.0320 /
  0.0363); collection 5 min 22 s. Prefix cache: cold 86.96 / 87.11 / 87.13 / 88.29 / 87.05 s; cached 150,016 tokens in
  0.16 s, 149,952 in 0.26 s and 0.30 s; KL between cold and cached 1.2e-10. fixture-v2 (17:29:57-17:41:23): **39/40**
  (dependencies seed 983034036 failed its test at 2,676 tokens), 0 loops, 0 caps; pass-rate difference upper bound
  0.170 and loop-or-cap upper bound 0.104 (W53's bar: 17.5 pp).
- **Verdict:** series cleared. Series worktree `series-02-D59`, runner `e3f44992` + `7dfa8f37`, binary `cd2b369b…`,
  script `e968b362…`. The lead's start of the series was denied by the auto-mode safety check at ~17:47Z; the owner
  started it at 19:10:48Z (`STATE.md` L80-86). Restored `51e272f4…`.
- **Evidence:** `/models/results/d-dspark-fit-c-fix-seqs4.AfLvBu` (window 2), `.tzHBFl` (window 1).
- **Source:** `docs/reports/2026-11-30-w59-conv-tail-fix-report.md` (bounds at L244); `RFC-0059` L165-183.

### R7. Series D59: DSpark route C + fix, N=5

- **When / who:** 2026-11-30 19:10:48 (owner start) to 2026-12-01 03:05:56 (run 5 end); series closed and engine
  restored 03:08:48Z; started by the owner in terminal `seat-8d2ca3` (`series-d59.sh 5`); runner `e3f4499` + `7dfa8f37`
  (binary `cd2b369b…`); tools `cbe63ae`.
- **Configuration:** unit `serve-agent` with `SPEC=1 INKLING_CONV_TAIL=1`, overlay `2129100c`, `MAX_LEN` 262,144,
  `MAX_SEQS` 4, `KV_BYTES` 5.25e9 (262,438 tokens), `BATCH` 1,024, async off, DSpark 7 tokens probabilistic; system
  `DSP` (thinking high); labels `series: 0.2-D59`, `rfc0059_route: C`, `conv_tail_fix: 2129100c…`, `max_seqs: 4`,
  `nice: 10`, `rfc0058_d` (mandatory label) and `rfc0059: DSpark new system row; greedy check failed (W56)`.
- **Results** (`RFC-0059` L185-212 for wall, end, gate, request-sum tokens and decode tok/s; the other columns from
  `REC DSP/1..5`, averages computed for this ledger):

  | Run | t0 -> end (UTC) | Wall s | End | App gate | Request sum | `usage.output` | Requests (usage / relay) | Compactions | Decode / prefill / tool s | Peak ctx | Decode tok/s | Card J (avg W) |
  |---|---|---|---|---|---|---|---|---|---|---|---|---|
  | 1 | 19:13:04.7 -> 20:37:56.4 | 5,091.7 | done | pass | 294,574 | 294,574 | 350 / 350 | 2 | 3,192.4 / 1,701.7 / 189.6 | 221,851 | 92.3 | not recorded (not exclusive) |
  | 2 | 20:40:26.1 -> 22:37:56.3 | 7,050.1 | done | pass | 395,700 | 336,175 | 400 / 406 | 2 | 4,663.5 / 2,062.6 / 314.7 | 222,811 | 84.8 | 1,276,649 (181.1) |
  | 3 | 22:40:28.3 -> 00:03:46.0 | 4,997.7 | done | pass | 299,218 | 263,291 | 266 / 270 | 2 | 3,480.3 / 1,409.9 / 100.1 | 222,623 | 85.9 | 917,079 (183.5) |
  | 4 | 00:06:15.5 -> 01:40:37.1 | 5,661.6 | done | pass | 336,064 | 298,442 | 315 / 320 | 2 | 3,825.1 / 1,705.4 / 124.8 | 224,392 | 87.8 | 1,038,879 (183.5) |
  | 5 | 01:43:05.6 -> 03:05:56.6 | 4,971.0 | **blocked** | **fail** (egress 12) | 287,091 | 262,946 | 297 / 300 | 2 | 3,326.0 / 1,172.2 / 465.3 | 225,697 | 86.2 | 848,266 (170.6) |

  Events: 0 crashes, 0 OOM, 0 engine restarts, 0 relay drops in all five; preemptions 0 in runs 2-5 (not recorded
  for run 1). KV peak 0.841 / 0.843 / 0.859 / 0.863 for runs 2-5 (run 1 not recorded). Cache hit 0.945 / 0.941 / 0.935
  / 0.955 for runs 2-5. Run 1 was not exclusive: the owner's `seat-235ed3` worked ~1 min at 19:35:12Z, so its engine-side
  token, cache, KV and energy fields are null.
- **Series statistics:** completed and gated 4 of 5; **median 5,376.6 s (1 h 29 min 37 s), MAD 332.0 s**; min 4,997.7,
  max 7,050.1; request-sum output median 317,641. Series B: median 10,346.3 s, MAD 1,043.6 s. **1.92x faster**; the
  difference (4,969.7 s) is far above the larger MAD. Without the non-exclusive run 1: n=3, median 5,661.6 s, MAD
  663.9 s.
- **Like-for-like tokens (computed for this ledger):** by request sum, B median 315,335 vs D59 317,641 (+0.7%); by
  `usage.output`, B 279,643 vs D59 296,508 (+6.0%). Both engines wrote about the same amount, so the speed-up is not
  from writing less. Decode seconds fell from 8,064-10,017 (B) to 3,192-4,664 (D59); prefill seconds stayed in the
  same range (B 1,202-1,758, D59 1,172-2,063), so prefill's share rose to 24-33%.
- **Run 5:** the app was built; at the end the agent ran `git commit`, found no git identity in the jail and called
  omp's `ask` tool for a name and email; the runner ended it as `blocked` ("omp waits for human input"). Its app gate
  failed only on egress: each of the two builds made 6 denied connection attempts (2 unix, 4 non-loopback); every other
  check passed. Runs 1-4 had no egress.
- **Stability (RFC-0010): not met.** The declared block of 5 is broken by run 5; runs 1-4 have CV 0.166 (bar 0.10) and
  worst-to-best 1.41 (bar 1.25); no soak ran. The spread follows how much the model writes (run 2: 395,700 tokens),
  not the engine (decode 85-92 tok/s on every run).
- **Comparability:** system against system (DSpark output differs from the target's greedy output; route C changes
  `MAX_SEQS` and the KV layout); not an RFC-0009 tuning verdict. Adopting DSpark for daily use is the owner's decision
  (4 simultaneous requests instead of 16; the cache holds one long context at a time) (`para-o-dono.md` L38-39).
- **After:** daily engine restored, invocation `c111ad29…`, verified 03:08 UTC; preview of run 3 on ports 18104 /
  18105.
- **Evidence:** run dirs `~/.local/share/lmark/runs/01-viewer/DSP/1..5`; engine dir `/models/results/d-series-d59.DLwe2g`;
  log `~/.local/share/lmark/lead/series-d59-20261130.log`.
- **Source:** `rfcs/0059-dspark-at-256k.md` L185-212; `STATE.md` L80-98; `docs/reports/para-o-dono.md` L20-39;
  `REC DSP/1..5`.

### S5. Streaming output speed by context: series B vs DSpark

- **When / who:** lead analysis committed `68fe09d` 2026-11-30 22:43 (run 1 of D59 only); figures for all five D59 runs
  are computed here.
- **Method:** relay request items of the run records; requests with >= 64 output tokens; rate = output tokens / (end
  - first token), pooled by prompt-length bucket (token-weighted).
- **Results** (`para-o-dono.md` L41-55; recomputed for this ledger from `REC HIGH/1..3`, `REC DSP/1..5` and `REC MED/1`,
  request counts in brackets):

  | Context | Series B (3 runs pooled) | DSpark run 1 | DSpark, all 5 runs (computed) | 0.1 run, medium (computed) |
  |---|---|---|---|---|
  | < 32k | 55 (54.9, n=9) | 140 (139.9, n=3) | 132.4 (n=14) | 53.6 (n=2) |
  | 32-64k | 49 (48.5, n=74) | 95 (95.1, n=31) | 101.6 (n=189) | 48.3 (n=27) |
  | 64-100k | 44 (44.1, n=163) | 93 (93.3, n=78) | 89.7 (n=333) | 43.7 (n=31) |
  | 100-150k | 40 (39.5, n=258) | 94 (93.9, n=117) | 93.1 (n=393) | 38.7 (n=8) |
  | > 150k | 33 (33.2, n=385) | 90 (89.9, n=106) | 82.0 (n=637) | 32.5 (n=42) |
  | Weighted | **37** (36.8) | **92** (92.3) | 87.2 | 38.2 |

  The < 32k buckets hold very few requests.
- **Estimates recorded with it (not measurements):** with 288 GB/s per card and ~3B active parameters, the ceiling is
  ~340 tok/s at short context and ~90 tok/s at 150k without speculation; the context-dependent part already runs near
  bandwidth, and the gap is the fixed per-token cost (~17 ms against ~3 ms) (`para-o-dono.md` L51-55).
- **Verdict:** DSpark is ~2.5x faster per stream at every context; it holds ~90 tok/s above 150k where B falls to 33.

## 7. Measured speed facts (consolidated)

Every row repeats a number from an entry above; follow the entry for its source. "Computed" rows are this ledger's
arithmetic on recorded numbers.

### 7.1 Single-stream decode speed by context

| Engine and launch | Context (prompt tokens) | Decode tok/s, one stream | Kind | Entry |
|---|---|---|---|---|
| llama.cpp mainline b12774, Q4 split, f16 KV | short | 16 | measured | E2 |
| llama.cpp Unsloth, Q4 split, f16, 20 slots | 3,584 and 7,680 | 42 | measured | E4 |
| llama.cpp Unsloth, Q4 split, f16, 16 slots | 3,584 / 7,680 | 42.5 / 41.2 | measured | E8 |
| llama.cpp Unsloth, one Q3 per card | 3,584 / 7,680 | 46.5 / 45.3 | measured | E6 |
| llama.cpp Unsloth, Q4 + DSpark drafter | 3,584 / 7,680 | 25.0 / 24.4 | measured | E7 |
| vLLM NVFP4 SM89, `MAX_LEN` 8,448, async on | 3,584 / 7,680 | 61.4 / 60.4 | measured | E12 |
| vLLM non-spec, `MAX_LEN` 8,448 (W56) | coding prompts (short) | 58.64-58.92 | measured | S1 |
| vLLM frozen engine copy (W52), from ms/token | 8,192 / 150,000 | 55.0 / 36.9 (= 1000 / 18.19 and 1000 / 27.07) | computed | C3 |
| vLLM frozen engine, task-1 streaming (series B pooled) | <32k / 32-64k / 64-100k / 100-150k / >150k | 55 / 49 / 44 / 40 / 33 (weighted 37) | measured | S5 |
| vLLM DSpark at 8,448 (W56) | coding prompts | 73.55-101.13 (overall 87.13) | measured | S1 |
| vLLM DSpark route C at 262,144 (W58) | coding prompts | 73.55-101.38 | measured | S3 |
| vLLM DSpark route C + fix, task-1 streaming (D59 run 1) | <32k / 32-64k / 64-100k / 100-150k / >150k | 140 / 95 / 93 / 94 / 90 (weighted 92) | measured | S5 |
| vLLM DSpark route C + fix, all 5 D59 runs | same buckets | 132.4 / 101.6 / 89.7 / 93.1 / 82.0 (weighted 87.2) | computed | S5 |
| Ceiling at 288 GB/s per card, ~3B active | short / 150k | ~340 / ~90 without speculation | **estimate** | S5 |

### 7.2 Prefill speed

| Engine | Prompt | Prefill | Kind | Entry |
|---|---|---|---|---|
| llama.cpp Unsloth Q4 split | 3,584 / 7,680 | 984 / 1,044 tok/s (own counter); 546-584 tok/s derived from bench TTFT | measured | E10 |
| llama.cpp, KV in host RAM | ~3.5k | 179 tok/s | measured | E9 |
| llama.cpp mainline, Q8 reference, 64-token chunk | 8,192 / 150,000 | 137-139 / ~53 tok/s | measured | Q1 |
| vLLM NVFP4 frozen launch | 8,192 / 150,000 | 910-1,024 / 1,485-1,515 tok/s | measured | Q1 |
| vLLM DSpark route C (cold 150k) | ~150,000 | 86.96-88.29 s (~1,700 tok/s computed) | measured / computed | S3, S4 |
| vLLM DSpark route C + fix, cached 150k | 150,016 / 149,952 | 0.16-0.30 s | measured | S4 |
| vLLM frozen, agentbench window | mixed | 165k computed tokens at 214 tok/s over the window | measured | E17 |

### 7.3 Combined output tok/s by simultaneous streams (2026-11-28, short context only)

| Launch | ctx | 1 | 4 | 8 | 16 | 32 | Entry |
|---|---|---|---|---|---|---|---|
| llama.cpp Unsloth Q4 f16, 20 slots | 4k | 28.2 | 37.1 | 45.0 | 53.7 | 60.4 | E4 |
| same | 8k | 19.9 | 24.9 | 27.1 | 33.5 | 36.6 | E4 |
| llama.cpp Unsloth Q4 q8_0 KV | 4k | 32.3 | 49.1 | 52.8 | 59.2 | 64.5 | E5 |
| same | 8k | 24.1 | 32.6 | 34.5 | 37.5 | 38.9 | E5 |
| llama.cpp two Q3 replicas | 4k | 34.9 | 89.0 | 88.7 | 89.3 | 87.1 | E6 |
| same | 8k | 26.7 | 63.1 | 62.6 | 63.1 | 62.7 | E6 |
| llama.cpp Q4 + drafter, 16 slots | 4k | 19.1 | 28.7 | 32.7 | 33.1 | 35.8 | E7 |
| same | 8k | 14.7 | 16.8 | 19.0 | 25.5 | 24.8 | E7 |
| llama.cpp Q4, 16 slots | 4k | 29.1 | 46.4 | 50.6 | 61.0 | 60.1 | E8 |
| same | 8k | 20.1 | 26.2 | 31.4 | 35.9 | 36.7 | E8 |
| **vLLM NVFP4 TP2+EP2, async on** | 4k | 51.3 | 95.2 | 118.8 | **148.8** | 146.8 | E12 |
| same | 8k | 42.6 | 69.6 | 82.0 | 88.5 | 89.5 | E12 |
| vLLM, async off | 4k | 48.3 | - | - | 141.7 | - | E14 |
| vLLM vt01 async / vt02 no async | 4k | - | - | - | 146.9 / 141.0 | 147.1 / 153.7 | E15 |
| same | 8k | - | - | - | 87.5 / 91.4 | 88.3 / 90.8 | E15 |

`conc.sh` (decode only, short prompts): Unsloth 40 / 63 / 85 / 106 / 150 / 171 at 1 / 2 / 4 / 8 / 16 / 20 streams
(E2). **Nothing has been measured at 262,144 with more than one stream** (`RFC-0060` L24-25); in every task-1 run at
most 2 requests were in flight (R6, R7).

### 7.4 Per-step costs

- Frozen engine, one token: 18.19 ms at 8,192 and 27.07 ms at 150,000 (bracketing controls); 18.99 / 27.51 ms traced;
  W49 control at 8k 18.01 ms mean (C2, C3).
- Plain step 17.0 ms vs DSpark draft-and-verify step 38.1 ms (2.24x); break-even 1.24 accepted tokens per step;
  measured acceptance 33.2% (W56) and 33.52% (W58), 2.33-2.35 tokens per draft (S1, S3).
- Admission to first token with a cached prompt: 82.45-85.51 ms at 8k, 165-168 ms at 150k; device end to first token
  2.3 ms (C3).
- Relay: 2.5 ms streamed first byte in the container vs 115 ms through the host path (E17).

### 7.5 Profile breakdown (W52, traced token)

At 8,192 / 150,000: FP4 MoE 3.35 / 3.35 ms; attention and other GPU work 7.38 / 16.14 ms; sampling 1.90 / 1.90 ms;
TP all-reduces 0.65 / 0.65 ms; EP combine 0.61 / 0.61 ms; CPU scheduler 0.20 / 0.16 ms; unresolved 4.91 / 4.69 ms;
97 BF16 all-reduces per token (446,976 bytes per rank); exposed collectives ~1.26 ms. Full table in C3.

### 7.6 Memory

- **Card:** 16,380 MiB nominal; allocatable 15,999 MiB (reserved 381 MiB on card 0, 384 on card 1) (S2;
  `tools/equivalence/capacity.py` L18-47). Free at engine start 15.31-15.33 GiB (D1).
- **Weights per card:** 9.0 GiB text-only, 9.6 with vision (11-28 launch at 8,448; E11); 8.88 GiB (frozen launch, D1);
  DSpark model load 9.33 GiB at 8,448 (D2) and 9.41-9.45 GiB at 262,144 (S2); drafter 0.59 GiB.
- **KV lines** (tokens, concurrency):

  | Launch | KV tokens | Concurrency | Entry |
  |---|---|---|---|
  | 8,448, 4.7e9, async on | 19,669 | 2.33x | E12, E14 |
  | 8,448, 4.7e9, async off | 35,156 | 4.16x | E14 |
  | 8,448, 5.6e9, conv-tail (2026-11-28) | 41,887 -> 140,536 | 4.96x -> 16.64x | D2 |
  | 8,448, 2e9, non-spec / DSpark | 14,958 / 12,888 | 1.77x / 1.53x | S1 |
  | 8,448, DSpark (W55) | 36,096 | 4.27x (then OOM at graph capture) | D2 |
  | 262,144, 5.6e9, async off (frozen) | 277,692 | 1.06x | E16, D1 |
  | 262,144, `BATCH` 1,280 | 266,485 | 1.02x | D2 |
  | 262,144, async on | max 226,944 (refused) | - | D2 |
  | 262,144, DSpark at 5.6e9 | max 241,088 (refused) | - | D2 |
  | 262,144, route A 6.0e9 / route B 5.14e9 | 262,712 / 262,989 | - (OOM at graphs) | S2 |
  | 262,144, route C 5.14e9 | 262,989 | 1.00x | S3 |
  | 262,144, route C + fix 5.25e9 | 262,438 | 1.00x | S4, R7 |
  | 200,000, DSpark, 4,098,097,152 bytes | 3,474 pages | - | **estimate** (P1) |

- **Graphs:** DSpark adds 35 piecewise + 16 full + 16 speculator graphs = 0.98 GiB (1,003 MiB for 67 graphs in
  `capacity.py`); 7 graphs cost 184 MiB; DSpark adds +1,036 MiB per card at 8,448 (S1, S2).
- **Peaks and headroom (MiB, card 0 / 1):** frozen engine 15.13 / 15.15 GB after load, 15.37 GB peak (E17); frozen with
  a 262,080-token request 15,334 / 15,350 (D2); route C 15,602 / 15,618, headroom 397 / 378 (S3); route C + fix
  15,708 / 15,724, headroom 291 / 272 (S4). Bar: 150 MiB.
- **Host RAM:** `llama-server` held 22 of 24 GiB in the KV-in-RAM test (E9); vLLM native KV offload of 4 GiB left 4 MiB
  free of the 24,576 MiB container cgroup (D2).
- **Per-stream KV (estimates):** ~0.4 GB per stream at 8k (`RYZ` L123-133); ~0.6 GB per card per 32k session
  (`RYZ` L521-526); ~230 MB per 8,448-token request with a window ring (`RYZ` L494-514). With the frozen pool,
  KV peaked at 0.82-0.86 of the pool in every task-1 run (R3, R6, R7).

### 7.7 Power

- Card limit 165 W (`RYZ` L252-255).
- llama.cpp under load: 50-70 W per card (E2). No power was recorded for any vLLM bench row of 2026-11-28.
- Idle: 7.46 + 9.80 W (W2, R1); run-record idle baselines 6.99-7.53 W (card 0) and 9.58-10.54 W (card 1), except D59
  run 1 at 11.24 / 13.69 W.
- **Timed runs, whole-run average card power** (computed for this ledger as recorded card energy / wall time; it
  includes prefill, tool and idle time; peak power is not in the fields read):

  | Run | Card J total | Avg W both cards | Avg W card 0 / 1 |
  |---|---|---|---|
  | 0.1 (R3) | 858,373 | 178.4 | 87.9 / 90.5 |
  | B 1 / 2 / 3 (R6) | 2,121,615 / 1,658,457 / 1,847,155 | 173.9 / 178.3 / 178.5 | 85.6-88.1 / 88.3-90.5 |
  | D59 2 / 3 / 4 / 5 (R7) | 1,276,649 / 917,079 / 1,038,879 / 848,266 | 181.1 / 183.5 / 183.5 / 170.6 | 83.8-90.4 / 86.8-93.2 |
  | D59 1 | not recorded (not exclusive) | - | - |

  Per card that is 51-57% of the 165 W limit. Energy per task-1 run: 0.238 kWh (0.1), 0.46-0.59 kWh (B), 0.24-0.35
  kWh (D59 runs 2-5).

## 8. Never tried, blocked or planned

### P1. RFC-0060: combined output speed and card power; DSpark at 200,000 (planned, not run)

- **When / who:** accepted 2026-12-01 at the owner's request (commit `8f76747`); brief `(worker brief, not published)`.
- **Question:** how total tok/s and card watts grow with simultaneous streams on three launches: F (frozen
  `serve-agent`, 262,144, `MAX_SEQS` 16, 5.6e9), C (DSpark route C + fix, 262,144, `MAX_SEQS` 4, 5.25e9) and C200 (as C
  at 200,000 with `MAX_SEQS` 16, else 12, else 8, `KV_BYTES` 4,098,097,152 or what `capacity.predict` says boots).
- **Predictions (estimates, `RFC-0060` L29-33):** at 262,144 DSpark `MAX_SEQS` 6 would leave 135 MiB (below the bar)
  and 16 would be 411 MiB short; at 200,000 the pool needs 3,474 pages, freeing ~1,092 MiB per card, with headroom 681
  / 899 / 1,118 MiB at `MAX_SEQS` 16 / 12 / 8. The lead's earlier arithmetic: DSpark on the frozen launch fits ~192k,
  conv-tail alone ~237k, route C at `MAX_SEQS` 4 up to ~274k (estimates, `STATE.md` L99-104).
- **Status:** not run; waits for `seat-235ed3` and `seat-0e3257` to be idle (`docs/reports/para-o-dono.md` L89-91).

### Other items

| Item | Status | Why / what is known | Source |
|---|---|---|---|
| gpu-unlock on the real cards | Never loaded | Pack never published; would need another reboot; only FP16/BF16/TF32 matmul, not decode | H2, H4 |
| P2P driver patch (aikitoria) + `iommu=pt` | Never tried | Host change; claimed 6 -> 13 GB/s (owner's research, unverified) | `RYZ` L433-454 |
| FlashInfer PCIe IPC all-reduce | Blocked (tried twice) | "peer access is not supported between these two devices" | E13, D2 |
| CUSTOM / SYMM_MEM / NCCL_SYMM_MEM / fused all-reduce | Unavailable | No P2P; capability 8.9; world size 4 needed; CC 9/10 + NVLink needed. PYNCCL only | `RFC-0058` L541-569 |
| Pipeline parallel | Never tried | Every record has `pipeline_parallel: 1`; the only mention is a DeepInfer note (it refuses PP) | `RYZ` L502 |
| llama.cpp tensor split | Blocked | Not implemented for `inkling2_loop` | E1, E3 |
| llama.cpp expert parallel | Does not exist | No such mode in either build | `VER` L39-57 |
| ninfer-all as an engine | Downloaded, never benchmarked | Endpoints unsuitable for the log-prob gate; no throughput reading | section 3 notes |
| SGLang after the SM89 patch | Never benchmarked | Patch and scripts exist; no run recorded | E3 |
| FP8 KV (vLLM) | Never tried | Owner refused KV quantisation ("quantizar KV deixa o modelo burro") | `STATE.md` L99-104 |
| q8_0 KV (llama.cpp) | Measured once (E5), then excluded | Owner's "sem quant no kv" | E5 |
| Q3 weights | Measured (E6), rejected | "no q3, its too shitty. q4 minimum." | E6 |
| Q3 replicas with q8_0 KV | Never tested | - | `RYZ` L232-302 |
| Reduced mainline llama.cpp row | Cut off | gpu-host restarted 2026-11-28 13:59 (another OS publish) | E9 note |
| Phase A vt03-vt05 | Not recorded | Stopped at vt05 (conv-tail) by the owner's 16:19 stop | E15 |
| DSpark adaptive verification | Not checked | Seen in vLLM docs v0.32.0 only | `RYZ` L494-514 |
| Async scheduling at 262,144 | Refused | Needs 5.75 GiB KV vs 5.21 | D2 |
| Prefill chunk `BATCH` 1,280 | Boots, never timed | "feasible, not timed" | D2; `RFC-0058` L727-735 |
| vLLM native KV offload | Boots, never timed | 94-96% prefix hit in series B | D2 |
| vLLM KV on NVMe | Never tried | llama.cpp slot save/restore only (E10) | E10 |
| More than 2 concurrent requests at 262,144 | Never measured | Planned in P1 | `RFC-0060` L24-25 |
| One card for weights, the other for KV | Not tried (arithmetic) | Weights 18 GiB in total; KV over PCIe 20-50x slower | `para-o-dono.md` L69-70 |
| RFC-0009 timed tuning experiment | Never run | Tooling only (R5) | R5 |
| RFC-0010 two-hour near-256k soak | Never run | Neither series reached it | R6, R7 |
| Greedy-exact DSpark | Fails | DSpark output diverges from greedy at tokens 97-313 | S1 |
| Loop detector in the daily engine | Owner's decision, pending | Lead's advice: no | `para-o-dono.md` L39 |

## 9. Evidence index

### 9.1 Result directories (inside `gpu-workbench`)

| Path | Entry |
|---|---|
| `/models/results/20261128T060238Z-llama-unsloth-q4-layersplit` | E4 |
| `/models/results/20261128T071512Z-llama-unsloth-q4-layersplit-kvq8` | E5 |
| `/models/results/20261128T081859Z-llama-unsloth-q3-replicas` | E6 |
| `/models/results/20261128T090818Z-llama-unsloth-q4-layersplit-dspark` | E7 |
| `/models/results/20261128T105416Z-llama-unsloth-q4-layersplit-np16` | E8 |
| `/models/results/aborted-20261128T120334Z-llama-unsloth-q4-layersplit-kvram-kv-in-ram-too-slow` | E9 |
| `/models/results/kv-nvme-20261128.jsonl` | E10 |
| `/models/results/quick-20261128T141332Z-vllm-sm89` | E11 |
| `/models/results/20261128T141701Z-vllm-nvfp4-tp2-ep2-sm89` | E12 |
| `/models/results/w38-preflight.lhzNDQ` (incl. `inkling-equivalence-1`) | Q1, Q2 |
| `/models/results/w46-decode.Updiqx` | C1 |
| `/models/results/w49-decode.JSKsqU` | C2 |
| `/models/results/w52-decode.ZgWF6M` | C3 |
| `/models/results/w50-pre-d.EFVcLA`, `/models/results/w50-pre-d.TDPkTP` | Q5, Q6 |
| `/models/results/w53-fixture-v2.UX0YZW` | Q7 |
| `/models/results/d-probe.0EaAaK` | D2 |
| `/models/results/d-diag.yuEjxA` | S1 |
| `/models/results/d-fit.XGdf3j` | S2 |
| `/models/results/d-fitc.Z5iWur`, `/models/results/d-dspark-fit-c-seqs4.cwPCTy`, leftover `/models/results/d-fitc.zQRISC` | S3 |
| `/models/results/d-dspark-fit-c-fix-seqs4.AfLvBu`, `.tzHBFl` | S4 |
| `/models/results/d-series-d59.DLwe2g` | R7 |

### 9.2 Logs

- Engine start errors: `/models/logs/serve-<config>.log` (E3); 256k probe `/models/logs/probe-vllm-256k.log` (E16);
  daily engine `/models/logs/serve-agent.log`; setup `/models/logs/setup-*.log` (H3).
- Series: `~/.local/share/lmark/lead/series-b-20261130.log` (R6), `~/.local/share/lmark/lead/series-d59-20261130.log`
  (R7).

### 9.3 Scripts and code

- Workbench (`/models/run/`, mirrored at `~/ops-notes/gpu-workbench/run/`): `bench.sh`,
  `run-all.sh`, `bench_summarize.py`, `metrics.py`, `table.sh`, `conc.sh`, `probe.sh`, `quick.sh`, `exp.sh`,
  `kv-nvme.py`, `prof.sh`, `try-serve.sh`, `env.sh`, `lib-llama.sh`, `llama-*.sh` (one per llama.cpp configuration),
  `vllm-nvfp4-tp2-ep2{,-sm89,-dspark}.sh`, `sglang-nvfp4-tp2-ep2{,-sm89,-dspark}.sh`, `agent-metrics.py`, `vllm-top.py`,
  `make-prompts.py`, `standin-cpu.sh`.
- Agent benchmark: `~/ops-notes/gpu-workbench/agentbench/` (`agentbench.py`, `tasks.json`,
  `results/l1/`, `results-l1.out`) (E17).
- Patches: `/models/engines/{vllm,sglang}/PATCHES.md`, originals as `.orig` (E11); conv-tail fix overlay
  `/models/overlays/lmark-conv-tail-fix.2129100c37056297` (S4).
- Capacity arithmetic: `tools/equivalence/capacity.py` (pages, memory and graph predictions).
- Pins: `/models/VERSIONS.md` (`VER`); downloads `/models/setup/download-verification.json`.

### 9.4 Run records

- `~/.local/share/lmark/runs/01-viewer/omp-19.2.1_inkling-2-mini_nvfp4_think-medium/1` (R3).
- `~/.local/share/lmark/runs/01-viewer/omp-19.2.1_inkling-2-mini_nvfp4_think-high/1..3` (R6).
- `~/.local/share/lmark/runs/01-viewer/omp-19.2.1_inkling-2-mini_nvfp4-dspark_think-high/1..5` (R7).
- Smoke and engine tests under `~/.local/share/lmark/runs/00-smoke/` (R1, R2, R4).

### 9.5 Documents

- RFCs: `rfcs/0009-serving-tuning-protocol.md` (tuning), `rfcs/0010-stability-bar.md` (stability), `rfcs/0058-serving-equivalence-and-decode-profile.md`,
  `rfcs/0059-dspark-at-256k.md`, `rfcs/0060-combined-throughput-and-power.md`; index `rfcs/README.md` L71-76.
- Reports (`docs/reports/`): `2026-11-28-w1-runner-go-report.md`, `2026-11-28-w1-runner-python-findings.md`,
  `2026-11-28-w2-telemetry-go-report.md`, `2026-11-29-engine-tests-p1-p4.md`, `2026-11-29-w5-tuning-series-report.md`,
  `2026-11-29-w37-runner-fixes-report.md`, `2026-11-29-w38-equivalence-gate-report.md`, `2026-11-29-w45-gate2-report.md`,
  `2026-11-29-w46-decode-profile-report.md`, `2026-11-29-w47-gate3-report.md`, `2026-11-29-w48-gate3-coding-report.md`,
  `2026-11-29-w49-decode-profile-report.md`, `2026-11-29-w50-pre-d-audit-optest-report.md`,
  `2026-11-29-w50b-optest-report.md`, `2026-11-29-w51-fixture-v2-report.md`, `2026-11-29-w52-decode-profile-report.md`,
  `2026-11-29-w53-fixture-v2-run-report.md`, `2026-11-30-w54-d-plan-report.md`, `2026-11-30-w55-d-probe-report.md`,
  `2026-11-30-w56-dspark-diagnostic-report.md`, `2026-11-30-w57-dspark-fit-report.md`,
  `2026-11-30-w58-dspark-route-c-report.md`, `2026-11-30-w59-conv-tail-fix-report.md`, `para-o-dono.md` (owner summary,
  Portuguese).
- Briefs: `(worker brief, not published)` through `(worker brief, not published)`.
- State and handoff: `STATE.md`, `docs/handoffs/2026-12-01-lead-handoff.md`, `releases/lmark-0.1.md`.
- Outside the repo: `RYZ`, `UNL`, `VER`, `~/ops-notes/gpu-workbench-setup-report.md`,
  `~/ops-notes/evidence/nvidia-unlock-pack/`.

## 10. Where sources disagree, and what is missing

### 10.1 Conflicts (later source named)

1. **Output-token accounting.** Series B is quoted by `usage.output` (318,310 / 270,873 / 279,643; `RFC-0058`
   L727-735, `para-o-dono.md` L5-18); D59 by the relay request sum (294,574 / 395,700 / 299,218 / 336,064 / 287,091;
   `RFC-0059` L185-212, later). B by request sum is 363,636 / 301,454 / 315,335 (`STATE.md` L87-88 gives run 1; all
   three in `REC HIGH/1..3`). D59 runs 2-5 by `usage.output`: 336,175 / 263,291 / 298,442 / 262,946. Like for like the
   two series wrote about the same (R7).
2. **Per-token cost.** `RFC-0058` L411 and `STATE.md` L131-132 give 18.19 / 27.07 ms (W52's unprofiled controls);
   `RFC-0060` L26-28 (later) gives 18.99 / 27.51 ms (W52's traced values, slowed 4.35% / 1.61% by the profiler).
3. **conv-tail prefix-cache miss.** W58, `RFC-0059` L114-135 and `STATE.md` L71-79: hits only when prompt length mod 64
   is 0 or 1. W59 (later): the miss is at residues 0-2, and the cause is that the boundary block is never backed.
4. **Card capacity.** W56 and earlier arithmetic used 16,380 MiB (W56's "~16,425 MiB" overrun); W57 (later) measured
   15,999 / 15,996 MiB allocatable.
5. **DSpark KV shortfall at 262,144.** W55 / `RFC-0059` L18-23: ~668-678 (670) more 1 MiB pages. W57 (later): with DSpark
   a page is 9/8 MiB and the drafter group needs 34 pages; the real failure was graph memory.
6. **q8_0 KV speed.** `RYZ` L284: "7% to 32% faster"; `RYZ` L330-334 (later): mostly an artefact of the memory-starved
   f16 baseline.
7. **Series B decode share.** `para-o-dono.md` L13 "~80%"; `RFC-0058` L727-735 82 / 87 / 83%; records 82.1 / 86.7 /
   82.8%; W54's earlier estimate for run 1: 55-82%.
8. **Patch numbering.** `RYZ` L392-413 lists five "walls" (including the memory flags, with gdc and compiler under one
   item); `RFC-0058` / W38 (later) number six patch files, with `sconv_swa_attn.py` (conv-tail) as patch 6. Later
   sources all use the six-file numbering.
9. **Weights per card.** 9.0 GiB (`RYZ` L404-413, 8,448 launch), 8.88 GiB (`RFC-0058` D plan, frozen launch), 9.33 GiB
   (DSpark load, W55/W56), 9.41-9.45 GiB (DSpark at 262,144, W57). Different launches; not reconciled in any source.
10. **Power.** `RFC-0060` L24-25 (2026-12-01): "No power reading exists for vLLM or DSpark." The run records do hold
    whole-run card energy for vLLM runs (0.1, B) and DSpark (D59 runs 2-5): 171-184 W average for both cards (7.7).
    RFC-0060's statement is true only for multi-stream throughput readings.
11. **D59 end time.** `RFC-0059` L185: "to 2026-12-01 03:07 UTC"; `STATE.md` L93-98: "DONE (2026-12-01 03:08:48Z)";
    record: run 5 ended 03:05:56.6; `para-o-dono.md` L35: engine verified 03:08 UTC.
12. **Run start times.** `STATE.md` and `git show d983bbb:STATE.md` give runner/prepare starts (B run 3 08:00:55Z, D59
    run 2 20:39:18Z, run 4 00:05:08Z); the records' `t0` is 67-68 s later, after prepare and warm-up. Wall times use t0.
13. **Request counts.** `para-o-dono.md` gives B 334 / 348 / 272 (`usage.requests`); the relay counted 339 / 351 / 277.
14. **fixture-v2 bounds.** W53 reports 10.376 pp against 17.5 pp; W59 reports fractions 0.170 and 0.104. Same bars,
    different units; W59's pass-rate bound (0.170) is close to the 0.175 bar.

### 10.2 Gaps (not recorded)

- No combined (multi-stream) power reading for vLLM or DSpark; no peak power per run in the fields read; no power for
  any 2026-11-28 vLLM bench row.
- Nothing measured at 262,144 with more than 2 requests in flight.
- ninfer-all never benchmarked; SGLang never run after its SM89 patch.
- No timed RFC-0009 experiment; no RFC-0010 soak; no RFC-0010 verdict recorded for series B (computed here: CV 0.138,
  worst-to-best 1.31, both over the bars).
- Phase A vt03-vt05 results; Q3 replicas with q8_0 KV; the reduced mainline row.
- Exact times for H1, E1, E10 and the W37 runs (R4); a separate GPU window for gate/3 (a) (Q3).
- D59 run 1 engine-side fields (energy, KV peak, preemptions, cache hit): null because the run was not exclusive.
- gpu-unlock on real AD106 cards: never tested; the mapping of the six patch digests to files is not in the lines read.
- DSpark adaptive verification: not checked on the nightly.

## 11. Audit corrections (2026-12-01, Gemini 4 Neon High)

An independent read-only audit (`sandbagging-audit`) against primary SQLite traces, 1 Hz `nvidia-smi.csv` files,
workbench logs, and live `omp` wire traffic found the following corrections to sections 3–10 above:

1. **Roofline arithmetic (sections 6 S5, 7.1):** The `~340 tok/s (~3 ms)` short-context and `~90 tok/s` 150k non-spec
   estimates assumed `~3B` active parameters. From `/models/nvfp4/config.json` and `README.md:104`, Inkling-2-Mini runs
   48 layer visits per token (`5.4B` effective active params) with unquantized BF16 attention (`1,291.7 MB/card`) and
   BF16 `lm_head` (`463.2 MB/card`), plus EP=2 MoE traffic (`1,171.2 MB/card` at `5.094` expected max experts/card) and
   KV (`218.1 MB/card` @ 8k; `2,541.5 MB/card` @ 150k). True GDDR6 (288 GB/s) per-card traffic floors are **`10.92 ms`
   (`91.6 tok/s`) @ 8k** and **`18.98 ms` (`52.7 tok/s`) @ 150k**.
2. **W52 per-rank kernel breakdown (section 7.5):** Direct SQLite query on
   `/models/results/w52-decode.ZgWF6M/w46-8192-trace.sqlite` (`CUPTI_ACTIVITY_KIND_KERNEL`, 65 decode tokens × 2 ranks)
   shows W52's overlap-only attribution hid ~2 ms/tok of collectives in "Unresolved" and hid 5.61 ms/tok of fallback
   BF16 `cuBLAS gemvx` inside "Attention":
   - `cuBLAS internal::gemvx::kernel` + `cutlass_80_wmma` (non-`lm_head` BF16 linears): **`5.61 ms/tok/rank`**
     (`ll_gemm_sm120.py` gates `use_sm12x_bf16_ll_gemm` and `use_qkv_bmm` on CC 120 only, excluding SM89).
   - `humming` NVFP4/MXFP8 MoE: **`4.21 ms/tok/rank`**.
   - `ncclDevKernel_AllReduce_Sum_bf16_RING_LL` (`3.05 ms/tok/rank`; `2.99 ms` GPU 0, `3.56 ms` GPU 1 incl. AllGather) +
     `AllGather` (`0.23 ms/tok/rank`): **`3.28–3.79 ms/tok`** total collectives (2.5–2.9× higher than W52's `1.26 ms`).
   - `lm_head` BF16->FP32: **`1.69 ms/tok/rank`**; `_rel_attention_kernel` @ 8k: **`1.15 ms/tok/rank`**.
   - Inter-step GPU idle gaps from `--no-async-scheduling`: **`0.832 ms` mean** (67 gaps > 0.5 ms over 65 decode tokens).
3. **Asymmetric PCIe links (section "How to read this file"):** `nvidia-smi` inside `gpu-workbench` shows GPU 0
   (`0000:04:00.0`) runs at **PCIe Gen 3 x4** (~3.9 GB/s theoretical, B550 chipset `PHB`) while GPU 1 (`0000:2B:00.0`)
   runs at **PCIe Gen 4 x8** (~15.8 GB/s). Persistence mode is `Disabled` on both cards.
4. **Existing 1 Hz peak-power CSVs (sections 7.7, 10.2):** All 9 timed run directories contain
   `artifacts/telemetry/nvidia-smi.csv` (1 Hz), recording `p50` power `87.2–92.6 W`, `p95` `102.3–109.7 W`, **peak
   `110.9–114.3 W`**, and **`p50` GPU utilization `94–100%`** (`max 100%`). Single-stream decode saturates GDDR6
   bandwidth at ~90–114 W; higher power requires multi-stream batching or larger prefill chunks.
5. **Existing Phase A `vt03–vt05` logs (sections 3 E15, 10.2):** `/models/logs/exp-vt03-kv62-s64.txt` (OOM at 6.2 GB
   KV), `/models/logs/exp-vt04-kv56-s64.txt` (**`159.5 tok/s` @ 4k C=32**, **`93.9 tok/s` @ 8k C=32**, 0 errors), and
   `/models/logs/exp-vt05-tail-kv56.txt` (booted with `140,536` KV tokens) exist on disk inside `gpu-workbench`.
6. **`D59/1` non-exclusive compaction drop (sections 6 R7/S5):** On `!engUse`, `internal/telemetry/summary.go` dropped
   `D59/1`'s 3 compaction requests (`31,029` output tokens, `852 s` wall, lacking `responseId`), leaving `350` items vs
   `353` `relay_post_requests` and inflating `D59/1` decode rate to `92.3 tok/s` vs `84.8–87.8 tok/s` on exclusive runs
   `D59/2–5` (all-5 weighted `87.2 tok/s`). Fixed in `internal/telemetry/summary.go`.
7. **Unbenchmarked SM89 engines & latent TMA crash (sections 3 notes, 8):** `SGLang` was patched with
   `SGLANG_SM89_AS_SM90=1` at 14:03 UTC on 2026-11-28 (8 h *after* its last log at 06:01) and never run post-patch;
   `ninfer-all` SM89 tarball + `Inkling-2-Mini-UD-Q8_K_XL-ninfer-v3.ninfer` (with `dspark` and `dflash2`) were never
   extracted or run; `vllm/models/inkling2/nvidia/ops/linear.py:165` invokes Hopper TMA `_k_group_tma_kernel` whenever
   `tokens >= 2048` without an SM89 capability guard. Addressed in **RFC-0061**.
8. **Daily profile downgrade (section 4):** `~/.omp/profiles/inkling/agent/models.yml` set `defaultLevel: medium` (0.7
   vs native 0.9) and `maxTokens: 16384` (truncating long turns in `B/1`, `B/2`, `B/3`, `D59/3`). Fixed to `high` and
   `65536` on 2026-12-01.
