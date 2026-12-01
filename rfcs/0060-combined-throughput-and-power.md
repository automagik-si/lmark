# RFC-0060: Combined output speed and card power, and DSpark streams at 200,000 tokens

- **Status:** Accepted (2026-12-01, owner request)
- **Version:** lmark/0.2 diagnostic. No score, no system row and no daily-engine change follow from it alone.
- **Prerequisites:** RFC-0058, RFC-0059
- **Owner words (2026-12-01):** "to curioso pra tentar extrair mais... tentar chegar mais proximo dos 165w, e também
  testar pra ver o que muda, diminuindo o contexto pra 200k pra ganhar em mais streams de dspark e ver como isso afeta
  o total output speed."

## Summary

Measure how total output tokens per second and card power grow with simultaneous streams on three launches: the
frozen daily engine, DSpark route C at 262,144 tokens with 4 sequences, and DSpark at 200,000 tokens with the largest
`MAX_SEQS` that fits. Then, with those numbers in hand, try the levers that could bring the cards closer to their
165 W limit.

## Evidence it starts from

- **Single stream, real task-1 runs** (para-o-dono.md, 2026-11-30): series B (frozen engine) 55 tok/s below 32k
  context, 33 above 150k, weighted mean 37; DSpark (D59 run 1) 140 and 90, mean 92.
- **Combined, 2026-11-28 campaign** (`ops-notes/gpu-host-state-20261126.md`, vLLM with the same model and patches but
  `MAX_LEN` 8,448, KV 4.38 GiB per card, async scheduling on, no DSpark): total tok/s at 1/4/8/16/32 streams was
  51.3 / 95.2 / 118.8 / 148.8 / 146.8 at 4k context and 42.6 / 69.6 / 82.0 / 88.5 / 89.5 at 8k. Both were KV-bound
  (98-100%). In the llama.cpp runs of that campaign the cards drew 50 to 70 W of 165 W. On vLLM only whole-run
  averages exist: the timed task-1 runs (0.1, series B, D59 runs 2-5) average 171-184 W for both cards, 84-93 W per
  card (51-57% of 165 W), prefill, tool and idle time included (card energy / wall time; experiment ledger 7.7). No
  per-phase or multi-stream power reading exists, and nothing has been measured at 262,144 with more than two
  requests in flight.
- **Where one token's time goes** (W52, frozen engine, traced; its unprofiled controls read 18.19 / 27.07 ms): 18.99 ms
  at 8,192 and 27.51 ms at 150,000; TP and EP
  collectives about 1.3 ms; MoE 3.35 ms; sampling 1.9 ms; attention and other GPU work 7.4 / 16.1 ms; unresolved
  4.9 / 4.7 ms. One DSpark draft-and-verify step costs 38.1 ms against 17.0 ms for a plain step (W56).
- **Memory arithmetic** (`tools/equivalence/capacity.py`, predictions, not readings): at 262,144 DSpark route C needs
  `KV_BYTES` 5.25e9 and fits `MAX_SEQS` 4 (predicted headroom 244 MiB per card, measured 272/291 by W59); 6 would leave
  135 MiB, below the 150 MiB bar, and 16 would be 411 MiB short. At 200,000 the pool needs 3,474 pages of 9/8 MiB
  (`KV_BYTES` 4,098,097,152), which frees about 1,092 MiB per card: predicted headroom is 681 MiB at `MAX_SEQS` 16,
  899 at 12 and 1,118 at 8.

## Specification

### 1. Throughput and power matrix (one GPU window, or several split at restore boundaries)

Launches, each started as its own unit except the frozen engine:

| Arm | Launch | `MAX_LEN` | `MAX_SEQS` | `KV_BYTES` |
|---|---|---|---|---|
| F | frozen `serve-agent`, unchanged | 262,144 | 16 | 5.6e9 |
| C | DSpark route C with the W59 fix (`SPEC=1 INKLING_CONV_TAIL=1`, overlay `2129100c`) | 262,144 | 4 | 5.25e9 |
| C200 | as C | 200,000 | 16, else 12, else 8 (largest that boots with >= 150 MiB headroom per card and admits a 199,936-token request) | 4,098,097,152 or what `capacity.predict` says boots |

Everything else stays as in the frozen launch: BF16 KV, TP 2 + EP 2, the same checkpoint and six patch digests, the
same DSpark config (7 tokens, probabilistic draft sampling).

Workloads, identical for every arm:

- **Short:** realistic coding prompts of about 4,000 tokens (DSpark acceptance collapses on random text). Use the
  fixture-v2 or W56 prompts, one distinct prompt per stream, 1,024 output tokens, the sampling the D59 series used,
  a fresh `cache_salt` per request. Levels 1, 2, 4, 8 and 16 simultaneous streams, capped at the arm's `MAX_SEQS`
  (C stops at 4; it still runs 8 to show queueing). Three repeats per level.
- **Long:** about 95,000 tokens of context per stream at 1 and 2 streams (two fit every arm's pool), 1,024 output
  tokens. Three repeats.

Readings per level:

- Total output tok/s over the batch wall time (first request sent to last token), and steady-state decode tok/s while
  every stream is decoding.
- Per-stream decode tok/s, time to first token, DSpark acceptance (`vllm:spec_decode_*` counters before and after).
- Per card, sampled at least every 200 ms with `nvidia-smi`: power draw, power limit, SM and memory clocks, GPU
  utilization, temperature, throttle reasons. Report mean and p95 over the steady window.
- Engine log: preemptions, OOM, running and waiting counts, KV use.

Arm C200 also runs the RFC-0059 section 1 fit readings before the matrix (KV line, the full-length admission request,
peak VRAM). If no `MAX_SEQS` of 16, 12 or 8 fits, C200 reports that and stops.

### 2. Levers toward 165 W (only after the owner has seen section 1)

Each lever is one change from its parent arm, measured with the section 1 matrix, and gets its own short amendment
here before its window:

- Larger `MAX_SEQS` with CUDA graphs captured only up to a small batch (bigger batches run without graphs), to see if
  more DSpark streams fit at 262,144.
- `--max-num-batched-tokens` above 1,024; async scheduling with DSpark, if this vLLM build allows it.
- What limits the cards at the top level: power limit, clocks, or idle gaps (a short nsys trace at the best level,
  as W52 did).

Host changes stay out of scope: the P2P driver patch, other drivers or the gpu-unlock module would change gpu-host
outside gpu-workbench and need the owner and the orchestrator seat.

## What would change after it

Nothing by itself. If the owner wants a 200,000-token DSpark launch for daily use or as a timed system row, that launch
first passes RFC-0059's quality gate (gate/3 (a), the prefix-cache check, fixture-v2) and a check that omp's
compaction still behaves at the smaller window. A task-1 row at 200,000 is a new system, compared with series B and
D59 as one system against another.

## Rules for the windows

As W58 and W59: inside gpu-workbench only, one GPU workload at a time, only while the owner's terminals seat-235ed3 and seat-0e3257
are idle, never touching `inkling-relay` or any terminal other than the worker's own; the frozen `serve-agent` is
restored and verified at the end of every window (invocation, argv, six patch digests, config SHA `f3c768c1...`, KV
line 277,692 at 1.06x). No polling: `hc wait`, background commands with completion notices or the Monitor tool.

## Report

`docs/reports/<date>-w60-throughput-report.md`: the matrix per arm and level, power and clocks, the C200 fit readings,
restore evidence, and one owner-facing paragraph in Portuguese for `docs/reports/para-o-dono.md`.

## Section 1 Results (2026-12-01)

Recorded in `docs/reports/2026-12-01-w60-throughput-report.md` (workbench dir `/models/results/w60-20261201/`):
- **Arm C200 (`MAX_LEN=200000`, `MAX_SEQS=16`, `KV_BYTES=4.11e9`)** booted with `200,575` KV tokens (`1.00x`) and
  passed the `199,936`-token admission proof (`6/6` checks, peak VRAM `15,300 / 15,316 MiB`, headroom `699 / 680 MiB`).
- **Peak steady decode (short 4k, 16 streams):** Arm F `256.78 tok/s` (`173.52` batch) vs Arm C200 **`284.97 tok/s`**
  (**`183.46`** batch); at 8 streams Arm C queued behind `MAX_SEQS=4` (`128.38` batch, TTFT p95 `39.95 s`) while Arm
  C200 reached **`236.60 tok/s`** steady (`157.60` batch, +30% steady over F).
- **Long context (95k, 1 / 2 streams steady):** Arm F `41.30 / 56.67`, Arm C `73.13 / 106.41`, Arm C200 `71.02 / 98.78`.
- **Power & clocks (200 ms `nvidia-smi`):** zero thermal or power-cap throttling; cards stay at max boost
  (`2,775–2,790 / 2,744–2,760 MHz`, 92–100% util) drawing `82–94 W` steady decode and `101–105 W` peak during 95k
  prefill (`BATCH=1024`). Section 2 levers and alternative SM89 engines proceed under **RFC-0061**.
- **Restore verified:** invocation `d2c8f695...`, config SHA `f3c768c1...`, KV `277,692 @ 1.06x`, `untouched: true`.
