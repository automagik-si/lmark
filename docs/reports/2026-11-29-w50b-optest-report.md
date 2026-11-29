# W50b patch 5 activation capture

**Pre-D gate 2 passes.** The installed SM89 `conv_mix` passed all 42 captured-activation comparisons against the pure-PyTorch reference. The 23 previously completed synthetic cases also passed. Gate 1 remains clear on the transcript evidence from W50. RFC-0058 still requires fixture-v2 to clear before D opens. The 262,144-token agent-serving engine was restored and independently verified.

The lead authorized one guarded window in `3a4ac6c`. The renderer startup fix was `e4ee76e`. The reference and error budgets are from `f0a9fff`. W50b ran as Codex `gpt-6.2-sol`, high reasoning effort, fast tier, as recorded in the Herdr pane launch argv.

## Patch 5 results

The capture ran the installed Inkling-2-Mini NVFP4 model in eager TP2/EP2 mode. It recorded the attention-output and MLP-output streams for layer 1, pass 0, TP rank 0. Both requests used IDs from the pinned gate/1 manifest. The first ran a 320-token prefill. The second prefilled 1,022 tokens in chunks of 512 and 510, then ran 18 successive single-token forwards at zero-based positions 1,022 through 1,039 across the 1,024-token attention boundary.

| Case | Matched launches | Largest mixed-output absolute error | Largest fraction of elementwise budget |
| --- | ---: | ---: | ---: |
| 320-token prefill | 2/2 | 0.015625 | 77.11% (`prefill-0000-0832`) |
| 512 + 510 chunked prefill | 4/4 | 0.015625 | 87.67% (`crossing-0000-0832`) |
| Single-token decode, positions 1,022–1,039 | 36/36 | 0.0001220703125 | 5.69% (`crossing-1031-0256`) |

Every convolution output had zero absolute error. All compared cache pages matched byte for byte, including untouched streams within those pages. Replay also verified that every cached tap used by the selected calls matched its earlier captured input row. The BF16 limit was `2^-9 + 2^-7 × abs(expected)`. The synthetic FP32 limit was `3e-5 + 3e-5 × abs(expected)`. Every output element met its bound. The prior report records the reasons for those limits and the 23/23 synthetic result, including physical page reuse from position 1,032. W50b verified the saved synthetic result's SHA-256 and used a capture-only option on the same guarded launcher. [W50 report](2026-11-29-w50-pre-d-audit-optest-report.md)

## Window and restoration

The window ran on 2026-11-29 in `gpu-workbench`. At entry, owner terminals `seat-235ed3` and `seat-0e3257` showed `done`, the live lmark run-terminal scan was empty, both request queues were zero, and all GPU compute processes belonged to `serve-agent`. The owner terminals still showed `done` at the post-capture guard boundary. The compute list was empty after the serving engine stopped and before it was restored.

| UTC | Event |
| --- | --- |
| 20:43:35 | Opened the authorized window on serving invocation `e3882a24b8194d6ba6844aef9ad9523c`. |
| 20:43:36–20:44:13 | Ran capture. The engine initialized with the pinned local tokenizer, saved 42 records, and its workers exited. |
| 20:44:52 | Verified the restored serving engine and closed the window. |
| 20:44:54 | CPU replay passed. The guarded launcher exited 0. |

Two in-window snapshots and a separate read-only post-window check verified loopback health and restored invocation `c9112012836d4cdfa9b7063e55f0ea23`. The model was `thinkingmachines/Inkling-2-Mini` with `max_model_len=262144`, 277,692 KV tokens, 1.06× concurrency at 262,144 tokens, and 0 running and 0 waiting requests. The exact argv, unit environment, launch digests, six ordered patched and original digests, and effective config digest `f3c768c15eae4624f294f377dcd75c9ceb9413a9d7b6c41249f4f8c7f347aade` all matched the entry and gate/1 baseline.

## Verification and private evidence

All 17 equivalence Python tests passed. With Go 1.26.9, `GOTOOLCHAIN=local` and `nice -n 15`, `gofmt -l .` emitted no paths, and `go vet ./...` and `go test -count=1 ./...` passed. `git diff --check` passed.

The new private evidence is in `/models/results/w50-pre-d.TDPkTP` in `gpu-workbench`. `sha256sum --strict --check` verified all 42 activation files against the digest list. The prior synthetic artifact was read from `/models/results/w50-pre-d.EFVcLA`.

| Artifact | SHA-256 |
| --- | --- |
| `entry.json` | `e7c45b206f029768c98e92035a4dd73076251d9f6b167b21bdf409bff41850ee` |
| `captured.json` | `a8702d723998d47d7a550ce53b489dae0831d3eaf7bf5e98f6d577755aa140f4` |
| `captures.sha256` | `9f80ed968f7ba8fdfda849a9b2e6900bf012e296711d192ecca264a425d29521` |
| `post-window.json` | `b6ffabe977daf7889c53e1abb114242d2fb34a2ee9afe4b2b156d9f94d7fdb59` |
| `operator.log` | `9c8524cd6befb45f4363603d15f951f44db64b268cc1e0ab7ec42bbc308f9dd9` |
| `conv_mix_capture.py` | `87e2ff208d797d922c9f7b00da4cf527f61d08c75226c5205d7c1aab2c7a842c` |
| `conv_mix_reference.py` | `c02ffb8ba1c0c0c4df52f4e301680d36c4ac0c3eb0b98a9228b7e3a403ce910c` |
| W50 `synthetic.json` | `2c8ada7bb240dac506b0e7575879bb6ecfb4f97c99fe658f0330d153e4af3f96` |
