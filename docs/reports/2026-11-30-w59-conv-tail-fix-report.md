# W59 conv-tail prefix-cache fix: the full gate passes, and the series is prepared

Label for every result here: **NVFP4 + SM89 patches; RFC-0058 A failed under gate/3, coding 3/4; D cleared via
Patch 5 op-test + fixture-v2; DSpark new system row; greedy check failed (W56); rfc0059_route=C; MAX_SEQS=4;
conv_tail_fix=2129100c370562971ca4f37794e14de15fe875c83cdf575c497069b27e84d33b**.

**The fixed route C launch passes every gate stage: it fits 262,144 with 272 MiB to spare, gate/3 (a) passes, the
150,000-token prefix cache engages (cached requests take 0.16 to 0.30 s instead of 87 s) and fixture-v2 passes
with DSpark on (39 of 40 against Q8's 40 of 40, inside the pre-registered bars).** The frozen engine is
byte-identical and restored. The series is prepared and not started.

Branch `feat/conv-tail-fix`. The gate ran on tools at `e358be1`; the series entry points are at `4480245`.
Worker runtime: Claude Fable 5.2. No agent run was timed.

## For the lead

- **Start command** (after merging this branch into main):
  `~/.local/share/lmark/lead/series-d59.sh 5`
  Before the merge, the same with `LMARK_TOOLS_REPO=~/lmark/.claude/worktrees/feat-conv-tail-fix`
  in front. Tell the owner first: his terminals are served by the DSpark launch for the whole series.
- **Two windows, not one.** Window 1 stopped at the fit readings on a proof rule of my own tool, not on a
  reading. See "Window 1". I corrected a log call in the fix (new digest), re-ran the CPU tests and ran the whole
  gate in window 2. Every gate stage ran on the final digest.
- **`MAX_SEQS=4` travels as the run label `max_seqs=4`.** The pinned runner's schema accepts only lowercase label
  keys (`^[a-z0-9_.-]+$`); `MAX_SEQS=4` would fail record validation.
- **Fixture-v2 is a pass with one failed slot** (`dependencies`, seed 983034036: the generated function fails
  its test). Q8 passed that slot. The bars allow it; I am naming it so it is not read as 40 of 40.
- **The prefix cache on this launch is one request deep.** The pool holds 1.00x of a full request (4,450 pages).
  Two different 150,000-token contexts cannot both stay cached; the frozen launch (5,340 pages) has more room.
  That is route C's pool, not the fix.

## The miss, reproduced

`tools/equivalence/conv_tail_sim.py` builds the 13 KV groups of the DSpark launch from the engine's own manager
classes and its real block pool (bookkeeping only, CPU, no GPU memory) and drives requests the way the scheduler
does: lookup, 1,024-token prefill chunks, DSpark decode steps, free. `tests/test_conv_tail_fix.py` runs it inside
gpu-workbench with the engine's Python (19 tests, about 200 s, zero GPU; on the build host 18 of them skip).

On patch 6's `_ConvTailManager`, for a cached prompt of length `b`:

| Next request | Hits when `b mod 64` is | Cached tokens otherwise |
|---|---|---|
| the prompt extended (next turn) | 0, 1 or 2 | 0 |
| the same prompt resent | 1 or 2 | 0 |

- The brief expected residues 0 and 1. The code gives 0 to 2: the conv kernel reads 3 positions back, so a prompt
  ending 2 past a boundary still has the needed block in its tail.
- Same result at 8,192 and at 149,952. W58's three lengths (150,000, 150,033, 150,096: residues 48, 17, 16) all
  miss. The replay of W58's seven requests on patch 6 reports 0 cached tokens on every one, as W58 read on the GPU.
- **The cause is one step deeper than W58's diagnosis.** W58 read it as retention and hit rules that disagree.
  They do, but new rules alone could not fix it. A hit at boundary `H` needs the conv block that ends at `H`, and
  for any residue above 2 the tail-only allocation never backed that block at all. The test shows it: block
  18,743 of a 150,000-token prompt is never backed on patch 6.

## The fix

`tools/equivalence/overlay/conv-tail-fix/lmark_conv_tail_fix.py`, SHA-256
`2129100c370562971ca4f37794e14de15fe875c83cdf575c497069b27e84d33b`.

`ConvTailBoundaryManager` keeps patch 6's tail-only allocation and adds one rule: the conv block that ends on each
64-token boundary is backed too. Retention and hits are then the plain `SlidingWindowManager` functions, the same
function objects the frozen launch runs for these groups. On the same test:

- Every residue 0 to 63 hits exactly like the frozen layout, at 8,192 and 150,000-scale lengths: the next turn
  gets `floor64(b)`, a resend gets `floor64(b - 1)`.
- It also holds with hash lookahead 1, without the drafter, with lookahead 8, with retention intervals none, 1,024
  and 64, after a decoded turn, at a shared-prefix junction and under random chunk sizes.
- It still frees what the tail-only manager must free. No backed block stays wholly below the next step's reach,
  the blocks held never exceed the admission bound, the managers' predicted block count equals what they take at
  every step, nothing leaks, and every conv read finds the state computed for that position.

## Loaded only by the DSpark launch

My choice: an **overlay directory on `PYTHONPATH`, loaded through vLLM's `vllm.general_plugins` entry point**.

- The launch tool copies the three overlay files to `/models/overlays/lmark-conv-tail-fix.2129100c37056297`
  (named after the digest, never over an existing file; the digests are re-read at every snapshot). Nothing under
  the engine's site-packages is written.
- Only the DSpark unit gets `PYTHONPATH` set to that directory. vLLM then calls the fix's `install()` in the API
  server, the engine core and both workers. The pinned launch script is unchanged.
- `install()` does not import model code. The fixed manager derives from the engine's `DFlashSlidingWindowManager`,
  and patch 6's manager is swapped at the one call where a worker asks for its layer config.
- It fails closed. It refuses to install without `INKLING_CONV_TAIL=1`, refuses any `sconv_swa_attn.py` whose
  SHA-256 is not patch 6's `2747daaf…`, and refuses a hit alignment that is not a multiple of 64.
- vLLM swallows a plugin's load error, so loading is never assumed. A launch is accepted only if the engine core
  and both workers log the fix with the declared SHA-256 **and** the KV line is the fixed layout (262,438 tokens;
  patch 6 unfixed reads 268,602 at the same budget).

A seventh patch file would have edited the frozen engine's tree. A second venv would have needed a second copy of
everything, kept identical, with 18 GB free on `/models`.

## The frozen engine is byte-identical

`arm_runtime.py frozen-proof`, run against the live frozen launch before window 1 and after window 2's restore:

| Check | Before (invocation `40adaf1f…`) | After (invocation `51e272f4…`) |
|---|---|---|
| Six patch digests | `44b45324` `681e1565` `3ba8086f` `72f5c715` `e680f4f8` `2747daaf` | the same six |
| `PATCHES.md` SHA-256 | `40e15549…8d41` | the same |
| `PYTHONPATH` on the unit or in the process | absent | absent |
| Fix lines in the launch log | 0 | 0 |
| `lmark_conv_tail_fix` importable in the frozen environment | no | no |
| `vllm.general_plugins` entry points | the engine's two LoRA resolvers | the same |
| Patch 6's manager as the frozen environment imports it | `_ConvTailManager(DFlashSlidingWindowManager)`, its own hit rule, DFlash retention, the engine's `layer_config` | the same |

No file under `/models/engines/vllm` or `/models/run` is newer than the start of window 1 (0 found). The series
tool repeats this proof at its restore and fails the restore if it does not hold.

## Extra pages and `KV_BYTES`

`capacity.py` (`conv_tail_fix`, tested): one prefill chunk spans 131 conv blocks, so 17 boundary blocks per conv
group on top of the 8 tail blocks. Admission bound per conv group: frozen 130, patch 6 8, fixed 25. The engine's
own bounds give the same numbers.

| Layout (with drafter) | Pages per 262,144 request |
|---|---|
| frozen conv groups | 5,075 |
| patch 6, unfixed (W58 route C) | 4,343 |
| fixed | 4,445 (+102) |

- W58's pool at `KV_BYTES` 5,140,000,000 is 4,357 pages, so the fixed launch no longer fits at 1.00x. The least
  that does is 5,243,535,360 bytes.
- I set **`KV_BYTES` 5,250,000,000**: 4,450 pages, 5 spare, KV line 262,438 tokens, 1.00x.
- `capacity.predict_memory` gave peak 15,761 MiB and headroom 238 MiB on card 0 (bar: 150), 105 MiB less than
  W58's route C prediction. Measured headroom is 291 and 272 MiB.

## How the pinned runner records patches

`internal/serving/serving.go` at `e3f4499` reads `/models/engines/vllm/PATCHES.md`, takes the `.py` paths it
lists and hashes each inside the venv into `serving.patches`. The fix is not in `PATCHES.md` (which must not
change) and not in the venv, so **the runner does not pick it up**. Every series run carries it as the run label
`conv_tail_fix=<SHA-256>`. The runner's patch list keeps showing the six unchanged digests, which is right for the
engine tree.

## The prefix-cache check could not pass in W58's order, on any launch

Replaying W58's seven requests on the CPU driver with each launch's real pool size:

| Request (W58's order) | Frozen (5,340 pages) | Patch 6 unfixed (4,357) | Fixed (4,450) |
|---|---|---|---|
| shared-prefix, meant cached | 0 | 0 | 0 |
| repeat, meant cached | 149,952 | 0 | 149,952 |
| extension, meant cached | 0 | 0 | 0 |

Two reasons, both engine behaviour and neither a fault of a launch:

1. The first request to reach the 150,000-token point inside a longer cached prompt gets 0 by design. The engine
   keeps a sliding-window tail only at a prompt's end and at a junction a second request has already pinned. That
   request only pins it.
2. The cold twin ran between `generate` and the cached extension. On a pool of about one full request, its
   150,000 tokens evict the turn the next request was meant to extend.

The lead approved a reordered plan with unchanged criteria (hc message "plan ok"): shared-prefix-cold, seed,
repeat-cached, junction-pin (unscored setup, expected 0), shared-prefix-cached, generate, extension-cached,
extension-cold. Its CPU replay on the three layouts was committed before the window in
`tools/equivalence/prefix-cache-replay.json` (`306b912`): frozen and fixed 150,016 / 149,952 / 149,952 on the
three scored requests and 0 on every cold one; patch 6 unfixed 0 everywhere.

## Window 1 (17:02:48 to 17:08:19 UTC): stopped on my tool's proof rule

Tools `306b912`, fix digest `f62185f5…3e57`, evidence `/models/results/d-dspark-fit-c-fix-seqs4.tzHBFl`.

- The launch tool required the line "conv-state layers use ConvTailBoundaryManager" from both workers. vLLM's
  `info_once` logs on the first rank only by default, so worker 1 was silent. The check `conv_tail_fix` read
  false and the window closed by its own rule.
- All 12 other checks passed, with the same numbers as window 2: KV line 262,438, the 262,080-token request
  admitted, headroom 291 and 272 MiB.
- The frozen launch was restored and verified (invocation `a2deccf3…`).
- Correction at `e358be1`: the two log calls pass `scope="process"`. Logging only; the manager code is the same.
  That changed the file's digest to `2129100c…d33b`. The 19 engine-side tests were re-run on it and pass.

## Window 2 (17:08:50 to 17:42:11 UTC): the full gate

Go-ahead "W59 brief at 14942a0; lead hc plan ok". Tools `e358be1`. Evidence
`/models/results/d-dspark-fit-c-fix-seqs4.AfLvBu`. Fit readings as unit `d-probe`, then the gate as unit
`lmark-dspark` (invocation `3e909835…`), effective config SHA-256 `0af8cff4…c121` (the same as W58's route C).

| Stage | Result |
|---|---|
| Fit readings (RFC-0059 section 1) | **fits**, all 13 checks |
| Launch and snapshot | booted; fix proven in the log (engine core and both workers) and in the KV line |
| Capacity proof | 262,080 tokens admitted, 0 preemptions, 0 OOM lines; peak 15,696 / 15,712 MiB |
| gate/3 (a) | **pass** at all three tau values, no verdict flip |
| Prefix-cache check, 150,000 tokens | **pass**; the cached path engaged |
| Fixture-v2, NVFP4 slots with DSpark | **pass**; 39 of 40 |
| Restore | frozen `serve-agent` restored and verified |

### Fit readings against W58

| Reading, `MAX_SEQS` 4 | W58 route C (measured) | Fixed, predicted | Fixed, measured (card 0 / card 1) |
|---|---|---|---|
| `KV_BYTES` | 5,140,000,000 | 5,250,000,000 | 5,250,000,000 |
| Startup KV line | 262,989 tokens, 1.00x | 262,438 tokens, 1.00x | 262,438 tokens, 1.00x |
| Memory at ready | 15,348 / 15,364 MiB | 15,557 MiB | 15,454 / 15,470 MiB |
| Peak over the whole launch | 15,602 / 15,618 MiB | 15,761 MiB | 15,708 / 15,724 MiB |
| Peak during the 262,080-token request | 15,590 / 15,606 MiB | | 15,696 / 15,712 MiB |
| Headroom below the usable card | 397 / 378 MiB | 238 MiB | 291 / 272 MiB |
| 262,080-token request | admitted | admitted | admitted, 0 preemptions, 0 OOM lines |

- The fix costs 106 MiB per card, as predicted (105). The peak came in 53 MiB under the prediction, as W58's did
  (54). The bar is 150 MiB.
- Five W56 prompts: 4,859 tokens, 3,409 of 10,171 drafted tokens accepted (33.52%), 2.346 per draft. Identical to
  W58's counts. Decode speed against W56's DSpark run: median ratio 1.003 (1.003 to 1.048); against W56 without
  the drafter: 1.558 (1.256 to 1.724).

### gate/3 (a), teacher-forced, against the frozen Q8 reference (tau 1e-6)

| Group | Positions | Top-1 agreement | Mean KL (nats) | Max KL | Q4 control mean KL |
|---|---|---|---|---|---|
| short | 256 | 256 (100%) | 0.00082 | 0.0179 | 0.00156 |
| 8k | 128 | 127 (99.2%) | 0.00160 | 0.0320 | 0.00148 |
| 150k | 128 | 127 (99.2%) | 0.00115 | 0.0363 | 0.00225 |

- All rules hold in every group. The short and 8k rows equal W58's. The 150k row differs slightly from W58's
  (mean 0.00101, max 0.0155): those positions now run on the cached path.
- The collection took 5 min 22 s. On W58's route C the same eight prompts took 51 min 37 s, because each
  150,000-token prompt was prefilled 17 times. On the frozen launch (W38) they took 6 min 7 s.

### Prefix-cache check

| Request | Prompt tokens | Cached tokens | Pre-registered | Wall time |
|---|---|---|---|---|
| shared-prefix, cold | 150,000 | 0 | 0 | 86.96 s |
| seed | 150,033 | 0 | 0 | 87.11 s |
| **repeat, cached** | 150,033 | **150,016** | 150,016 | **0.16 s** |
| junction-pin (setup) | 150,033 | 0 | 0 | 87.13 s |
| **shared-prefix, cached** | 150,000 | **149,952** | 149,952 | **0.26 s** |
| generate 96 tokens | 150,000 | 0 | 0 | 88.29 s |
| **extension, cached** | 150,096 | **149,952** | 149,952 | **0.30 s** |
| extension, cold | 150,096 | 0 | 0 | 87.05 s |

- Every request reports exactly the pre-registered number. The three cached requests are each at least 100,000.
- Cached against cold outputs: top-1 agrees on 3 of 3, mean KL 1.2e-10 nats, max 3.4e-10 (ceiling 0.1).
- Against the 87 s cold prefill, the cached requests take 0.16 to 0.30 s.

### Fixture-v2 (8 tasks x 5 seeds, sampled, DSpark on, 17:29:57 to 17:41:23 UTC)

| Arm | Passed | Loops | Caps | Pass rate (95% interval) |
|---|---|---|---|---|
| Q8 (frozen baseline, W53) | 40 of 40 | 0 | 0 | 1.000 (0.912 to 1.000) |
| NVFP4 with DSpark, fixed route C | 39 of 40 | 0 | 0 | 0.975 (0.847 to 1.000) |

- All four pre-registered NVFP4 bars hold: pass rate, loop-or-cap rate, pass-rate difference (1 adverse slot, upper
  bound 0.170) and loop-or-cap difference (0 adverse, upper bound 0.104).
- The one failure is `dependencies`, seed 983034036: 2,676 tokens, a complete answer whose function fails the
  task's test. The other four `dependencies` seeds pass.

## Restore evidence

- Window 2 exit: `serve-agent verified 51e272f4a15244e5b2d88087b6b95dc5 262144`. Frozen argv, unit environment
  (`MAX_SEQS=16`, `KV_BYTES=5600000000`), the six patch digests, the three launch-file digests, effective config
  SHA-256 `f3c768c1…aade`, KV line `277,692 tokens … 1.06x`, queue 0 running and 0 waiting.
- `lmark-dspark` and `d-probe` are inactive. The frozen-proof after the restore reads untouched (table above).
- Guards: seat-235ed3 and seat-0e3257 read `done` at all 3 boundary checks of window 1 and all 15 of window 2. No `lm-*`
  terminal was live. I did not touch `inkling-relay`, the owner's preview or `w39-calibration-matrix`.

## The prepared series (not started)

- **Pinned worktree** `~/lmark/.claude/worktrees/series-02-D59`, local branch
  `series-02-d59`: runner `e3f44992275e4eb5d85a352744e014e3a42a5660` plus one commit
  `7dfa8f372c29b374b61888fa4fbf996cbcae7dfb` that adds only
  `systems/omp-19.2.1_inkling-2-mini_nvfp4-dspark_think-high.json` (the think-high system file with a new id and
  description). Its tracked and ignored files otherwise equal `series-02-B`.
- **Runner binary** `bin/lmark`, built there with the project's build line (Go 1.26.9, `CGO_ENABLED=0`, offline):
  SHA-256 `cd2b369bbff444a4784b7acc65daec4f6557eb81b0571a501236f9ec32c318ed`. It differs from series B's binary
  because the commit differs.
- **Script** `~/.local/share/lmark/lead/series-d59.sh`, SHA-256 `e968b362…227b`; a copy is in
  `tools/equivalence/series-d59.sh`. `series-b.sh` is untouched. In order it:
  1. checks offline that the fix file, the worktree commit and its parent, the one-file diff and the binary are
     the ones named here;
  2. stages the tools, runs the W38 entry checks (owner terminals, no live lmark run) and verifies the frozen
     launch idle as the baseline;
  3. starts `dspark-fit-c-fix-seqs4` **as the unit `serve-agent`**, once, with a cold prefix cache;
  4. for each of N attempts (default 5): verifies invocation, argv, config, KV line and the fix's digest, runs
     `bin/lmark go --task 01-viewer --system omp-19.2.1_inkling-2-mini_nvfp4-dspark_think-high --app-gate` with
     the labels below, and verifies again;
  5. on any exit, restores the frozen launch, verifies it against the entry baseline and repeats the frozen-proof.
- **Labels on every run:** `nice=10`, `series=0.2-D59`, `rfc0058_d=<the D sentence>`,
  `rfc0059=DSpark new system row; greedy check failed (W56)`, `rfc0059_route=C`, `max_seqs=4`,
  `conv_tail_fix=2129100c…d33b`, `build_host_shared=<none or w39-calibration-matrix>`.
- **Dry run, offline:** `series-d59.sh 5 --dry-run` passes the offline checks and prints all 5 runs with their
  verifications and the restore. Against a tree without the fix it stops before anything else.

## Deviations and limits

- **Two windows** instead of one, as described. Both closed with a verified restore.
- **A busy queue no longer stops the series at a run boundary.** W58's unused `series_engine.py verify` failed on
  a busy queue. During the series the owner's terminals use this launch, and the runner already waits for them,
  so the queue is now recorded and only a changed invocation, argv, config, KV line or fix digest stops it.
- **The series path has run only as a dry run and against mocks.** `series_engine.py` has not yet started a launch
  as `serve-agent`, and the runner has not yet loaded the new system file (it needs valid JSON whose `id` equals
  the file name; both hold).
- **The fit readings and the gate use two launches** (`d-probe`, then `lmark-dspark`), so the 262,080-token
  request ran twice in window 2. Both passed with the same peak.
- Tests: 150 on the build host (18 skipped there), 19 engine-side on CPU in the workbench, 21 in `fixture-v2`.

## Leftovers on the workbench (nothing deleted)

- `/models/overlays/lmark-conv-tail-fix.2129100c37056297` (the fix the series uses) and
  `/models/overlays/lmark-conv-tail-fix.f62185f56aa5fdbe` (window 1's digest, unused now). The engine wrote a
  `__pycache__` in each.
- Both window directories, seven `/tmp/w59-zero-gpu.*` CPU test stagings, `/models/logs/lmark-dspark.log`.
- On the build host: `~/.local/share/lmark/lead/series-d59-dry-run.log`.

## Evidence (SHA-256)

Window 2, `/models/results/d-dspark-fit-c-fix-seqs4.AfLvBu`, staged from `e358be1`:

| File | SHA-256 |
|---|---|
| `window-entry.json` | `fc8d6cd9b0e5b6696c9e842a2883ae82d37b473f1273a97053a848b9e40a2146` |
| `c-fix-seqs4.json` (fit readings) | `d0284de208acf1e73b5ed16170f5e903d15ad1d4dba19a245d1a2d3ed9c685bf` |
| `c-fix-seqs4-capacity.json` | `55665af9064e85e7a3a87cb39a6ebb85e8c18893340620d8de16121b234b348d` |
| `arm-launch.json` | `9afd5c1ab34969ab938874624db98d3ef8d4f6af20b39899f3292d395924820c` |
| `arm-snapshot.json` | `882eb251447ba5a8554f23b0c2f4adc335081d9c5a8fc0c3149bca4628e65c58` |
| `capacity.json` | `847dea194f491c2cc21fd55fdfe40aaf5b6724bbe7c3b501a813bffd1b03b08e` |
| `gate3/candidate.json` | `4e15ced1c1bb96874a94d607377553c9fac18120ca45455cdc5781b18d6b1c3b` |
| `gate3/numerical.json` | `c5efef87afc2cf65bfaf6e5b161eceb64623efe050ba487f5df05c8568f1b65c` |
| `prefix-cache.json` | `6364c99dbcd49b56bd9161b6ff0970e35caa37f7b4a6b98ed838c295335b6811` |
| `fixture-v2/nvfp4.json` | `4ae7c5b6f93aa91582e3da8ea0c18d4992420c057c3eec410f0b7269e8439c5c` |
| `fixture-v2/result.json` | `ecd9c0f359a8388a88db07e664cfd858eafe5fa7678541b2bac14548bd8ed19a` |
| `frozen-proof-after.json` | `ce0c390e501e81a94add5063aaecdffb192491f8836b97ee611d41f201b031ae` |

Window 1, `/models/results/d-dspark-fit-c-fix-seqs4.tzHBFl`, staged from `306b912`:

| File | SHA-256 |
|---|---|
| `window-entry.json` | `906ac4e999cd962acb050b927a2f75e90706834561d31a58b4f644bd3885c0aa` |
| `c-fix-seqs4.json` | `0fab5b7c781e2898d713862802829408365a234eee8193408f4fab1f34de26d0` |
| `c-fix-seqs4-capacity.json` | `8386351c432e9ec52a1acbcabce59199674b66da54e3a84b77f1bf6b1c3254f1` |

Overlay files: `lmark_conv_tail_fix.py` `2129100c…d33b`, `entry_points.txt` `aa6403b8…36a8`, `METADATA`
`3f7bd8d3…399b`. Launch file `arms/dspark-fit-c-fix-seqs4.json` `c65289f4…89a3`.
