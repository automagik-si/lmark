# RFC-0058 A equivalence gate

Run the gate in `gpu-host-os:gpu-workbench` in Incus project `arcak-svc`. The frozen fixture and all inference artifacts belong in a private directory under `/models/results/w38-preflight.*/inkling-equivalence-1`. The launcher on the build host uses Herdr's owner guards and Incus to enter the container.

## Prepare on the workbench

- Stage this directory, the headers from llama.cpp b12774 (commit `171527522610996f5f0acf12334e185156ca8f44`), and the exact GGUF conversion input from Unsloth revision `8078d149` as `reference.gguf`. Its SHA-256 is `2da51788d43a17e1f033bec420fa83ba9cb87ac1f0130dc9135a4d2ed2678b68`. Verify the digest before staging the final filename. [Q8 conversion record](https://huggingface.co/WaveCut/Inkling-2-Mini-UD-Q8_K_XL-NInfer-v3) · [GGUF source](https://huggingface.co/unsloth/Inkling-2-Mini-GGUF/tree/8078d149)
- From the new private workbench directory, run the commands below. The hash list records the checkpoint and launch files, the converted Q8 artifact, and the installed llama.cpp build. The CPU-only vocabulary probe compares every GGUF entry against the vLLM tokenizer and verifies EOS.
- Save the workbench directory path and manifest digest before opening the window.

```bash
umask 077
export PYTHONDONTWRITEBYTECODE=1
p=/models/engines/vllm/.venv/bin/python
nice -n 15 bash equivalence/build-reference.sh ./llama.cpp ./reference
nice -n 15 /usr/bin/python3.12 equivalence/offline.py install ./offline-root
./reference vocab ./reference.gguf > reference-vocab.txt 2> reference-vocab.log
nice -n 15 sha256sum /models/nvfp4/*.safetensors \
  /models/nvfp4/{tokenizer.json,tiktoken/tokenizer.model,chat_template.jinja,generation_config.json,special_tokens_map.json} \
  /models/run/{try-serve.sh,vllm-nvfp4-tp2-ep2-sm89.sh,env.sh} /models/ninfer/*/*.ninfer \
  /models/engines/llama-mainline/llama-b12774/{llama-server,libllama-server-impl.so,libllama.so.1,libggml-cuda.so} \
  > sha256.txt
nice -n 15 "$p" equivalence/runtime.py evidence --hashes sha256.txt \
  --reference-binary "$PWD/reference" --reference-weights "$PWD/reference.gguf" > builds.json
nice -n 15 "$p" equivalence/gate.py freeze inkling-equivalence-1 \
  --evidence builds.json --vocabulary reference-vocab.txt
```

## Collect and score

With the operator go-ahead recorded and both owner terminals idle, run from this checkout on the build host.

```bash
python3 -B tools/equivalence/window.py /models/results/w38-preflight.ID/inkling-equivalence-1
```

The reference serves raw logits through a private subprocess pipe. The candidate uses container loopback `127.0.0.1:8000/v1/completions`. The diagnostic path sends the frozen token IDs followed by the preceding reference IDs, and requests normalized logprobs for the five reference IDs. Each fixture gets its own candidate prefix-cache salt. The five coding prompts are independent greedy completions, tested in one pinned offline interpreter. The window tool starts the original agent-serving unit after the reference exits and verifies it again at the end.

`manifest.json` contains the rendered inputs, exact token IDs, hashes, engine evidence and scoring settings. `reference.json` and `candidate.json` preserve observations and partial progress. `result.json` contains both arms, per-prompt and per-group totals, the largest per-token discrepancies and the verdict. Recompute with `gate.py compare <artifact-dir>`. Its exit codes are 0 for pass, 1 for differs and 2 for inconclusive. A complete numerical comparison needs every matched position. A qualified fixture needs all five reference tasks to pass.

## Isolate a numerical difference

With the original run complete and the owner guards idle, stage `patch_case.py` alongside the container's gate scripts. A patch arm uses the frozen inputs and reference rows from the completed comparison. The runner checks each patch's original and patched digest, copies the launch into the private arm directory, and changes its listener to container loopback port 18138. The copied Python packages share unchanged files through hard links. Reverted files and CUDA/Triton caches are private to the arm.

```bash
python3 -B tools/equivalence/isolate.py /models/results/w38-preflight.ID/inkling-equivalence-1 \
  without-1 without-2 without-3 without-4 without-5 without-6
```

`without-N` reverts patch N, using the order recorded by the frozen manifest. `prefix-N` keeps patches 1 through N. `full` runs all patches through the same copied launch to check reapplication. Each arm keeps its launch digest, reverted file digests, engine log and available score evidence. A startup failure has no numerical verdict. Before entering this follow-up window, the launcher repeats the Herdr checks and verifies the active service queue.

## Run RFC-0058 gate/2

Create a mode-700 `inkling-equivalence-2` directory next to the frozen `inkling-equivalence-1` directory and stage this tool directory as `inkling-equivalence-2/equivalence`. Check the live argv, ordered patch digests and effective config against the frozen manifest before fetching the pinned control. The RFC names the model, revision, byte count and SHA-256.

In gpu-workbench, with the pinned file in the model store, build the protocol extension and run preflight.

```bash
root=/models/results/w38-preflight.lhzNDQ
source=$root/inkling-equivalence-1
output=$root/inkling-equivalence-2
control=/models/gguf/Inkling-2-Mini-UD-Q4_K_M.gguf
export PYTHONDONTWRITEBYTECODE=1
nice -n 15 bash "$output/equivalence/build-reference-gate2.sh" "$root" "$output/reference-gate2"
nice -n 15 /models/engines/vllm/.venv/bin/python "$output/equivalence/gate2_run.py" \
  preflight "$source" "$output" "$control"
```

Run `python3 -B tools/equivalence/window2.py <control-path>` from the build host with the owner go-ahead. The window teacher-forces the control on the gate/1 continuation, runs Q8 coding at 8,192 tokens, then restores and verifies the agent-serving unit. It submits NVFP4 coding only if Q8 qualified.

After the window ends, run `python3 -B "$output/equivalence/gate2.py" "$source" "$output"` inside gpu-workbench. The scorer uses nearest-rank p95 and writes `result.json` in the gate/2 directory. Exit codes 0, 1 and 2 mean pass, differs and inconclusive.

## Run an RFC-0058 D window

`runtime.py`, `gate.py` and `window.py` are pinned by the frozen gate/1 manifest, so they are never edited. The arm
delta lives in `arm_runtime.py`, which reuses `runtime.py` for the frozen launch.

| File | Role |
| --- | --- |
| `arms/<name>.json` | One declared arm: field, baseline, candidate, RFC-0009 class, the one unit variable that changes, and the argv delta the pinned launch script builds from it. `arm_runtime.py` refuses a file whose declared delta is not what the script builds. |
| `arms/probe-window.json` | The ordered probe window with the D plan's prediction for each launch. |
| `arms/dspark-diag-window.json` | The W56 DSpark short-context diagnostic: a non-speculative and a DSpark launch at 8,448 with `KV_BYTES=2000000000`, then the frozen launch restored and verified without a request. Not a D arm. |
| `arms/capacity-prompt.json` | Digests of the frozen 262,080-token admission prompt. The prompt itself is in the workbench at `/models/results/d-capacity-prompt/prompt.json`. |
| `arm_runtime.py` | `launch --arm`, `snapshot --arm` (capacity proof 1 and 2; fails unless argv differs from the frozen argv by exactly the declared field), `restore` (always the frozen launch), `ready`. |
| `capacity.py` | Capacity proof 3 and 4: one admission request and peak card memory. Also the page arithmetic of the D plan. `capacity.py freeze` renders the prompt (CPU only). |
| `probe.py` | One launch of a probe plan (`--plan`): startup KV line or refusal text, peak card memory, effective config, argv. A diagnostic launch also saves, per request, the token IDs, the engine's decode time from `/metrics` and the speculative-decoding counters, and compares itself token by token with the launch named in `compare_with`. |
| `dspark_greedy.py` | DSpark greedy token-ID match, with the baseline-reproduction precondition. |
| `gate3.py --arm-candidate --arm-snapshot` | Scores rows collected on an arm against the frozen reference and Q4 control. Formula and bars are unchanged. |
| `fixture-v2/run.py` | In a `<d-ARM.id>/fixture-v2` directory it accepts the arm's declared delta and scores against the frozen Q8 arm. |
| `window-d.py` | The guarded window on the build host. |

Every window needs the lead's go, starts from the verified frozen launch and ends by restoring and verifying it.
Nothing here times a run. Every D result carries the label "NVFP4 + SM89 patches; RFC-0058 A failed under gate/3,
coding 3/4; D cleared via Patch 5 op-test + fixture-v2".

```bash
# Probe window (D plan item 1 and lead ruling 1): seven boots, one DSpark diagnostic at 8,448, no timing.
R=$(python3 -B tools/equivalence/window-d.py stage probe)
python3 -B tools/equivalence/window-d.py probe "$R" --go-ahead <lead message>

# DSpark short-context diagnostic (W56): two launches at 8,448, five greedy prompts each, then restore.
R=$(python3 -B tools/equivalence/window-d.py stage diag)
python3 -B tools/equivalence/window-d.py diag "$R" --go-ahead <lead message>

# One arm: launch, capacity proof, gate/3 (a), fixture-v2, and for DSpark the greedy token-ID match.
R=$(python3 -B tools/equivalence/window-d.py stage prefill-chunk-1280)
python3 -B tools/equivalence/window-d.py prefill-chunk-1280 "$R" --go-ahead <lead message>
```

`stage` copies the committed tools into a new mode-700 directory `/models/results/d-<mode>.<id>` and refuses a dirty
`tools/equivalence`. `--dry-run` prints the stages and runs nothing. A probe that is refused at startup is a
reading and exits 0; its refusal text is in `<probe>.json` and the whole launch log in `<probe>.serve.log`.

## Run an RFC-0059 window (DSpark at 262,144)

RFC-0059 makes DSpark fit at 262,144 by one of two routes and judges it on quality, as a new system row. A route
launch is an arm file with `"rfc": "0059"`. It may change only the variables its route names, and it runs as its
own unit `lmark-dspark` (log `/models/logs/lmark-dspark.log`), never as `serve-agent`.

| File | Role |
| --- | --- |
| `arms/dspark-fit-a-seqs{4,2,1}.json` | Route A: `SPEC=1`, a lower `MAX_SEQS`, `KV_BYTES=6000000000`. |
| `arms/dspark-fit-b.json` | Route B: `SPEC=1`, `INKLING_CONV_TAIL=1`, `KV_BYTES=5140000000`. |
| `arms/dspark-fit-window.json` | The probe window: route A from the largest `MAX_SEQS` down, stopping at the first that fits, then route B, then the frozen launch restored. |
| `capacity.py` | `predict(..., dspark, conv_tail)` and `predict_memory` hold the arithmetic behind those values. With DSpark a KV page is 9/8 MiB. Headroom counts from what a card can hold (`memory.total` minus `memory.reserved`, 15,999 and 15,996 MiB), not from its 16,380 MiB total. |
| `probe.py --plan dspark-fit-window` | A `route` probe reads the KV line, argv and environment, the 262,080-token admission, the five W56 short prompts and peak card memory, and records `fits`. The frozen step writes `choice.json`: A if it fits, else B. |
| `prefix_cache.py` | Route B only: three cached requests on the frozen 150,000-token prompt, each scored against its cold twin with gate/3's six-bin KL. |

**Result, 2026-11-30 (W57): no route booted.** All four launches ran out of card memory during startup, so no
quality gate ran. `predict_memory` now carries what that window read. Report
`docs/reports/2026-11-30-w57-dspark-fit-report.md`.

**Route C (lead clarification, 2026-11-30): A and B together.** `arms/dspark-fit-c-seqs{4,2,1}.json` set
`SPEC=1`, `INKLING_CONV_TAIL=1`, `MAX_SEQS` and `KV_BYTES=5140000000`; `arms/dspark-route-c-window.json` probes them
largest `MAX_SEQS` first and stops at the first that fits (`choice.json`; if none fits, RFC-0059 closes). A route
probe reads `INKLING_CONV_TAIL` in the live API process and records what `/proc` shows of every live GPU worker
(`arm_runtime.worker_environment`). vLLM renames its workers, which zeroes the environment block they inherited,
so a worker's `/proc/<pid>/environ` no longer shows unit variables (on the frozen launch `KV_BYTES` is not visible
there either). The worker reading is therefore the KV line (`arm_runtime.conv_tail_layout`): the layout is built
from the workers' own layer specs, and at this byte budget the launch is refused without conv-tail (225,056
tokens). A worker that shows a different value, or a readable block without the variable, fails the probe and the
route snapshot. Route C takes route B's quality gate.

```bash
# Route C: probe, then the gate of the launch that fits (here MAX_SEQS 4), each in its own window.
R=$(python3 -B tools/equivalence/window-d.py stage fitc)
python3 -B tools/equivalence/window-d.py fitc "$R" --go-ahead <lead message>
R=$(python3 -B tools/equivalence/window-d.py stage dspark-fit-c-seqs4)
python3 -B tools/equivalence/window-d.py dspark-fit-c-seqs4 "$R" --go-ahead <lead message>
```

Route C with the conv-tail prefix-cache fix (RFC-0059 amendment) is the launch `dspark-fit-c-fix-seqs4`. Patch 6's
tail-only conv manager backs only each step's last blocks, so the block a prefix-cache hit needs (the one ending on
the 64-token hit boundary) exists only when a prompt ends 0 to 2 tokens past a boundary; any other prompt is never
reused. `overlay/conv-tail-fix/lmark_conv_tail_fix.py` keeps that one block per boundary and uses the plain
sliding-window hit and retention code. Nothing in the engine's site-packages changes: the launch tool copies the
overlay to `/models/overlays/lmark-conv-tail-fix.<first 16 hex of its SHA-256>` (never over an existing file) and
only this unit gets that directory on `PYTHONPATH`; vLLM loads it through the `vllm.general_plugins` entry point.
The fix costs 17 pages per conv group (4,445 pages per request instead of 4,343), so `KV_BYTES` is 5,250,000,000.
A launch is accepted only if the engine core and both workers log the fix with the declared SHA-256 and the KV
line is the fixed layout (262,438 tokens). `arm_runtime.py frozen-proof` shows the frozen launch cannot load it.

`conv_tail_sim.py` and `tests/test_conv_tail_fix.py` drive the engine's own KV managers and block pool on CPU;
they need the engine's Python, so on the build host those tests skip. `prefix-cache-replay.json` is the
prefix-cache plan replayed that way on the frozen, unfixed and fixed layouts, committed before the gate window.

```bash
# Fixed route C: one window. Fit readings first (as d-probe), then the gate on lmark-dspark, then restore.
R=$(python3 -B tools/equivalence/window-d.py stage dspark-fit-c-fix-seqs4)
python3 -B tools/equivalence/window-d.py dspark-fit-c-fix-seqs4 "$R" --go-ahead <lead message>
```

The DSpark series is started by `series-d59.sh` (installed as `~/.local/share/lmark/lead/series-d59.sh`; the copy
here is for review). It reaches the workbench only through `window-d.py series-entry`, `series-engine` and
`series-labels`, runs the fixed launch as the unit `serve-agent` for the whole series and restores the frozen
launch on any exit. `series-d59.sh 5 --dry-run` runs its offline checks and prints everything else.

```bash
# Probe both routes. No agent run is timed.
R=$(python3 -B tools/equivalence/window-d.py stage fit)
python3 -B tools/equivalence/window-d.py fit "$R" --go-ahead <lead message>

# Quality gate of the chosen route, in a second window: capacity proof, gate/3 (a), the prefix-cache check
# (route B), then fixture-v2 with DSpark on. There is no greedy check: W56 already recorded that it fails.
R=$(python3 -B tools/equivalence/window-d.py stage dspark-fit-b)
python3 -B tools/equivalence/window-d.py dspark-fit-b "$R" --go-ahead <lead message>
```

Run the tests from this directory with `python3 -B -m unittest tests.test_gate2 tests.test_gate3
tests.test_arm_runtime tests.test_capacity tests.test_dspark_greedy tests.test_probe tests.test_window_d
tests.test_prefix_cache tests.test_series_engine tests.test_conv_tail_fix`, and from `fixture-v2` with `PYTHONPATH=.. python3 -B -m unittest test_collection
test_confidence test_detector test_arm`.
