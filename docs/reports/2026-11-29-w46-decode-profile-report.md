# W46 provisional RFC-0058 C decode profile

**Blocked at engine startup.** vLLM's admission check rejected the instrumented launch because the second
GPU had 15.30 GiB free at the check and the pinned 0.98 memory-utilization setting required 15.31 GiB.
The one authorized window closed and the original service was restored and verified.

All measurements and observations in this report are **provisional**. RFC-0058 A remains inconclusive.

## Window and restoration

| UTC | Provisional observation |
| --- | --- |
| 19:59:33 | seat-235ed3 and seat-0e3257 both reported `done`. The lmark run-terminal scan was empty and engine running and waiting counters were both zero. The W46 brief at `854c07d` supplied the go-ahead. |
| 19:59:34 | After stopping `serve-agent`, the GPU compute-process list was empty. The diagnostic launch used the original launch script and engine environment, with an Nsight wrapper and a private Python overlay. |
| 20:00:06 | The second worker failed in vLLM `request_memory()` during device initialization. The first worker subsequently lost its Gloo peer. This occurred before model readiness and before any profiling request. |
| 20:00:12 | Both owner terminals still reported `done`, the lmark run-terminal scan was empty and the diagnostic processes had exited. The GPU compute-process list was empty before restoring the engine. |
| 20:01:01 | `serve-agent` returned HTTP 200 on direct container loopback. The fresh readback matched the restored invocation and showed zero running and zero waiting requests. |

The invocation changed from `953cd7cc9e174668bcbc62b2eeb17654` to
`d01347e2900e464e99911fb795aae216`. Restored model `thinkingmachines/Inkling-2-Mini` matched
the original argv, launch files and flags, unit environment, six ordered patch digests, and effective
config SHA-256 `f3c768c15eae4624f294f377dcd75c9ceb9413a9d7b6c41249f4f8c7f347aade`.
The model limit was 262,144 tokens, with 277,692 KV tokens and 1.06× reported concurrency at that
limit. The later service-state check returned `active` and the Nsight session list was empty.

The startup log establishes the memory check as the failure point. The incremental GPU memory cost
of the profiler wrapper is undetermined. The original launch passed the same memory check on
restoration. Any additional engine attempt requires a new authorized window.

## Decode evidence

| Provisional RFC-0058 C result | 8,192 prompt tokens | 150,000 prompt tokens |
| --- | --- | --- |
| Prefill and first-token latency | Unmeasured | Unmeasured |
| Matched decode intervals, mean and median | Unmeasured | Unmeasured |
| FP4 MoE, TP, EP, sampling, CPU and residual split | Unmeasured | Unmeasured |
| Observed TP all-reduces, payload bytes and exposed wait | Unmeasured | Unmeasured |
| Profiler slowdown | Unmeasured | Unmeasured |

The live startup selected PYNCCL and reported unsupported GPU peer access. The read-only topology
probe reported a PCIe host bridge and unsupported direct GPU read P2P. A decode trace is required
to resolve the number of collectives and exposed host staging per emitted token. The source also has an
expert-output combine reduction on the TP group, so a future count needs to distinguish attention TP
from expert-output combine. Attribution of the RFC's approximately
25 ms/token estimate and the first knob indicated by measurement are undetermined. RFC-0058 D remains
gated on A.

The intended passes used one identical warm-up per context and the same private prefix-cache salt
for the warm-up and all three measured passes. The collector and analyzer are in
[`tools/decodeprofile/`](../../tools/decodeprofile/README.md) with committed script digests. The analyzer
matches the emitted prefix across passes, reads Nsight token-ready timestamps, checks exclusive
critical-path intervals and retains unresolved time. CUDA graph replay layer mapping and semantic
attribution require review against real trace data.

## Private evidence and verification

Worktree `feat/decode-profile`, base brief `854c07d`. Worker runtime was Codex `gpt-6.2-sol`,
high reasoning effort, fast tier.

| Artifact | SHA-256 |
| --- | --- |
| Frozen gate/1 manifest | `7f87b072411efbd053f5bd234ef67f689ab7c954ce740429135c6348763ae311` |
| `trace-8192` prompt IDs | `b9b5ea9b751e97f004c1ecbc55529b375f8142007369e189efb010eea1d2ade4` |
| `trace-150000` prompt IDs | `b31d59bdf42c68baa3b29d70f40588715a0f9ec893dfc17556c6aa7aebe0c87c` |
| `preflight.json` | `3c38c43d230d1deee84a1882bdc2bf6555d1a26783101f4b398ee2d5c7bb18cc` |
| `overlay.json` | `02bd4b22cc7c2da5271964ed69f05b5e77894de38ab9c3f9a582efe09df4c85d` |
| `engine.log` | `586e1ca9cbfed6eefd00b37fde7ecbc7c3bbdfb81ee1685f7379d083273d64c2` |
| `operator.log` | `e39bc83caa079ef2a7d0e88e8ebfc8c1f3f91ac32bb9c50e91790a347c2d25c8` |
| `analysis.json` | `adb7ffd48928437ca560e1cb5bee28b4ec6249b1ecd3bd8156002be1d3ccde01` |

The gate/1 manifest is under `/models/results/w38-preflight.lhzNDQ/inkling-equivalence-1`. W46 evidence
is under `/models/results/w46-decode.Updiqx` inside gpu-workbench. The preflight includes the candidate
weight digest, topology, Nsight Systems version `2025.6.3.541-256337736014v0`, profiler options, and
the digests of the capture code. The `smoke/` directory contains the CPU-only child-process traces
that verified successive start/stop sessions before the window.

- Pinned Go 1.26.9 with `GOTOOLCHAIN=local` and `nice -n 15`. `gofmt -l .` returned no paths,
  `go vet ./...` and `go test -count=1 ./...` passed in Herdr terminal `seat-8ea88a`.
- Python AST parsing and script digest verification passed. A synthetic SQLite rehearsal covered matched
  token positions, slowdown, residual sums, overlap rejection, per-device busy unions and completion.
  The analyzer returned status 2 on the actual workbench evidence and marked both contexts unmeasured.
- Guarded window `seat-630b4d` exited 1 after verified restoration. The trace schema and attribution code
  require a live decode artifact for integration verification.
