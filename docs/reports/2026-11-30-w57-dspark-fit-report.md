# W57 RFC-0059 route probes: neither route fits

Label for every result here: **NVFP4 + SM89 patches; RFC-0058 A failed under gate/3, coding 3/4; D cleared via
Patch 5 op-test + fixture-v2; DSpark new system row; greedy check failed (W56)**.

**Neither route fits. All four launches (route A at `MAX_SEQS` 4, 2 and 1, and route B) ran out of card memory
during startup, before any request.** By RFC-0059's own rule the RFC closes with that result, so no quality gate
ran and no series is prepared. The frozen `serve-agent` launch is restored and verified.

The KV page arithmetic was exact on all four startup lines. The memory arithmetic was wrong: it counted headroom
from the card's 16,380 MiB total, but the driver reserves 381 to 384 MiB of it. A card holds 15,999 MiB.

Branch `feat/dspark-fit`: tooling at `9a5258b` (what the window ran), correction at `de03d26`, this report on top.
Worker runtime: Claude Fable 5.2. No agent run was timed.

## Decision for the lead

**Close RFC-0059 with this result, or ask the owner to open a third route that combines both changes?**

- The two routes fail for the same reason and each fixes half of it. Route A removes most CUDA graphs but adds
  381 MiB of KV. Route B shrinks the KV pool by 439 MiB but keeps all 67 graphs (about 1,003 MiB).
- Together (`SPEC=1 INKLING_CONV_TAIL=1 KV_BYTES=5140000000` and `MAX_SEQS=4`) the arithmetic gives a peak of
  about 15,656 MiB with the 262,080-token request, 343 MiB below what the card holds. At `MAX_SEQS=2` it gives
  452 MiB, at 1 it gives 506 MiB, at 8 it gives 124 MiB (under the 150 MiB bar).
- That is arithmetic from this window's readings, not a probe. I did not launch it: RFC-0059 says each route
  changes only what it names, and the owner's go covers routes A and B.
- I recommend asking. One probe window of about six minutes would settle whether it fits, and the gate tooling
  for it is already built (it would run route B's gate, prefix-cache check included).

One more thing needs a ruling before any DSpark series: see "Series engine unit" below.

## Route values (zero GPU, committed at `9a5258b` before the window)

| Route | Unit variables changed | KV pool | Pages needed at 262,144 | Free pages |
|---|---|---|---|---|
| A | `SPEC=1`, `MAX_SEQS` 4, 2 or 1, `KV_BYTES=6000000000` | 5,086 pages | 5,075 | 11 |
| B | `SPEC=1`, `INKLING_CONV_TAIL=1`, `KV_BYTES=5140000000` | 4,357 pages | 4,343 | 14 |

How these follow from W55 and W56:

- **With DSpark a KV page is 9/8 MiB (1,179,648 bytes), not 1 MiB.** The drafter adds a ninth full-attention
  layer, so the engine pads every KV group from 8 to 9 layers (its log: "Add 6 / 5 / 7 padding layers"). W55 read
  the refusal as "670 more 1 MiB pages"; it is 34 more pages of a larger size.
- The drafter's own KV group needs 34 pages at this prefill chunk, whatever the length. So DSpark needs `pages(L) + 34`: 5,075 pages at
  262,144, which is 5.58 GiB, the figure in W55's refusal.
- This reproduces every DSpark startup line so far to the token: 12,888 (W56), 36,096 (W55) and the four below.
- **Route A.** The smallest budget that fits is 5,986,713,600 bytes. I used the RFC's 6.0e9, 13 MiB above it.
  `MAX_SEQS` 4, 2, 1 because 8 was predicted short under every assumption.
- **Route B.** With the drafter on, conv-tail keeps 8 pages per conv group, not the 4 it keeps without it (the
  tail grows by the 7 drafts and 7 lookahead slots; read from the patch source, confirmed by the startup line).
  The smallest budget that fits is 5,123,211,264 bytes; I used 5.14e9, 16 MiB above it.

Neither budget can be lowered enough to change the outcome: each is within 16 MiB of its minimum.

## Probe window

Window 12:34:05Z to 12:38:28Z on 2026-11-30, go-ahead from the W57 brief at `2bb9747`. Each probe ran as the
transient unit `d-probe` with its own log. Peak memory is `nvidia-smi memory.used` sampled every 500 ms.

| Probe | UTC | Startup KV line (predicted) | Where it died | Peak MiB (card 0 / 1) |
|---|---|---|---|---|
| A, `MAX_SEQS=4` | 12:34:07 to 12:35:13 | 262,712 tokens, 1.00x (262,712) | Piecewise CUDA graph 5 of 11: NCCL "Cuda failure 'out of memory'" | 15,986 / 15,994 |
| A, `MAX_SEQS=2` | 12:35:13 to 12:36:05 | 262,712 tokens, 1.00x (262,712) | Full graph 1 of 2, after all 7 piecewise: CUDA out of memory | 15,986 / 15,990 |
| A, `MAX_SEQS=1` | 12:36:06 to 12:36:52 | 262,712 tokens, 1.00x (262,712) | After all 7 graphs (0.18 GiB): a 2 MiB allocation with 3 MiB free on card 1 | 15,980 / 15,994 |
| B | 12:36:52 to 12:37:44 | 262,989 tokens, 1.00x (262,989) | Drafter graph 0 of 16, after 35 piecewise and 16 full: a 20 MiB allocation with 4 MiB free | 15,996 / 15,990 |
| Frozen launch | 12:37:45 to 12:38:28 | 277,692 tokens, 1.06x (277,692) | Boots; restored and verified, no request | 15,130 / 15,146 |

Readings behind the table:

- **Every route launch passed the KV check and failed on card memory.** The startup line met the bar on all four
  (at least 262,144 tokens and 1.00x). The engine's own message on the last two: "GPU has a total capacity of
  15.62 GiB ... this process has 15.60 GiB memory in use".
- **Argv and unit environment were exactly the declared launch on all four** (read from `/proc` while the API
  process was still up). The engine's non-default arguments show `max_model_len` 262144, the declared
  `kv_cache_memory_bytes` and `max_num_seqs`, and the DSpark config with 7 drafts, probabilistic.
- **Conv-tail was active on route B.** Its startup line is only possible with it: without conv-tail the same
  budget holds 4,357 pages against 5,075 needed and the launch would be refused. I did not read
  `INKLING_CONV_TAIL` from the worker's environment before it died.
- **No request was sent to any route launch**: no admission request, no short prompts. So this window has no
  acceptance or decode-speed reading at 262,144, and no peak-memory reading under a request.
- **Model load costs more at 262,144**: 9.41 to 9.42 GiB on route A and 9.45 GiB on route B, against 9.33 GiB at
  8,448 (W56). The memory arithmetic had not counted that.

### Predictions against readings

| Probe | Predicted before the window | Reading | Verdict |
|---|---|---|---|
| A, `MAX_SEQS=4` | Boots; headroom 90 to 304 MiB, fit uncertain | Does not boot | Wrong |
| A, `MAX_SEQS=2` | Boots; headroom 210 to 353 MiB, fits | Does not boot | Wrong |
| A, `MAX_SEQS=1` | Boots; headroom 270 to 367 MiB, fits | Does not boot | Wrong |
| B | Boots; headroom about 191 MiB, fits | Does not boot | Wrong |
| All four KV lines | 262,712 and 262,989 tokens | Equal, difference 0 | Exact |

Why the memory predictions were wrong, largest first:

1. **The ceiling.** I counted headroom from `memory.total` (16,380 MiB), as W56's "16,425 of 16,380 MiB" did.
   `nvidia-smi` reports 381 MiB reserved on card 0 and 384 on card 1, and used + free + reserved equals the
   total. Every out-of-memory failure so far stopped at 15,980 to 15,996 MiB, W55's included.
2. **Model load at 262,144**: 82 to 123 MiB more than at 8,448.
3. **Graph memory at small `MAX_SEQS`**: 184 MiB for 7 graphs, where I had assumed 7 to 105 MiB.

With those three corrected, the arithmetic says what the window showed (`capacity.predict_memory` at `de03d26`):

| Launch | Needed at startup | Card holds | Short of booting | Short of fitting (request + 150 MiB) |
|---|---|---|---|---|
| A, `MAX_SEQS=4` | 16,231 MiB | 15,999 MiB | 232 MiB | 586 MiB |
| A, `MAX_SEQS=2` | 16,122 MiB | 15,999 MiB | 123 MiB | 477 MiB |
| A, `MAX_SEQS=1` | 16,068 MiB | 15,999 MiB | 69 MiB | 423 MiB |
| B | 16,108 MiB | 15,999 MiB | 109 MiB | 463 MiB |

"Short of fitting" adds the 204 MiB the 262,080-token request cost on the frozen launch (W55). With DSpark that
cost is unmeasured, so those figures and the combined-route figures above are arithmetic, not readings.

## The choice

RFC-0059 section 1: route A if it fits, else route B; if neither fits, the RFC closes with that result.
`choice.json` records `route: null`: all four probes complete, none fits. Nothing else was tried.

## Quality gate and series

- **Quality gate (brief step 3): not run.** No route was chosen.
- **Series (brief step 4): not prepared.** The brief conditions it on a route passing. There is no new system
  file, no series worktree and no `series-d59.sh`. `series-b.sh` is untouched.

### Series engine unit (needs a ruling before any DSpark series)

The pinned runner `e3f4499` reads the engine's argv, KV line and config only from the unit named `serve-agent` and
from `/models/logs/serve-agent.log` (`internal/serving/serving.go`, constants, no override). The brief asks for the
series launch "as its own unit". Under any other unit name the runner would record an empty launch argv and the
*frozen* launch's stale KV and config lines for every run, silently. A series on the pinned runner therefore has
to start its engine as a transient unit named `serve-agent`. The route files in this branch declare the unit
`lmark-dspark`; they would need that one field changed first.

## Restore and guardrails

- `serve-agent` is restored and verified by the window tool at exit and again by a separate read-only snapshot at
  12:39Z: invocation `5a3e06f069e0470d85fb26ce04c181f6` (was `9bfc60d3...`), argv equal to the frozen argv, six
  patch digests equal (`44b45324, 681e1565, 3ba8086f, 72f5c715, e680f4f8, 2747daaf`), config
  `f3c768c15eae4624f294f377dcd75c9ceb9413a9d7b6c41249f4f8c7f347aade`, `max_model_len` 262144, KV line
  `277,692 tokens, Maximum concurrency for 262,144 tokens per request: 1.06x`, zero running and zero waiting
  requests, `d-probe` inactive. Startup memory 15,130 / 15,146 MiB.
- seat-235ed3 and seat-0e3257 read `done` at all 9 boundary checks and again afterwards; no live `lm-*` or `series-*` terminal;
  no GPU compute process before each launch. I typed into none of them and sent nothing to `inkling-relay`.
- Requests sent: `/v1/models`, `/health` and `/metrics` reads on the frozen launch. No completion request.

Evidence: `/models/results/d-fit.XGdf3j` in `gpu-workbench` (staged from `9a5258b`, 79 files).

| File | SHA-256 |
|---|---|
| `operator.log` | `943861156301b2d4d69e686d40b8107fe051ea66f333d02730593d80d2d3307f` |
| `window-entry.json` | `f1b3e922eea7597152a2b4eb3707b1437b1c846132cd352141ebc2c2ee20e6a9` |
| `a-seqs4.json` | `105113c0350da82e25b82cf32b925b07ce687843479bdf2ced27e673008be6d1` |
| `a-seqs2.json` | `4a521e78521219db9051966d2076875d8ea8f40a9a8a1dcfd43caf6adf80ef2a` |
| `a-seqs1.json` | `38948127ba6ba4640373290c29e735b50084bada95c42754ce3abb191b60075b` |
| `b.json` | `e919060f9c2e835618e69b7866dffa993aada9b76a79b45f00fbfe6ce6231953` |
| `frozen.json` | `51acb25ad6570a55f7403182d3d5585289383b273ea03a81846fc3ac64e253c7` |
| `choice.json` | `3ce22ce369d46abe80007deddde045e86d6d2d3ea4628aeec9203dbcd73a961a` |
| `a-seqs4.serve.log` | `42888a79274e45e464e2630330b31f20f11bdc630893267854dfd3c9422ede7a` |
| `a-seqs2.serve.log` | `6091bd1a56b3ebf319c285a0e34c146d52dbafbfa669bd5bd75612ed05e598f8` |
| `a-seqs1.serve.log` | `5b0cac8827458e1295f8b3c93df642b80c25d5be858affc3930bb2c8f4d330ab` |
| `b.serve.log` | `07015300e371bd177c65603c4520550b33ac98425ef6c6e6f1486f71880539a8` |

## Tooling

| Change | Where |
|---|---|
| Page arithmetic with the drafter and with conv-tail; memory arithmetic | `tools/equivalence/capacity.py` (`predict`, `predict_memory`) |
| Route launch files: one declared set of variables per route, own unit | `arms/dspark-fit-a-seqs{4,2,1}.json`, `arms/dspark-fit-b.json`, `arm_runtime.py` |
| Probe plan; `route` probe; largest-`MAX_SEQS`-first skip rule; the A-else-B choice | `arms/dspark-fit-window.json`, `probe.py`, `window-d.py fit` |
| Route B's 150,000-token prefix-cache check | `prefix_cache.py` |
| Route quality-gate window (capacity proof, gate/3 (a), prefix-cache check, fixture-v2) | `window-d.py <route launch>` |

`runtime.py`, `gate.py` and `window.py` are untouched (their gate/1 digests still match). Tests at `de03d26`: 102
in `tools/equivalence` and 21 in `fixture-v2` pass on the build host (1 existing skip). At `9a5258b` the 81 arm,
capacity, greedy, probe, window and prefix-cache tests also passed on the workbench's CPython 3.12; I did not
rerun them there after the correction. No Go code changed, so the Go gates were not run.

**Not exercised on the GPU:** everything after a failed boot. The route probe's admission request, short prompts
and headroom check, the prefix-cache check and the route gate window ran only against mocks.

## Deviations and leftovers

- **The saved records overstate headroom.** The tool at `9a5258b` counted headroom from `memory.total`, so the four
  route records and `choice.json` show `headroom: true` and about 390 MiB for launches that had 2 to 19 MiB left.
  Their `fits` is false regardless, because none booted, so the choice is unaffected. Fixed at `de03d26`.
- **`MAX_SEQS=8` was not probed.** The brief allows three values; 4 did not boot, so 8 cannot.
- **The exit did not resend the 262,080-token admission request** to the frozen launch (W55 proved it; the brief
  asks for restore and verification).
- **The plan file's prediction texts are the ones written before the window.** I left them and added a `result`
  line above them; `predict_memory` itself now carries the corrected numbers.
- Leftover in `/models/results`: `d-fit.XGdf3j` (the evidence). Nothing was deleted or moved.
  `/models/logs/lmark-dspark.log` was never created.
