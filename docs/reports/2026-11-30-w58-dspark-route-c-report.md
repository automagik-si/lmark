# W58 RFC-0059 route C: it fits at `MAX_SEQS` 4, and the quality gate did not pass

Label for every result here: **NVFP4 + SM89 patches; RFC-0058 A failed under gate/3, coding 3/4; D cleared via
Patch 5 op-test + fixture-v2; DSpark new system row; greedy check failed (W56); rfc0059_route=C; MAX_SEQS=4**.

**Route C fits 262,144 at `MAX_SEQS` 4 with 378 MiB to spare, and gate/3 (a) passes on it. The 150,000-token
prefix-cache check did not pass: on route C the prefix cache never engaged, so there was no cached path to
compare.** The window stopped there by its own rule. Fixture-v2 did not run, no series is prepared, and the frozen
`serve-agent` launch is restored and verified.

The missing cache hit is not a fault of the check. With conv-tail on, the engine reuses a long prompt only when its
length is at most 1 token past a multiple of 64. Every other turn prefills from token 0: 150,000 tokens took 87 s
each time.

Branch `feat/dspark-route-c`: tooling at `023c0dd` (what both windows ran), an unused series helper at `01bbae2`,
this report on top. Worker runtime: Claude Fable 5.2. No agent run was timed.

## Decision for the lead

**Close RFC-0059 on this result, or ask the owner for one more attempt with a corrected conv-tail patch?**

- By the brief's rule the gate did not pass, so I stopped. The check's verdict is "inconclusive", not "fail": the
  three cold/cached pairs agree exactly, because all six requests ran cold.
- The row as specified would be slow in a way the series would only show as time. An agent turn at 150,000 tokens
  of context would spend 87 s on prefill before its first token, on almost every turn.
- The cause sits in patch 6 (conv-tail), not in DSpark and not in `MAX_SEQS`. See "Why the cache never engaged".
  A fix would be a few lines in the workbench patch, which is an owner decision and needs this gate again (about
  70 minutes of GPU).
- I recommend closing RFC-0059 as written and putting the patch 6 finding to the owner as a separate question.
  Everything else route C needed is measured and positive.

## Route values (zero GPU, committed at `01a65a7` before the probe window)

| Launch file | Unit variables changed from the frozen launch | KV pool | Pages needed at 262,144 |
|---|---|---|---|
| `dspark-fit-c-seqs4` | `SPEC=1`, `INKLING_CONV_TAIL=1`, `MAX_SEQS=4`, `KV_BYTES=5140000000` | 4,357 pages | 4,343 |
| `dspark-fit-c-seqs2` | the same with `MAX_SEQS=2` | 4,357 pages | 4,343 |
| `dspark-fit-c-seqs1` | the same with `MAX_SEQS=1` | 4,357 pages | 4,343 |

`MAX_LEN=262144`, BF16 KV, TP 2 + EP 2, the checkpoint, the six patches and the DSpark config (7 drafts,
probabilistic) are unchanged. Plan: largest `MAX_SEQS` first, stop at the first that fits.

## Probe window (12:52:04 to 12:57:28 UTC, go-ahead "W58 brief at 21b4786")

`MAX_SEQS` 4 fits, so 2 and 1 were skipped. All 12 checks passed. Evidence: `/models/results/d-fitc.Z5iWur`.

| Reading, `MAX_SEQS` 4 | Predicted | Measured (card 0 / card 1) |
|---|---|---|
| Startup KV line | 262,989 tokens, 1.00x | 262,989 tokens, 1.00x |
| Memory at ready | 15,452 MiB | 15,348 / 15,364 MiB |
| Peak over the whole launch | 15,656 MiB | 15,602 / 15,618 MiB |
| Peak during the 262,080-token request | | 15,590 / 15,606 MiB |
| Headroom below the usable card (15,999 / 15,996 MiB) | 343 MiB | 397 / 378 MiB |
| 262,080-token admission request | admitted | admitted, 32 tokens, 0 preemptions, 0 OOM lines |

- The peak came in 54 MiB under the prediction. The bar is 150 MiB of headroom per card.
- Unit environment and argv match the launch file: `--max-num-seqs 4`, `--kv-cache-memory-bytes 5140000000`, the
  DSpark speculative config. Effective config SHA-256 `0af8cff4...c121`.
- `INKLING_CONV_TAIL=1` is read from the unit and from the API server process. See "Deviations" for the workers.

## Acceptance and decode speed at 262,144 against W56 (8,448)

Five W56 short prompts, DSpark on, route C launch.

| Prompt | Tokens | Decode tokens/s | Accepted of drafted | Accepted per draft |
|---|---|---|---|---|
| intervals | 763 | 91.80 | 544 of 1,526 (35.65%) | 2.495 |
| csv | 1,024 | 101.38 | 762 of 1,848 (41.23%) | 2.886 |
| dependencies | 1,024 | 73.55 | 654 of 2,583 (25.32%) | 1.772 |
| splice | 1,024 | 82.90 | 701 of 2,261 (31.00%) | 2.170 |
| cents | 1,024 | 96.68 | 748 of 1,953 (38.30%) | 2.681 |
| All five | 4,859 | | 3,409 of 10,171 (33.52%) | 2.346 |

- W56 measured 33.2% and 2.33 per draft at 8,448. Acceptance is unchanged at 262,144.
- Decode speed against W56's DSpark run: median ratio 1.003 (range 1.000 to 1.048).
- Decode speed against W56 without the drafter: median ratio 1.558 (range 1.253 to 1.724).
- Four of five outputs are token-identical to W56's DSpark outputs. `intervals` differs from position 180.
- Acceptance by draft position: 72.7, 51.5, 37.6, 27.3, 20.9, 14.2 and 10.5%.

## Quality gate window (12:58:32 to 14:04:58 UTC, the same go-ahead)

Launch `dspark-fit-c-seqs4` as unit `lmark-dspark`, invocation `54763b4f...`, the same KV line and config SHA-256
as the probe. Evidence: `/models/results/d-dspark-fit-c-seqs4.cwPCTy`.

| Stage | Result |
|---|---|
| Launch and snapshot | booted; conv-tail layout proven (262,989 tokens; 225,056 without it) |
| Capacity proof | 262,080 tokens admitted, 0 preemptions, 0 OOM; peak 15,590 / 15,606 MiB |
| gate/3 (a) | **pass** at all three tau values, no verdict flip |
| Prefix-cache check, 150,000 tokens | **inconclusive: no request reported a cache hit** |
| Fixture-v2, NVFP4 slots with DSpark | not run (the window stops at the first stage that does not pass) |

### gate/3 (a), teacher-forced, against the frozen Q8 reference (tau 1e-6)

| Group | Positions | Top-1 agreement | Mean KL (nats) | Max KL | Q4 control mean KL |
|---|---|---|---|---|---|
| short | 256 | 256 (100%) | 0.00082 | 0.0179 | 0.00156 |
| 8k | 128 | 127 (99.2%) | 0.00160 | 0.0320 | 0.00148 |
| 150k | 128 | 127 (99.2%) | 0.00101 | 0.0155 | 0.00225 |

All four rules (top-1, relative, absolute, finite maximum) hold in every group. Conv-tail did not change the
target model's numerics on these prompts.

### Prefix-cache check

| Request | Prompt tokens | Cached tokens reported | Wall time |
|---|---|---|---|
| seed (P + 33 forced) | 150,033 | 0 | 87 s |
| shared-prefix, meant cached (P) | 150,000 | 0 | 87 s |
| repeat, meant cached (P + 33) | 150,033 | 0 | 87 s |
| shared-prefix, cold | 150,000 | 0 | 88 s |
| generate 96 tokens | 150,000 | 0 | 88 s |
| extension, cold (P + 96) | 150,096 | 0 | 87 s |
| extension, meant cached (P + 96) | 150,096 | 0 | 88 s |

- Top-1 agreed on 3 of 3 pairs and KL was 0.0 on each. That says nothing about the cached path: none existed.
- The check passes only if every cached request reports at least 100,000 cached tokens. None did.
- The same shows in gate/3's collection. Its two 150,000-token prompts took 24 min 48 s each, 17 full prefills
  apiece. The whole collection took 51 min 37 s. On the frozen launch (W38) the same eight prompts took 6 min 7 s.
- The 8,192-token prompts did get cache hits on route C (the engine's hit rate rose to 74% during them).

## Why the cache never engaged (read from the engine source, not tested by experiment)

- The engine's default `prefix_cache_retention_interval=0` keeps a cached conv-state tail only at a request's
  replay boundaries: the end of its prompt and the resend point just before it.
- Patch 6's `_ConvTailManager` takes allocation and that retention rule from the drafter's manager
  (`DFlashSlidingWindowManager`), and its hit rule from the plain sliding window.
- The two rules disagree. For a boundary `b`, retention keeps the blocks a drafter would read,
  `[b + 1 - reach, floor64(b))`. A hit at `floor64(b)` needs the conv window before the hit,
  `[floor64(b) - reach, floor64(b))`. Hits are 64-token aligned, conv blocks hold 8 tokens, the kernel is 4.
- They overlap only when `b mod 64` is 0 or 1. Then the hit search steps down in 64-token steps, finds nothing
  retained below, and returns 0.
- This matches every observation: 8,192 is a multiple of 64 and hit; 150,000, 150,033 and 150,096 are 48, 17
  and 16 past one and did not.
- The frozen launch uses the plain manager, whose retention keeps the window that ends on the boundary. It hits.
- A positive `--prefix-cache-retention-interval` would not help: the drafter's retention rule ignores it.

## Restore evidence

| Check | After the probe window | After the gate window |
|---|---|---|
| Frozen KV line | 277,692 tokens, 1.06x | 277,692 tokens, 1.06x |
| `serve-agent` invocation | `1aa011e3cf8d467b9127a838f875824c` | `40adaf1f832b43769058ade7293b8099` |
| Separate read-only snapshot | 12:58:16 UTC | 14:12:07 UTC |
| Effective config SHA-256 | `f3c768c1...aade` | `f3c768c1...aade` |
| Unit environment and argv | frozen (`MAX_SEQS=16`, `KV_BYTES=5600000000`) | the same |
| Card memory | 15,130 / 15,146 MiB | 15,130 / 15,146 MiB |
| Queue; `d-probe`, `lmark-dspark` | idle; inactive | idle; inactive |

- Patches at both snapshots: `44b45324`, `681e1565`, `3ba8086f`, `72f5c715`, `e680f4f8`, `2747daaf`.
- `max_model_len` 262,144 at both. Before the first window the invocation was `5a3e06f0...`.
- seat-235ed3 and seat-0e3257 read `done` at all 8 boundary checks of the probe window, all 9 of the gate window, and
  afterwards. No `lm-*` terminal was live at any check.
- The frozen engine has been restarted twice today by these windows, so its prefix cache is cold.

## Series: not prepared

Step 4 depended on a passing gate. There is no pinned worktree, no `series-d59.sh`, nothing staged for a series,
and so no start command. `series-b.sh` is untouched.

## Deviations and leftovers

- **Worker environment.** The brief asked to read `INKLING_CONV_TAIL` from the live worker's environment. That is
  not readable: vLLM renames its engine and worker processes, which zeroes their inherited environment block in
  `/proc` (1,228 to 1,233 zeroed bytes per worker). The tool now records what `/proc` shows, fails on any
  contradiction, and proves conv-tail from the startup KV layout, which the workers build: 262,989 tokens with
  it, 225,056 without, and the launch would not boot without it. The variable is read directly from the unit and
  from the API server process.
- **Headroom** is counted per card from what the card holds (15,999 and 15,996 MiB), as W57 corrected.
- **Unused helper at `01bbae2`.** I wrote `series_engine.py` (start, verify and restore a route launch as
  `serve-agent`) and a stage-only `series-d59` mode while the gate ran. It has run only against mocks. It is its
  own commit so it can be dropped.
- **Leftover on the workbench:** `/models/results/d-fitc.zQRISC`, staged from `01a65a7` and never used for a
  window. I do not delete. The gate also wrote `/models/logs/lmark-dspark.log`.
- Tests: 117 passed (100 subtests) in `tools/equivalence/tests`, zero GPU.

## Evidence (SHA-256)

Probe window, `/models/results/d-fitc.Z5iWur`:

| File | SHA-256 |
|---|---|
| `operator.log` | `5e2b36d9ff015e8358438e4bdf5c509ea44e2e1ca76afb5d1dd2ceb3f2ed7448` |
| `window-entry.json` | `8e2979d2f4a0978abc68c91c21edae2dbab82705d26f5e8b50acf5beaec09d85` |
| `c-seqs4.json` | `df818aae396b9993d33f5f01fb1abbe655b123261b3b00e9236b9375a9a636ac` |
| `c-seqs4-capacity.json` | `5ff8553b73aecbd9cba6971c05ec302061df9dbe965baf09afcf67f5606713b3` |
| `c-seqs4.serve.log` | `7e496847e07964d6e9f0744b6cef896555c6bc25a698b6e1a1d4a990be059972` |
| `frozen.json` | `1af306e2148abc71dd5476e74cd605ef8b80cea736e7885ca693f53af2212511` |
| `choice.json` | `857148533419d12a254128174c70949472c408609d0035d7238323057aed99f3` |
| `staged.json` | `9bd315d84a6566b8e9225de402b52f09b531b409de374134995c43aa68ce90b7` |

Gate window, `/models/results/d-dspark-fit-c-seqs4.cwPCTy`:

| File | SHA-256 |
|---|---|
| `operator.log` | `60f5d16c964f043d032326c4d7de867fd1c38ef828774f4a9cfe2a2adf42691a` |
| `window-entry.json` | `329e049fbdc8ec5f6a65346c9cd1978c68fc238337197346d572a202dd1f53b9` |
| `arm-launch.json` | `0137e19de74d12809f5bfb28212b8d75647799f9caf1e728f295e838a062a3ba` |
| `arm-snapshot.json` | `11158053610bd3ab01209d1042b1768f80badb466165396a49694f97ff614c13` |
| `capacity.json` | `cd675d00ec45ec034ebdff86dfed2d6919f3e88d7715a3b6a9da00706c2b99fa` |
| `gate3/numerical.json` | `04d9a011f3e8860edc67fd36158c220fbf922f2de106f118d180cd8573045c3c` |
| `gate3/candidate.json` | `e27ea2fb27e20e40d4d6a4551d588b099b272d730a5fa4f03191a04999c4bf3b` |
| `prefix-cache.json` | `708ea41616df46f5a5daa24ce8d23bcbcf0db8443ad4af7ce608e80668432b45` |
| `staged.json` (commit `023c0dd`) | `664ece3e8b954fab5a822167553b6c19694da2d142a2bd044c7dd84006966dd7` |
| `/models/logs/lmark-dspark.log` | `66463bf33344426cc0b6e8dec85e5bd2ae619b1799eb567f6d3b4e3deba97597` |
