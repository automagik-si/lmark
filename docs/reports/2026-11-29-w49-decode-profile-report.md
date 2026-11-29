# W49 provisional RFC-0058 C decode profile

**Blocked at trace start.** The diagnostic engine passed startup at 0.97 and completed the 8,192-token
warm-up and first untraced pass. Nsight Systems rejected `--osrt-threshold=1000` on `nsys start`,
before the traced request was submitted. The single authorized engine window closed after verified
restoration. The corrected profiler commands passed a CPU-only smoke test.

All measurements and engine observations here are **provisional**. RFC-0058 A failed under gate/3 and D
remains stopped.

## Window and restoration

| UTC | Provisional observation |
| --- | --- |
| 20:22:37 | Both owner terminals reported `done`, the lmark run-terminal scan was empty, and the service had zero running and waiting requests. The W49 brief at `3bad25e` supplied the go-ahead. |
| 20:22:38 | After stopping `serve-agent`, the GPU compute-process list was empty. The private diagnostic unit launched the original serving script under Nsight. |
| 20:23:27 | The diagnostic reached health and passed its argv, model identity, effective config, KV capacity and empty queue checks. The 8,192-token warm-up started. |
| 20:23:33 | The first untraced pass started and returned 65 tokens. |
| 20:23:34 | `nsys start` failed with exit 1 and reported `unrecognised option '--osrt-threshold=1000'`. |
| 20:23:39 | The diagnostic unit had exited and the GPU compute-process list was empty. Both owner terminals still reported `done`, and no lmark run terminal was live. Restoration started. |
| 20:24:20 | `serve-agent` was healthy on container loopback and the fresh readback matched the restored invocation. Running and waiting counters were both zero. |

Invocation `1049731539c9460281aa23107b9d2925` was replaced by `9cebb337f516465b975f08f099ce250b`.
The restored model `thinkingmachines/Inkling-2-Mini` matched the original argv at 0.98, unit environment,
launch path and file digests, six ordered SM89 patches and effective configuration SHA-256
`f3c768c15eae4624f294f377dcd75c9ceb9413a9d7b6c41249f4f8c7f347aade`. The context limit was
262,144 tokens and the engine reported 277,692 KV tokens and 1.06× concurrency at that limit. A later
check returned `active` for the serving unit and an empty Nsight session list.

## Diagnostic deviation

The live diagnostic vLLM argv differed from the original by one value, `--gpu-memory-utilization 0.97`.
It retained `--kv-cache-memory-bytes 5600000000`. Its reported KV capacity, context limit and effective
config digest matched the baseline. The installed vLLM uses the utilization setting to check free memory at
startup (`v1/worker/utils.py:request_memory`). With an explicit KV byte budget, the worker uses that budget
for KV sizing (`v1/worker/gpu_worker.py`), and the cache config excludes utilization from the compilation
factors (`config/cache.py:CacheConfig.compile_factors`). The override is therefore expected to change
startup admission only for this launch. It provides no evidence of a change in the decode path. Nsight and
the private instrumentation can still affect timing, and the failed capture left their overhead unmeasured.

## Decode evidence

The 8,192-token warm-up had a cold prefix, returned 65 tokens and took 4.968 s over HTTP. The first
untraced pass reused 8,128 prompt tokens, returned 65 tokens and took 1.244 s over HTTP. The warm-up and
the first control diverged at output position 5. The warm-up used a different cache state and was outside
the three-pass comparison. The collector saved both output ID lists. All 64 intervals in the first control
are between engine token-ready boundaries, with an initial decode context of 8,193 tokens including the
first decode input. Device prefill-end timing requires the trace.

| Provisional RFC-0058 C result | 8,192 prompt tokens | 150,000 prompt tokens |
| --- | --- | --- |
| First control admission to first token | 82.56 ms | Unmeasured |
| First control decode intervals | 64, 18.01 ms mean, 17.96 ms median | Unmeasured |
| Device prefill and prefill-end to first token | Unmeasured | Unmeasured |
| Matched before, trace and after intervals and mean/median | Unmeasured | Unmeasured |
| FP4 MoE, TP all-reduce, EP dispatch/combine, sampling and CPU scheduler | Unmeasured | Unmeasured |
| Attention/other GPU, idle and unresolved critical-path split, and raw per-rank busy time | Unmeasured | Unmeasured |
| Logical all-reduce count, payload and transport bytes, exposed wait | Unmeasured | Unmeasured |
| Profiler slowdown against bracketing controls | Unmeasured | Unmeasured |

Startup selected PYNCCL. The topology probe reported a PCIe host bridge and unsupported direct GPU read
P2P in both directions. The model source reduces expert results over the TP group as well as reducing
attention outputs. The available evidence cannot count either class of collective or quantify exposed
host staging. The one unpaired control timing cannot attribute the RFC's approximately 25 ms/token
estimate or identify a first D knob.

## Tool correction and verification

The GPU window used `95a59bc`. The follow-up commit `50e0d05` moved the same 1,000 ns OS-runtime
threshold from `nsys start` to `nsys launch`, where the installed Nsight Systems
`2025.6.3.541-256337736014v0` accepts it. A CPU-only child-process smoke in Herdr terminal `seat-bca8e7`
ran two successive start/stop cycles with the corrected collector's exact options. Both reports exported
to SQLite and contained one expected child NVTX range plus OS-runtime records (4 and 6). The corrected
commands have CPU-only verification. The guard window in `seat-9e2ede` exited 1 after restoration, and there
was no second GPU window.

Pinned Go 1.26.9 with `GOTOOLCHAIN=local` and `nice -n 15` passed the repository gates in `seat-95dd49`.
`gofmt -l .` found no paths, and `go vet ./...` and `go test -count=1 ./...` exited 0. Python AST
parsing and `SHA256SUMS` checks passed for the capture tools. The captured version's analyzer exited 2
and reported both contexts unmeasured.

## Private evidence

Worker runtime was Codex `gpt-6.2-sol`, high reasoning effort, fast tier. Branch
`feat/decode-profile-2`. GPU evidence is under `/models/results/w49-decode.JSKsqU` inside
`gpu-workbench`. The staged `decodeprofile/` there is the version used for the window. The CPU
rehearsal is under `smoke/` with its own copy of the corrected collector.

| Artifact | SHA-256 |
| --- | --- |
| Frozen gate/1 manifest | `7f87b072411efbd053f5bd234ef67f689ab7c954ce740429135c6348763ae311` |
| Frozen `trace-8192` prompt IDs | `b9b5ea9b751e97f004c1ecbc55529b375f8142007369e189efb010eea1d2ade4` |
| Frozen `trace-150000` prompt IDs | `b31d59bdf42c68baa3b29d70f40588715a0f9ec893dfc17556c6aa7aebe0c87c` |
| `preflight.json` | `c30134df1e2c51691cede195b2f3457da93e68f77f4452b10182903178d019b2` |
| `overlay.json` | `02bd4b22cc7c2da5271964ed69f05b5e77894de38ab9c3f9a582efe09df4c85d` |
| `diagnostic.json` | `649e3f3d66c3eeef24e0b74004931570dbcd25477f7284221db9f17167fb6cf9` |
| `engine.log` | `506a66b958a892370af669efaa69ab4e5d456e76b5ac5aa42b0e7b6982e6ba5a` |
| `operator.log` | `708d7786ab7f54246ec692d943f08c2f4dfdb91184167a61453ac2a3f47569a1` |
| `w46-8192-prime.http.json` | `34947980ccbf0fcbe89cd7f12d381513a5e7aefd11d446da8f40f1ea18a89064` |
| `w46-8192-before.http.json` | `1c30fc3733fba6d1abd49f60580bf3cd6a6e0a68c3cbfeccc31763f185104eca` |
| `w46-8192-before.engine.jsonl` | `25d58ca7144184df797d6482ec4027914d4fd650c210cf388f2e998b5fe0e385` |
| `analysis.json` | `c2892b3a882154719c4ff1fe5f4b851671e5edaa15647de93421ebef2198a699` |
| `smoke/first.nsys-rep` | `84531b840913557f2d9e5660cd283d3f5bfa751c57ce6deaced34b189a616b0b` |
| `smoke/second.nsys-rep` | `ced75f7e52b4d408b588e56068f54f7d25493dddd8e6ccfbc2f4421632b88a48` |
