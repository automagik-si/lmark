# W52 provisional RFC-0058 C decode profile

The single authorized window captured both contexts and restored the original serving engine.
Both lengths yielded 64 matched decode intervals. The bracketing controls averaged **18.19 ms/token
at 8,192 prompt tokens** and **27.07 ms/token at 150,000**. Longer relative attention accounts for
most of the difference. Both ranks replayed **97 logical BF16 all-reduces per token**, including
48 attention reductions and 48 expert-output combines. Critical-path attribution is partial.

All observations and measurements in this report are **provisional**. RFC-0058 A failed under gate/3
and D remains stopped.

## Window and restoration

| UTC | Provisional observation |
| --- | --- |
| 20:28:32 | Owner terminals seat-235ed3 and seat-0e3257 reported `done`, no lmark run terminal was live, and both engine queues were empty. The W52 brief at `95491f9` authorized the window. |
| 20:28:33 | The GPU compute-process list was empty after stopping `serve-agent`. The diagnostic launched via the original serving script with a private Python overlay. |
| 20:29:23–20:29:37 | Diagnostic health, model identity, argv, effective config, KV capacity and queue checks passed. The 8,192-token warm-up and all three measured requests completed. |
| 20:29:37–20:31:17 | The 150,000-token warm-up and all three measured requests completed. |
| 20:31:21 | The diagnostic unit had exited and the GPU compute-process list was empty. Both owner terminals still reported `done` and no lmark run terminal was live. Restoration began. |
| 20:32:02–20:32:03 | The engine was healthy and the wrapper verified restoration and a fresh readback. |

Invocation `9cebb337f516465b975f08f099ce250b` was replaced by `0ce9d0f8f7b144618db1e977c35a0e99`.
The serving model `thinkingmachines/Inkling-2-Mini`, original argv, transient unit environment,
launch-file digests, six ordered SM89 patch digests and effective config SHA-256
`f3c768c15eae4624f294f377dcd75c9ceb9413a9d7b6c41249f4f8c7f347aade` matched baseline. The
context limit was 262,144 tokens, with 277,692 KV tokens and 1.06× capacity at that limit. A separate
workbench readback showed `serve-agent` active, loopback health HTTP 200, zero running and waiting
requests, and an empty Nsight session list.

The diagnostic only used `--gpu-memory-utilization 0.97` and kept
`--kv-cache-memory-bytes 5600000000`. The serving unit was restored at 0.98. The pinned vLLM
checks the utilization fraction in `v1/worker/utils.py:request_memory`, sizes the cache from the
explicit byte allocation in `v1/worker/gpu_worker.py:determine_available_memory` and excludes the
fraction from `config/cache.py:CacheConfig.compile_factors`. The launch comparison and unchanged
effective config, KV capacity and context limit support a startup-admission effect only. The
profiled and control passes share the private instrumentation, so the slowdown below measures
the incremental effect of recording.

## Matched decode timing

Each context used a fresh private prefix-cache salt, shared by its cold warm-up and three passes.
Each measured pass returned 65 identical output IDs across the bracket and stopped at the cap.
The analyzer matched positions 2–65, starting with the first emitted token as input to the first
measured step. The 8,192-token cold warm-up diverged at output position 5 and was outside the
comparison. At 150,000 the cold warm-up shared all 65 IDs with the measured passes. Full cold
prefill device timing was outside the capture.

| Provisional metric | 8,192 prompt tokens | 150,000 prompt tokens |
| --- | ---: | ---: |
| First decode-step context, including decode input | 8,193 | 150,001 |
| Cached prompt tokens in each measured pass | 8,128 | 149,952 |
| Cold warm-up, end-to-end HTTP | 4.971 s | 88.532 s |
| Matched decode intervals / output tokens | 64 / 65 | 64 / 65 |
| Before, mean / median ms per token | 18.114 / 18.052 | 27.102 / 27.006 |
| Traced, mean / median ms per token | 18.985 / 18.970 | 27.507 / 27.426 |
| After, mean / median ms per token | 18.273 / 18.238 | 27.037 / 26.964 |
| Traced decode slowdown vs mean of controls | +4.35% | +1.61% |
| Admission to first token, before / trace / after | 82.45 / 102.13 / 85.51 ms | 167.69 / 157.38 / 165.35 ms |
| Traced cached prefill, admission to device forward end | 99.81 ms | 155.04 ms |
| Traced device forward end to first ready token | 2.30 ms | 2.33 ms |

Device prefill ends at the later rank's final model `_attn_res_row_kernel` completion, ahead of
the row selection, vocabulary projection and TP logits all-gather. The earlier host handoff marks
worker submission. Decode slowdown is `100 × (traced mean / average(before mean, after mean) − 1)`
over engine token-ready intervals. The attribution table uses Nsight marks on the common clock.

## Decode wall-time accounting

Each cell gives provisional mean ms/token and percent of the traced wall interval. The GPU
assignment uses spans where both ranks agree on the category and, for reductions, the graph node.
CPU scheduler time uses the core's scheduling and output-processing NVTX ranges while the GPUs
are clear. Every other span stays unresolved. This preserves time from rank skew, launch and
synchronization gaps, mixed device activity, and unassigned host work. Idle could not be isolated
from those gaps. The archived per-token partitions sum exactly to wall time before rounding.

| Traced decode attribution | 8,192 prompt tokens | 150,000 prompt tokens |
| --- | ---: | ---: |
| FP4 MoE routing and compute, including Humming projections | 3.350 ms / 17.64% | 3.349 ms / 12.17% |
| TP attention and embedding all-reduces | 0.649 ms / 3.42% | 0.653 ms / 2.37% |
| EP expert-output combine traffic | 0.609 ms / 3.21% | 0.614 ms / 2.23% |
| Sampling path, including vocabulary projection and logits gather | 1.896 ms / 9.99% | 1.899 ms / 6.90% |
| CPU scheduler work | 0.196 ms / 1.03% | 0.159 ms / 0.58% |
| Attention and other GPU work | 7.376 ms / 38.86% | 16.143 ms / 58.69% |
| Confirmed idle | 0.000 ms / 0.00% | 0.000 ms / 0.00% |
| Unresolved | 4.908 ms / 25.85% | 4.691 ms / 17.05% |
| **Traced wall interval** | **18.985 ms** | **27.507 ms** |

Mean GPU activity unions on ranks 0/1 were 16.622/16.839 ms at 8,192 and 25.506/25.472 ms at
150,000. The corresponding raw sums of recorded GPU event durations were 16.835/16.843 ms and
25.736/25.478 ms. The raw relative-attention and decode-combine kernels grew from 1.111/1.115 ms
to 9.897/9.939 ms per rank. Humming projection kernels held near 3.56–3.70 ms per rank at both
lengths. A per-rank time describes device activity and can overlap activity on the other rank.

## Collectives

Both ranks exposed identical ordered CUDA graph node IDs for every matched decode step. In graph
1043, the embedding reduction precedes 48 layer visits, each with one attention-output reduction
and one expert-output reduction. The two-rank node order places the former after relative attention
and the latter after the two Humming projections and local combine. The 24-layer checkpoint visits
layers 6–17 three times. The pinned model routes locally by expert bounds and reduces the expert
output in BF16 on the TP group. The captured graph had no separate EP dispatch collective. A
separate TP logits all-gather per step appears in the sampling row.

| Provisional mean per decode token | Logical count | Payload per rank | Exposed at 8,192 | Exposed at 150,000 |
| --- | ---: | ---: | ---: | ---: |
| TP attention and embedding reductions | 49 | 225,792 B | 0.649 ms | 0.653 ms |
| EP expert-output combines on the TP group | 48 | 221,184 B | 0.609 ms | 0.614 ms |
| **All BF16 reductions** | **97** | **446,976 B** | **1.258 ms** | **1.267 ms** |

The payload comes from a 2,304-element BF16 row (4,608 B per rank per reduction), matched
against the installed model, graph pattern and larger prefill tensor markers. The paired
collective spans in the table are the unambiguous overlap on the critical path. As a sensitivity
check, timing from each operation's later rank entry to later rank exit gave about 1.601 ms total
at 8,192 and 1.622 ms at 150,000. This envelope can include rank skew and is kept out of the
wall-time partition. Startup selected PYNCCL and the topology probe showed a PCIe host bridge
and unsupported direct GPU read P2P in both directions. The exported timeline exposed no
per-collective transport counters or attributable host-staged copy bytes, so wire bytes and the
additional host-staging wait could not be isolated. The same operation is counted once.

## Implication for RFC-0058 D

The roughly 25 ms/token expectation falls between the two measured controls. Relative attention
adds about 8.8 ms per rank at the longer context, with smaller changes in the other measured
categories. Among the named D knobs, this points first to **D1, DSpark**, because verified draft
tokens could amortize repeated target forwards, including attention and MoE. This profile does
not establish draft acceptance, net speed or output equivalence. D4 would target a much smaller
measured share through the collective path. D remains stopped.

## Evidence and verification

Branch `feat/decode-profile-3`. Capture tools at `061367e`. Worker runtime was Codex
`gpt-6.2-sol`, high reasoning effort, fast tier, as recorded in the Herdr launch.

Private evidence is under `/models/results/w52-decode.ZgWF6M` in `gpu-workbench`. It includes the
raw and SQLite traces, per-pass HTTP and engine timelines, topology and launch evidence, staged
collector, and the private replay-accounting script and mappings. Nsight Systems
`2025.6.3.541-256337736014v0` recorded CUDA graph nodes, CUDA events, NVTX, OS runtime and NCCL
with the W49 option correction. The full options and tool digests are in `preflight.json`.

| Artifact | SHA-256 |
| --- | --- |
| Frozen gate/1 manifest | `7f87b072411efbd053f5bd234ef67f689ab7c954ce740429135c6348763ae311` |
| Frozen `trace-8192` prompt IDs | `b9b5ea9b751e97f004c1ecbc55529b375f8142007369e189efb010eea1d2ade4` |
| Frozen `trace-150000` prompt IDs | `b31d59bdf42c68baa3b29d70f40588715a0f9ec893dfc17556c6aa7aebe0c87c` |
| `preflight.json` | `c9b6104e55a254094f58f0f9b2798ed05b1af4b32c8c57a21aad7dc65806aa78` |
| `overlay.json` | `02bd4b22cc7c2da5271964ed69f05b5e77894de38ab9c3f9a582efe09df4c85d` |
| `diagnostic.json` | `a5de77bb612bf9c8c26bf6f062efe29ec7c0e1500cc6dc236979a4a89652286c` |
| `engine.log` | `287c4ac0538de55a6457e049791951ccf4f26b80cbc9a3c83cd5c08e684b3f34` |
| `operator.log` | `74be396325b1f8416adb53aaa8d50a639e2526d3440de8c87be9ab12261a16c9` |
| `w46-8192-trace.nsys-rep` | `7e2b766cc13a636fe8a0774637655f5cfb709fd32e8a5ae36073eecf8b5f2d7b` |
| `w46-150000-trace.nsys-rep` | `6a251c4cbe19be5be64904550a8a56112716e39c9a1fbc91246f50764c10dfce` |
| `w46-8192-trace.sqlite` | `eeb3aa6bbe32e9a54b969af703c5723bccb086c0a9e059cdcec8cb5b2244c227` |
| `w46-150000-trace.sqlite` | `de550470b81e36547759b79d3fdb7a23bb825ebe8c5c392eecbc39a7335a5f6c` |
| `lmark-w52-account.py` | `c5b67aa460b0e3d7c840781674226efa2d15de05276bbee8a3175d7cb7266881` |
| `path-evidence.json` | `743831229809af4e6c49d03a8a5ed326f53bbd757a6dbedad0842252c8bc82b6` |
| `accounting-review.log` | `e86a2f627c94c3102bb168f809b3b80e0da64509a4236f87278bd93804429331` |
| `analysis.json` | `2b793c38ae126e1549a9916d5cbed2026c8a988c2bad5c2af08d33b0a209ca71` |

- `seat-642b5d` exited 0 after capture and verified restoration. Both SQLite exports exited 0 in `seat-441c1d`.
- Replay mapping reproduced the archived evidence. The analyzer reproduced `analysis.json` and
  exited 2 for partial attribution at both lengths. Every token's exclusive spans plus residual
  equal its wall interval.
- `seat-ce0f6c` used Go 1.26.9, `GOTOOLCHAIN=local` and `nice -n 15`. `gofmt -l .` was empty.
  `go vet ./...` and `go test -count=1 ./...` passed. Python syntax and source SHA-256 checks passed
  and the staged capture files matched the committed digest list.
