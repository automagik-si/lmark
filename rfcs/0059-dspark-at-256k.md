# RFC-0059: DSpark at 262,144 tokens as a new system row

- **Status:** Accepted (2026-11-30)
- **Version:** lmark/0.2 "Fast and stable"
- **Prerequisites:** RFC-0006, RFC-0009, RFC-0010, RFC-0058
- **Owner decision:** 2026-11-30, "go" on the lead's proposal: open this RFC, probe route A and route B (including
  `INKLING_CONV_TAIL=1` in probes), pick the route that fits 262,144, re-gate it, then time it as a new system.

## Summary

RFC-0058 D found no timeable serving change at 262,144 tokens on two RTX 4060 Ti 16 GB cards. DSpark (the
checkpoint's own 7-token drafter) decodes 1.49x as fast at short context (W56) but does not reproduce the target's
greedy output and does not fit in VRAM at 262,144. This RFC makes it fit, checks its quality, and times task 1 on it
as a **new system row**, compared with series B as one system against another.

## Evidence it starts from

- W55 probe window: DSpark at 262,144 with the frozen `KV_BYTES=5600000000` is refused (needs about 670 more 1 MiB
  KV pages; maximum length 241,088). At 8,448 with the frozen `KV_BYTES` it runs out of VRAM at CUDA graph 26 of 35.
- W56 diagnostic (`MAX_LEN=8448 KV_BYTES=2000000000`): decode 1.49x (1.25 to 1.72), acceptance 33.2%, 2.33 accepted
  per draft; greedy output diverges on all five prompts (first at 97 to 313); DSpark adds about 1,036 MiB per card,
  so it would need about 16,425 of 16,380 MiB at the frozen `KV_BYTES`.
- The shortage is VRAM. CPU RAM does not help: KV offload boots but cannot raise one request's capacity (W55).

## Specification

### 1. Two memory routes, probed without timing

Both keep BF16 KV, TP 2 + EP 2, `MAX_LEN=262144`, the same checkpoint, patches and DSpark config
(`num_speculative_tokens` 7, `draft_sample_method` probabilistic). Each changes only what it names.

- **Route A, no patch change.** Lower `MAX_SEQS` (16 today) so fewer CUDA graphs and less activation memory are
  reserved, and raise `KV_BYTES` until 262,144 plus the draft group fits (about 6.0e9 by the W55 arithmetic). The
  probe tries the largest `MAX_SEQS` that fits, down to 1.
- **Route B, conv-tail.** `INKLING_CONV_TAIL=1` (the sixth pinned patch, already in the stack, off today): each of the
  six conv-state KV groups keeps 4 pages instead of 130, freeing about 756 pages per request. Lower `KV_BYTES` just
  enough that the card fits (about 5.2e9 by the arithmetic) while 262,144 plus the draft group still fits.

Each probe records: the startup KV line (tokens >= 262,144 and concurrency >= 1.00x), peak VRAM per card, argv and
unit environment, one full-length admission request (the pinned 262,080-token prompt, 32 output tokens, 0
preemptions, 0 OOM), and the five W56 short prompts for acceptance and decode speed against W56's numbers. A route
fits when all of that passes with at least 150 MiB VRAM headroom per card. **Choice:** route A if it fits (it changes
no kernel path), else route B; if neither fits, the RFC closes with that result.

### 2. Quality gate for the chosen route

DSpark's output is not the target's (W56), so the row is judged on quality, not identity:

- **gate/3 (a)** teacher-forced logits on the chosen launch against the frozen Q8 reference and Q4 control (bars
  unchanged). Route B must pass it; it is the check that conv-tail did not change the target model's numerics.
- **fixture-v2** (8 tasks x 5 seeds, sampled, the pre-registered NVFP4 bars: pass rate, loop and cap rates, adverse
  difference bounds against the frozen Q8 baseline) on the full chosen launch with DSpark on. Probabilistic draft
  sampling is meant to preserve the target's distribution; this is the measured check.
- Route B only: one long-context prefix-cache check, a second request sharing a 150,000-token prefix with the first,
  whose output on the cached path matches the uncached path to the same tolerance gate/3 uses.

A failed gate closes the route; the other route may then be probed and gated once.

### 3. Timed series

- New system file `systems/omp-19.2.1_inkling-2-mini_nvfp4-dspark_think-high.json` (or the name the registry
  derives), added as one commit on top of the pinned runner `e3f4499`; both commits and the runner binary's SHA-256
  are recorded.
- N >= 3 completed, app-gated think-high task-1 runs (target 5 attempts), one engine instance started for the series
  with a cold prefix cache, the same runner, harness, profile and jail as series B. Report median, MAD, min, max,
  output-token median and gate pass rate, next to series B (median 10,346.3 s, MAD 1,043.6 s).
- Labels: RFC-0058's mandatory D label sentence, plus "DSpark new system row; greedy check failed (W56)"; and the
  route (`rfc0059_route=A` or `B`).
- RFC-0010 stability for this row only if its median beats series B's by more than the larger MAD.

### 4. Guardrails (every window)

One GPU workload at a time; the owner's terminals seat-235ed3 and seat-0e3257 idle or done at entry; no live `lm-*` terminal from
another run; lmark launches run as their own unit inside gpu-workbench; at exit the owner's frozen `serve-agent`
launch is restored and verified (argv, six patch digests, config, 262,144, KV line). The owner's daily engine
configuration does not change under this RFC; adopting the DSpark row for daily use would be his separate decision.

## What ships it

The probe result for both routes, the chosen route's gate results, and either a timed series with its comparison to
series B or a recorded reason why DSpark cannot run at 262,144 on this hardware.

## Comparability note

A DSpark row is a different system from series B: its output differs from the target's greedy output, and route B
changes the KV layout. Times compare system against system, never as an RFC-0009 tuning verdict.

## Route probes (W57, 2026-11-30, window 12:34:05-12:38:28 UTC): neither A nor B fits

Every route launch passed the KV check (262,712 tokens on A at `MAX_SEQS` 4, 2 and 1 with `KV_BYTES=6.0e9`;
262,989 on B with conv-tail and `KV_BYTES=5.14e9`; all exactly as predicted) and every one ran out of card memory
during CUDA graph capture, before any request. The card holds 15,999 MiB, not 16,380 (the driver reserves 381 to
384 MiB); model load at 262,144 costs 82 to 123 MiB more than at 8,448; seven graphs cost 184 MiB. With DSpark a KV
page is 9/8 MiB and the drafter's group needs 34 pages. Short of booting: A 232 / 123 / 69 MiB, B 109 MiB. Engine
restored and verified (invocation `5a3e06f0...`). Report `docs/reports/2026-11-30-w57-dspark-fit-report.md`;
evidence `/models/results/d-fit.XGdf3j`.

## Clarification (lead, 2026-11-30): route C, and the series engine unit

**Route C = A and B together**, the two changes the owner approved, made at once: `SPEC=1 INKLING_CONV_TAIL=1
KV_BYTES=5140000000` with `MAX_SEQS` 4, then 2, then 1 (largest first; 8 is predicted under the 150 MiB bar). Each
route fixes half of the shortage: A drops most CUDA graphs but adds KV, B shrinks the KV pool but keeps all 67
graphs. W57's corrected arithmetic (`capacity.predict_memory` at `de03d26`) predicts 343, 452 and 506 MiB below the
15,999 MiB card with the 262,080-token request; that is arithmetic, not a reading. Route C replaces the closing rule
of section 1 for this one attempt: probe it with the section 1 readings; if it fits, it takes route B's quality gate
(gate/3 (a), the 150,000-token prefix-cache check, fixture-v2 with DSpark on); if it does not, RFC-0059 closes.
`MAX_SEQS` becomes part of the new system row's launch.

**Series engine unit.** The pinned runner `e3f4499` reads the engine's argv, KV line and config only from the unit
`serve-agent` and `/models/logs/serve-agent.log`. A DSpark series therefore starts its launch **as `serve-agent`**,
for the whole series on one instance, and the frozen launch is restored and verified at the end. During the series
the owner's terminals would be served by the DSpark launch; the lead tells the owner before it starts.

## Route C result (W58, 2026-11-30): fits at `MAX_SEQS` 4; gate stopped at the prefix-cache check

Probe window 12:52:04-12:57:28 UTC, gate window 12:58:32-14:04:58 UTC. Report
`docs/reports/2026-11-30-w58-dspark-route-c-report.md`; evidence `/models/results/d-fitc.Z5iWur` and
`/models/results/d-dspark-fit-c-seqs4.cwPCTy`.

- **Fit (section 1): pass at `MAX_SEQS` 4** (2 and 1 not needed). KV line 262,989 tokens at 1.00x, as predicted; the
  262,080-token request admitted (0 preemptions, 0 OOM); peak 15,602 / 15,618 MiB, headroom 397 / 378 MiB per card
  (bar 150). Acceptance at 262,144 is W56's (33.5%, 2.35 accepted per draft); decode 1.56x the non-speculative W56
  speed (1.25 to 1.72) on the five short prompts.
- **gate/3 (a): pass** in all three groups (short, 8k, 150k), all four rules, no verdict flip. Conv-tail did not change
  the target's numerics on these prompts.
- **Prefix-cache check: inconclusive, no cache hit at all.** All seven 150,000-token requests reported 0 cached tokens
  and took 87-88 s each; the 8,192-token prompts did hit. Fixture-v2 did not run; no series is prepared.
- **Cause (read from the engine source, not yet tested):** patch 6's `_ConvTailManager` takes its retention rule from
  the drafter's `DFlashSlidingWindowManager` and its hit rule from the plain sliding window. A long prompt can be
  reused only when its length is 0 or 1 past a multiple of 64; otherwise every agent turn prefills from token 0.
  The frozen launch (conv-tail off) is not affected.
- **Consequence:** route C as specified would make most agent turns re-prefill their whole context (87 s at 150,000
  tokens), so it cannot be timed as a faster system. Closing or amending is the owner's decision (asked 2026-11-30):
  amend = fix the conv-tail hit rule for the DSpark launch only, leaving the frozen engine's code and six patch
  digests byte-identical, then re-run the full gate (gate/3 (a), prefix-cache check, fixture-v2) before any series.

## Amendment (owner decision 2026-11-30, "pode corrigir"): conv-tail prefix-cache fix for the DSpark launch

The owner chose to fix the conv-tail prefix-cache rule and re-gate instead of closing. Route C stays as measured
(`SPEC=1 INKLING_CONV_TAIL=1 MAX_SEQS=4`, BF16 KV, 262,144); one change is added:

1. **The fix.** `_ConvTailManager` (patch 6) gets a retention rule and a hit rule that agree, so a cached prefix of
   any length is reused (to the 64-token hit granularity), as on the frozen launch. It first reproduces the miss in a
   zero-GPU test that drives the manager's own code for every residue of the prompt length mod 64, then passes it.
   Any extra KV pages it needs are computed; `KV_BYTES` may rise only as far as the 150 MiB headroom bar allows.
2. **Frozen engine untouched.** The fix loads only in the DSpark launch. The frozen `serve-agent` launch's code,
   the six patch files and their digests stay byte-identical; the fix has its own file and SHA-256, recorded with
   every probe, gate and series run.
3. **Full gate again** on the fixed launch, in this order, stopping at the first failure: the section 1 fit
   readings; gate/3 (a); the 150,000-token prefix-cache check (every cached request reports >= 100,000 cached tokens,
   output matches the cold path to gate/3's tolerance, and its wall time is recorded against the 87 s cold
   prefill); fixture-v2 NVFP4 slots with DSpark on, pre-registered bars against the frozen Q8 baseline.
4. **Series** as section 3, with the launch run as `serve-agent` (clarification above) and the fix's digest in
   every run's record. The owner's rule (2026-11-30): no loss of quality or speed; a row that loses either against
   series B is not adopted.

**Prefix-cache instrument revision (W59, lead-approved before its GPU window).** W59 replayed W58's seven-request plan
on the engine's own KV manager code (CPU) and found it cannot pass on any launch, frozen included: the first request
at a shared prefix that is not a prompt end gets no hit by design, and on a ~1.00x pool the cold request sent between
`generate` and `extension-cached` evicts the cache. Revised order: shared-prefix-cold, seed, repeat-cached,
junction-pin (unscored setup, expected 0), shared-prefix-cached, generate, extension-cached, extension-cold. Criteria
unchanged on the three scored cached requests. CPU replay: frozen and fixed 150,016 / 149,952 / 149,952 cached,
unfixed 0 / 0 / 0.

## Fixed route C result (W59, 2026-11-30): the full gate passes; series prepared

Windows 17:02:48-17:08:19 (stopped on the tool's own log-proof rule; logging fixed) and 17:08:50-17:42:11 UTC.
Report `docs/reports/2026-11-30-w59-conv-tail-fix-report.md`; evidence `/models/results/d-dspark-fit-c-fix-seqs4.AfLvBu`.

- **The fix**: `ConvTailBoundaryManager` keeps patch 6's tail-only allocation and also backs the conv block ending on
  each 64-token boundary; retention and hits are then the plain sliding-window rules. Overlay
  `lmark_conv_tail_fix.py` SHA-256 `2129100c...d33b`, loaded only by the DSpark unit (`PYTHONPATH` plugin); the frozen
  engine is byte-identical (frozen-proof before and after). The runner does not hash it, so every run carries the
  label `conv_tail_fix=<SHA-256>`.
- **Fit**: `KV_BYTES` 5,250,000,000 (+102 pages per request for the fix), KV line 262,438 tokens at 1.00x, the
  262,080-token request admitted, headroom 291 / 272 MiB per card. Acceptance and decode speed equal W58's (1.56x).
- **gate/3 (a)**: pass, all groups. **Prefix-cache check**: pass, every scored request exactly the pre-registered
  count (150,016 / 149,952 / 149,952), cached wall time 0.16-0.30 s against 87 s cold, cached vs cold mean KL 1.2e-10.
- **fixture-v2 with DSpark**: pass, 39 of 40 (Q8 40 of 40), 0 loops, 0 caps; all four pre-registered bars hold. The
  failure is `dependencies` seed 983034036 (complete answer, failing test).
- **Limit**: the pool holds 1.00x of a full request, so only one long context stays cached at a time.
- **Series**: pinned worktree `series-02-d59` (runner `e3f4499` + `7dfa8f37` adding only the system file), binary
  `cd2b369b...`, script `~/.local/share/lmark/lead/series-d59.sh` (`e968b362...`), dry run passed (worker and lead).

## Series D59 result (2026-11-30 19:10 to 2026-12-01 03:07 UTC): 1.92x faster than series B, 4 of 5 gated

Terminal `seat-8d2ca3` (`series-d59.sh 5`, started by the owner), runner `e3f4499` + `7dfa8f37`, fixed route C launch as
`serve-agent`, log `~/.local/share/lmark/lead/series-d59-20261130.log`, engine dir `/models/results/d-series-d59.DLwe2g`.
Runs `01-viewer/omp-19.2.1_inkling-2-mini_nvfp4-dspark_think-high/1..5`. Label as in the W59 section.

| Run | Wall time | End | App gate | Output tokens | Compactions | Decode tok/s |
|---|---|---|---|---|---|---|
| 1 (not exclusive: owner's seat-235ed3 worked ~1 min at 19:35Z) | 5,091.7 s | done | pass | 294,574 | 2 | 92.3 |
| 2 | 7,050.1 s | done | pass | 395,700 | 2 | 84.8 |
| 3 | 4,997.7 s | done | pass | 299,218 | 2 | 85.9 |
| 4 | 5,661.6 s | done | pass | 336,064 | 2 | 87.8 |
| 5 | 4,971.0 s | **blocked** | **fail** (egress 12) | 287,091 | 2 | 86.2 |

- **Completed and gated: 4 of 5. Median 5,376.6 s (1 h 29 min 37 s), MAD 332.0 s**, min 4,997.7, max 7,050.1,
  output-token median 317,641. Series B: median 10,346.3 s, MAD 1,043.6 s, 3 of 3. **1.92x faster**; the difference
  (4,969.7 s) is far above the larger MAD. Without the non-exclusive run 1: n=3, median 5,661.6 s, MAD 663.9 s.
- Decode speed (request telemetry, requests >= 64 output tokens, first token to end): 85-92 tok/s per run against
  B's 37 tok/s weighted; DSpark holds ~90 tok/s at 150k+ context where B falls to 33.
- **Run 5**: the app was built, then the agent tried `git commit`, found no git identity in the jail and called omp's
  `ask` tool for a name and email, so the runner ended it as blocked (waits for human input). Its app gate failed
  only on egress: each of the two builds made 6 denied connection attempts (2 unix, 4 non-loopback); every other
  check passed. Runs 1-4 had no egress.
- **RFC-0010 stability: not met.** The declared block of 5 is broken by run 5; runs 1-4 have CV 0.166 (bar 0.10) and
  worst-to-best 1.41 (bar 1.25); no soak ran. The spread follows how much the model writes (run 2: 395,700 tokens),
  not the engine (decode 85-92 tok/s on every run).
- Comparability: system against system (DSpark output differs from the target's greedy output; route C changes
  `MAX_SEQS` and the KV layout); not an RFC-0009 tuning verdict. Adopting it for daily use is the owner's decision.
