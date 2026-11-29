# W50 pre-D transcript audit and patch 5 operation test

**Gate 1 clears. Gate 2 remains unmeasured on model activations.** All 23 synthetic SM89 cases passed. The temporary capture engine stopped at renderer initialization before model load. The original agent-serving engine was restored and verified at 262,144 tokens. A new lead-authorized window is required to measure captured activations. D remains stopped.

The W50 brief is pinned at `02a2181`, with the RFC-0058 road to D specified at `38628b9`. Worker runtime from the Herdr launch record is Codex `gpt-6.2-sol`, high reasoning effort, fast tier.

The reference, test plan and tolerances below were committed at `f0a9fff` before the lead opened the GPU window.

## Gate 1 · Saved csv and cents transcripts

Positions are 1-based output token positions. The excerpts show the divergent token in bold and the decoded text around it.

| Task | First difference | Q8 token and context | NVFP4 token and context |
| --- | ---: | --- | --- |
| CSV | 189 | `196976` (`" ("`). Empty row: text == '' -> [''] **(**one empty field). What about row with only whitespace | `13` (`"."`). Empty row: text == '' -> ['']**.** Then a new line, “Parsing algorithm:”, followed by `i=0, n=`. |
| Cents | 155 | `150195` (`" import"`). Could use re? But maybe avoid **import**. Need integer arithmetic. | `190702` (`" imports"`). Could use re? But maybe avoid **imports**. Need integer arithmetic. |

| Task and arm | Tokens | Loop start | Period | Full cycles + partial | Result |
| --- | ---: | ---: | ---: | ---: | --- |
| CSV Q8 | 2,272 | — | — | — | Final-answer marker, EOS, parser success, pinned test exit 0 |
| CSV NVFP4 | 8,192 | 2,873 | 27 | 197 + 1 token | Repeats the case of a quoted row ending in a comma |
| Cents Q8 | 8,192 | 1,505 | 16 | 418 | Repeats a `ValueError` check for a space after `"+1.2 "` |
| Cents NVFP4 | 8,192 | 452 | 7 | 1,105 + 6 tokens | Repeats an “invalid” check for `"1.2 "` |

The offline check verified the frozen manifest, tokenizer, template and transcript hashes, re-rendered both high-effort prompts, and reproduced the stored completions from their token IDs. All IDs are valid in the pinned vocabulary. The rendered prompts end at the expected assistant boundary. For each capped output, the thinking marker opens the response, the exact token cycle continues to the cap, and there is no final-answer marker, EOS, parsed source, or test result. CSV Q8 transitions to a final answer, ends at EOS ID 200006 and reproduces the saved source under the pinned parser.

The Q8 adapter's coding mode samples greedily, stops at EOS or 8,192 and advances one absolute position per decoded token. Its pinned log recorded a 1,024-token sliding window with a 1,280-cell rolling KV cache, a 151,552-token context and 64-token prefill chunks. Both first divergences precede 1,024. NVFP4 cents starts repeating before 1,024, and Q8 CSV finished beyond both 1,024 and 1,280. W48's runner verified the returned prompt IDs against the frozen request and recorded `length` for both NVFP4 caps. This evidence shows thinking loops and no malformed tokens, template breaks, or cap, EOS or parser defect. The optional NVFP4 logit probe is omitted.

Private evidence root in gpu-workbench is `/models/results/w38-preflight.lhzNDQ`.

| Frozen artifact | SHA-256 |
| --- | --- |
| `inkling-equivalence-1/manifest.json` | `7f87b072411efbd053f5bd234ef67f689ab7c954ce740429135c6348763ae311` |
| `inkling-equivalence-2/q8-coding.json` | `3e5a9656efccaa404ef4c04e82933b27c6c5cdf762d524a54b056f9871caae4b` |
| `inkling-equivalence-2/q8-engine.log` | `bf1664a670cf5d1a99fd83309043aa5daa3b6dd5c3572856a832aefeadaa53fd` |
| `inkling-equivalence-2/reference-gate2` | `9bb9a19643ade8d96445411b22fa8193f44febe929658cffaa5836a812c2eb9c` |
| `inkling-equivalence-3/nvfp4-coding.json` | `ca9406d5d6a32ee475ffe57a8a9e160afd0878b50bc2f118bde142ebdf143b01` |

## Gate 2 · Pre-registration before the SM89 run

Patch 5 changes the dispatch in `conv_mix.py`. The original sends SM89 to the compiled CUDA op, which W38 showed has no SM89 image. The patched path runs the same pair of Triton kernels used by the original SM12x fallback, `short_conv` then `attn_res`. This test exercises the installed SM89 dispatch against a CPU PyTorch reference of those mathematical operations. The case scope is the local, non-sequence-parallel contract used on SM89.

The reference rounds weights and token inputs to the conv cache dtype, gathers four causal taps by absolute position, accumulates in FP32, adds the current input, scales by `1/sqrt(5)` and rounds the convolution output. The optional residual update sums in FP32 and rounds again. AttnRes applies source RMS normalization, softmax across residual sources and the optional output RMSNorm. The harness compares the mixed output, convolution output and state after every launch.

| Output | Absolute tolerance | Relative tolerance | Reason |
| --- | ---: | ---: | --- |
| BF16 convolution or normalized mixed output | `2^-9` | `2^-7` | One BF16 mantissa unit relative to scale, plus a small near-zero allowance for rounding and cancellation across the convolution, residual and mix. |
| FP32 mixed output with no output norm | `3e-5` | `3e-5` | FP32 reductions and operation order differ across Triton and PyTorch. This allows their rounding and softmax differences without granting a BF16 error allowance to an FP32 result. |
| Cache contents and prior-step taps | Exact bytes | Exact bytes | The cache stores the input cast to its dtype. Gather/store has no reduction error budget. |

Every element must be finite and meet `abs(actual − expected) <= atol + rtol * abs(expected)`. Every compared cache page must agree byte for byte, including untouched streams. The reported error metrics are maximum absolute error and maximum fraction of the elementwise budget. Any bound violation or cache inequality is a mismatch. Missing cases, a capture or launch failure, or an interrupted window leave the gate unmeasured.

The synthetic trajectory uses three prefill chunks of 320, 319 and 383 tokens and 18 successive single-token launches at zero-based positions 1,022 through 1,039. Physical page reuse starts at 1,032. It exercises residual/output aliasing and a packed cache with untouched columns. Separate cases cover two requests, padding, zero older taps, an explicit `last + conv_out` mix, FP32 output and a hand-calculated constant input. The captured path uses the unchanged installed model and dispatch under temporary eager TP2/EP2 settings, with a 320-token prefill and a second request of 1,022 prompt tokens split 512 + 510. The second request runs 18 decode forwards at positions 1,022 through 1,039. The capture observes attention-output and MLP-output streams on layer 1, pass 0, TP rank 0. The 1,024-token boundary belongs to the model's attention window. Patch 5 uses the four-tap convolution state maintained alongside it. Replay compares the 42 captured launches, including cached taps against the inputs captured at their earlier positions. The serving invocation is restored and verified before CPU replay.

| Installed operation source | SHA-256 |
| --- | --- |
| Patched `conv_mix.py` | `e680f4f89795aaf5390f31ea06bfc5887eb4b9f99de6d66a3b83638bb88fb1b0` |
| Original `conv_mix.py.orig` | `766940eb9c6fb4e5e1ba795f0bcbbe9666dc400a4287ff3e0995e4b5ef1a5cdb` |
| Triton `sconv.py` | `982ece524f9efde091793f3128376f4690a35347cf6d12a7daf89c3d1b70e3a4` |
| Triton `attn_res.py` | `39f8392a06c76980ebf7b1981894451ecf74501fa5b43791c1e46cf185589981` |

## Verification before the window

- The read-only CPU transcript audit exited 0 against the pinned artifacts with CUDA hidden and model downloads disabled.
- The CPU oracle checks passed for the rolling cache, hand-calculated case and rejection of a deliberately perturbed mix. A CPU-only capture simulation tested page compaction, prior-tap checks and all 42 replay records. GPU comparisons remain pending.
- All 17 existing Python gate tests passed. With Go 1.26.9, `GOTOOLCHAIN=local` and `nice -n 15`, `gofmt -l .` printed no paths and `go vet ./...` and `go test -count=1 ./...` each exited 0.
- No GPU work or service change was made during the audit and pre-registration.

## Guarded window and restoration

The lead authorized the window after W52 restored the engine, with W53 waiting. At entry both owner terminals showed `done`, the live lmark run-terminal scan was empty, both request queues were empty and all GPU compute PIDs belonged to `serve-agent`. The compute list was empty after stopping it, between the two test stages, and before restoration.

| UTC on 2026-11-29 | Event |
| --- | --- |
| 20:37:36 | Guarded window opened on serving invocation `0ce9d0f8f7b144618db1e977c35a0e99`. |
| 20:37:37–20:37:42 | Ran 23 synthetic SM89 cases against the pre-registered CPU reference. |
| 20:37:42–20:37:53 | Capture launch stopped at renderer initialization, before weights or workers loaded. Zero capture forwards ran. |
| 20:38:33 | Restoration verified and window closed. |

All 23 synthetic cases met the registered bounds, including the 18 consecutive decode launches crossing position 1,024 and physical page reuse at 1,032. Convolution outputs were exact and all compared cache pages matched byte for byte. Largest BF16 mixed-output error was `9.765625e-4` in `rolling/320-638`, with a maximum use of `25.75%` of the per-element budget in that case. Largest FP32 mixed-output error was `2.3841858e-7` in the two-request padding case. There was no observed patch 5 mismatch in the synthetic cases.

The capture harness set `skip_tokenizer_init=True` for token-ID prompts. The installed `InklingRenderer` calls `get_tokenizer()` in its constructor and refused to start without the tokenizer. The harness now uses the local tokenizer. With CUDA hidden and worker startup stubbed, the installed vLLM constructor reached the worker boundary with the correction and reproduced the original failure with the old flag. The real input processor also accepted both exact 320- and 1,022-token prompts, preserving every ID and the decode budgets of 1 and 19 generated tokens. The capture interruption leaves the gate unmeasured under its pre-registered rule.

Restoration returned invocation `e3882a24b8194d6ba6844aef9ad9523c`. Two guard snapshots and a separate post-window check verified loopback health, model identity, exact argv, unit environment, launch-file digests, all six ordered original and patched digests, effective config SHA-256 `f3c768c15eae4624f294f377dcd75c9ceb9413a9d7b6c41249f4f8c7f347aade`, and `max_model_len=262144`. The engine reported 277,692 KV tokens, 1.06× concurrency at 262,144 tokens, and zero running and waiting requests.

Private window artifacts are in `/models/results/w50-pre-d.EFVcLA` in gpu-workbench.

| Artifact | SHA-256 |
| --- | --- |
| `entry.json` | `f240d18ae415b2a55087f22179a1a11ab2ed409824a2d0a4a7e9e741d393e212` |
| `synthetic.json` | `2c8ada7bb240dac506b0e7575879bb6ecfb4f97c99fe658f0330d153e4af3f96` |
| `operator.log` | `3c37cce34cc4d3fb978050ba152a4b7badcfc0dc6a2931037402646e5367220e` |
| `post-window.json` | `78ffb582374799d236e08195d9bffe109200a7f4f6de9e8abe4ded1a40ba9faa` |
