# W38 RFC-0058 A equivalence gate

The numerical gate failed all three logprob-error thresholds. Top-1 agreement passed in every group. Q8 passed 2/5 coding tasks and NVFP4 passed 3/5. The reference fixture did not qualify. The bootable SM89 reversions reproduced the failure exactly and patch attribution remains open. The original 262,144-token agent-serving configuration was restored and verified.

## Setup

Used the two SM89 GPUs on `inference-01` through `incus exec -T gpu-host-os:gpu-workbench --project arcak-svc`. The owner approved the window through the W38 brief at `7e14cef`. The build host checked Herdr's seat-235ed3 and seat-0e3257 with `hc get`, scanned for live lmark run terminals, and subscribed to owner-status events. The candidate used container loopback `http://127.0.0.1:8000/v1/completions`. The reference used a local subprocess pipe. The shared relay on 18000, the preview and game servers, and other instances were outside the operation.

NInfer 2026-11-28.3 (`4d26602349a95c9de2684219b85ae092c5c7a0f9`) provides raw prompt IDs and chat logprobs through different endpoints. Its raw endpoint rejects nonzero `logprobs` and `n_probs`. Its chat logprobs omit reasoning and EOS. Used the exact UD-Q8_K_XL GGUF named by the stored NInfer artifact's conversion record, verified by its published SHA-256. The conversion preserves target matrix values, including the BF16 expert rows represented losslessly as MXFP8 in the converted artifact. The two published parent revisions identify identical weight and tokenizer files. [Pinned NInfer serving contract](https://github.com/iamwavecut/ninfer-all/blob/4d26602349a95c9de2684219b85ae092c5c7a0f9/docs/serving.md) · [Conversion record](https://huggingface.co/WaveCut/Inkling-2-Mini-UD-Q8_K_XL-NInfer-v3) · [Q8 source](https://huggingface.co/unsloth/Inkling-2-Mini-GGUF/tree/8078d149) · [Candidate parent](https://huggingface.co/thinkingmachines/Inkling-2-Mini/tree/c9d028302cd0f035fdf8e7e91f089a4ce94d2195) · [Reference parent](https://huggingface.co/thinkingmachines/Inkling-2-Mini/tree/ed40e7da)

| Item | Recorded value |
| --- | --- |
| Candidate engine | vLLM 0.34.1rc1.dev230+g54b5e7fa6, Torch 2.14.0+cu132, Triton 3.8.0, ordered SM89 patch hashes in the manifest |
| Candidate model | Official Inkling-2-Mini NVFP4. Weight SHA-256 `65e60f51aa1284d4fb022584908c315270334d991828bb774af60584523539d1` |
| Reference engine | llama.cpp 1.1.0-dev, b12774, `171527522610996f5f0acf12334e185156ca8f44`. Single sequence with FP16 KV, a rolling sliding-window cache, a 64-token prefill chunk and a 151,552-token limit |
| Reference model | UD-Q8_K_XL GGUF at `8078d149`. Weight SHA-256 `2da51788d43a17e1f033bec420fa83ba9cb87ac1f0130dc9135a4d2ed2678b68` |
| Stored NInfer artifact | SHA-256 `fcde98ae9d2cebe3c167d6256784e4bd2f7b568d3ee54bd8c02315872a84bbaa` |
| Tokenizer | 200,058 entries compared ID by ID. EOS 200006. HF tokenizer SHA-256 `7f332727f9a3f093dd452a39cc978e6757627e5dad1b0673aa4e75174f236dd6` |
| Template and decoding | Inkling template SHA-256 `53a9035f3255945704b5857657cfb00c1165090c0641c4f782a0cbf268cc16dc`. Explicit assistant prefix, high effort rendered as 0.9, greedy with lowest-ID tie-break, seed 17 on vLLM, only EOS stops |
| Coding interpreter | CPython 3.12.3 inside a private chroot at UID/GID 65534 with no socket or process creation. Each task has a hashed test file. |

### Launches

Reference with a 36:64 layer-visit split across the two devices. The adapter binary digest and its linked library digests are in the manifest.

```bash
CUDA_VISIBLE_DEVICES=0,1 \
LD_LIBRARY_PATH=/models/engines/llama-mainline/llama-b12774:/models/engines/llama-mainline/cudart-llama-b12774-bin-ubuntu-cuda-13.5-x64 \
/models/results/w38-preflight.lhzNDQ/reference serve /models/results/w38-preflight.lhzNDQ/reference.gguf
```

Candidate and restored agent-serving unit with the original script and environment. The systemd unit preserves append-mode output to `/models/logs/serve-agent.log`.

```bash
MAX_LEN=262144 MAX_SEQS=16 KV_BYTES=5600000000 \
EXTRA='--no-async-scheduling --enable-auto-tool-choice --tool-call-parser inkling --enable-prompt-tokens-details' \
/models/run/vllm-nvfp4-tp2-ep2-sm89.sh
```

```bash
vllm serve /models/nvfp4 --served-model-name thinkingmachines/Inkling-2-Mini \
  --host 0.0.0.0 --port 8000 --tensor-parallel-size 2 --enable-expert-parallel \
  --reasoning-parser inkling --language-model-only --max-model-len 262144 \
  --max-num-seqs 16 --max-num-batched-tokens 1024 --gpu-memory-utilization 0.98 \
  --kv-cache-memory-bytes 5600000000 --no-async-scheduling --enable-auto-tool-choice \
  --tool-call-parser inkling --enable-prompt-tokens-details
```

## Engine windows

| UTC start | UTC end | Reference attempt | Outcome |
| --- | --- | --- | --- |
| 14:53:06 | 14:55:11 | Equal layer-visit split | Shared weights landed on one GPU and a 20,029.86 MiB model-buffer allocation failed. Original service verified after restart. |
| 14:56:07 | 14:58:26 | 30:70 layer-visit split | Both weight buffers fit. The full-size sliding-window KV allocation failed. Original service verified after restart. |
| 14:59:12 | 15:01:40 | 36:64 split with a rolling sliding-window cache | Weights and KV fit. At a 1,024-token batch, the relative-position attention graph requested a 30,298.35 MiB prefill buffer. Original service verified after restart. |
| 15:02:25 | 17:00:02 | 36:64 split, rolling sliding-window KV, 64-token prefill chunk | Q8 and NVFP4 completed. Q8 exited and restart began at 16:52:43. The original service was verified at 16:53:54 before serving the candidate requests. |
| 17:00:17 | 17:29:19 | Individual reverts and ordered prefixes | Eight isolated cases. The original service was verified at 17:29:19. |

At each comparison window entry, both owner terminals reported `done`, the lmark run-terminal scan was empty, and the service reported 0 running and 0 waiting requests. The reference and each isolated candidate exited before another GPU workload started.

### Final restore evidence

`serve-agent` was active with invocation `b14bd36db52443408ae4378de60a252e`. The final direct container loopback check returned HTTP 200 from `/health` and `thinkingmachines/Inkling-2-Mini` with `max_model_len=262144` from `/v1/models`. Both request queues were zero and the isolated units had exited. The main process argv, unit environment, launch-script digests, all six patch digests, and effective config SHA-256 `f3c768c15eae4624f294f377dcd75c9ceb9413a9d7b6c41249f4f8c7f347aade` matched baseline. The engine reported 277,692 KV tokens and 1.06× concurrency at 262,144 tokens.

The archived main window log has SHA-256 `262435a3204dcc0abf9d0c58aa5c8bfa317e40b6255d7cd17b3f36bc84a4d1e4`. The patch window log has SHA-256 `0d081103573fe9d706514e5627f48ced5673b06e24ff092814a4858d89d37278`.

## Pilot result

All eight prompts returned all 64 matched positions, for 512 positions and 2,560 pairs of log probabilities. The candidate received each frozen prompt plus preceding reference IDs and returned normalized raw logprobs for the five reference IDs at each position. The table displays rounded values. The gate applied the limits to the unrounded results.

| Group | Matching argmax | Top-1 ≥ 90% | Mean absolute error (nats) | Error ≤ 0.20 nats |
| --- | ---: | --- | ---: | --- |
| Short | 256/256 (100%) | Pass | 0.212380 | Fail |
| 8k | 127/128 (99.21875%) | Pass | 0.281228 | Fail |
| 150k | 127/128 (99.21875%) | Pass | 0.284844 | Fail |

The largest difference was 11.427536 nats on the tool-argument prompt at position 36, token ID 150167. The reference reported −19.516224 and the candidate reported −30.943760. The JSON retains both argmaxes, all five paired values per position, eight prompt totals and the 20 largest discrepancies.

| Coding task | Q8 reference | NVFP4 candidate |
| --- | --- | --- |
| Decimal cents | Cap reached at 2,048 tokens | Cap reached at 2,048 tokens |
| Half-open intervals | Pass, 940 tokens | Pass, 673 tokens |
| CSV row | Cap reached at 2,048 tokens | Cap reached at 2,048 tokens |
| Lexical dependency sort | Cap reached at 2,048 tokens | Pass, 1,685 tokens |
| Line splice | Pass, 972 tokens | Pass, 1,018 tokens |
| Total | 2/5 | 3/5 |

Every passing task exited 0 in the offline interpreter. The capped tasks did not reach EOS and had no test exit status. The tool exited 2 with an inconclusive fixture verdict because the reference failed to qualify. The complete numerical comparison independently failed the pilot's logprob bound in every group. RFC-0058 A did not pass.

### Diagnostic wall time

| Input | Q8 reference | NVFP4 |
| --- | ---: | ---: |
| 8,192 tokens | 59–60 s (137–139 input tok/s) | 8–9 s (910–1,024 input tok/s) |
| 150,000 tokens | 47m05s–47m14s (about 53 input tok/s) | 99–101 s (1,485–1,515 input tok/s) |

These rates divide input length by the logged request-group wall time including all 64 scored decisions. The NVFP4 side reused preceding reference prefixes across the serial teacher-forced requests. These figures are diagnostic wall rates. The run collected no isolated decode rate or timed task-1 result.

### Private evidence

Workbench directory `/models/results/w38-preflight.lhzNDQ/inkling-equivalence-1`.

| File | SHA-256 |
| --- | --- |
| `manifest.json` | `7f87b072411efbd053f5bd234ef67f689ab7c954ce740429135c6348763ae311` |
| `reference.json` | `1481a82dfbeb6b7c6308e27d5b38b6e524c32a2c3d2731c16a7412e7c1b586ed` |
| `candidate.json` | `7b088249b3defa439b39f02b230cef53917a118b182cc6e3e68a653c312583d6` |
| `result.json` | `dcaf6001a6c89e3422e706dc1b0e9c27f2974be6c889dbf3126e8a4b433cdc10` |

The manifest pins every prompt's rendered bytes and tokens, all five tests, the 200,058-entry vocabulary map and both builds. Preserve `reference-engine.log` and the adjacent private `operator/` logs alongside the JSON.

## SM89 patch isolation

The launch and Python package overlays were private to each case. The listener for these arms was container loopback on 18138. The frozen reference rows and token IDs were reused. Both owner terminals reported `done` at each restart check, and the runner found zero live lmark run terminals. Each bootable reversion completed all eight numerical prompts and five coding tasks.

| Case | Changed file or ordered prefix | Evidence |
| --- | --- | --- |
| Without 1 | `vllm/models/inkling2/quant_config.py` | Startup rejected SM89 because the original quantization capability minimum was 90. |
| Without 2 | `triton/language/extra/cuda/gdc.py` | PTX assembly rejected `griddepcontrol` and `.wait` on SM89 during warm-up. |
| Without 3 | `triton/backends/nvidia/compiler.py` | All 512 argmaxes, 2,560 logprobs and five coding token sequences matched the failing candidate exactly. |
| Without 4 | `vllm/models/inkling2/nvidia/vision.py` | All argmaxes, logprobs and coding token sequences matched exactly. |
| Without 5 | `vllm/models/inkling2/nvidia/ops/conv_mix.py` | Warm-up stopped at `conv_mix.cu:978` because the original CUDA kernel had no SM89 image. |
| Without 6 | `vllm/models/inkling/nvidia/sconv_swa_attn.py` (prefix 5) | All argmaxes, logprobs and coding token sequences matched exactly. |
| Prefix 4 | Patches 1 through 4 | The original convolution kernel lacked an SM89 image. |
| Prefix 3 | Patches 1 through 3 | The original convolution kernel lacked an SM89 image. |

Every bootable case reproduced the full candidate failure. The unbootable cases establish startup dependencies and supply no accuracy evidence. Patch attribution remains open. The results leave quantization and engine implementation differences as possible explanations. The private `patch-isolation/` tree includes the copied launches, ordered patch hashes and reversions, startup logs and results.

## Verification and delivery

- Pinned Go 1.26.9 with `GOTOOLCHAIN=local` and `nice -n 15`. The empty `gofmt -l .` check, `go build -o /tmp/lmark-w38-go-bin/ ./cmd/...`, `go vet ./...`, and `go test -count=1 ./...` all exited 0. The build emitted a nonfatal write warning for the read-only Go module stat cache.
- The C++ adapter compiled on the workbench with GCC 13.3.0 and `-Wall -Wextra -Werror`. Python source parsing, launch-script syntax and `git diff 7e14cef --check` exited 0.
- The offline interpreter passed isolation and accepted a passing control. It rejected a failing control and a solution that called `os._exit(0)` before the tests completed. The full scorer rehearsal returned the expected pass, differs and inconclusive codes, including an infinite error and a missing required logprob.
- Implementation through `d7f499c` on `feat/equivalence-gate`. Worker used Codex `gpt-6.2-sol`, high reasoning effort, fast tier.
