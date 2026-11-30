# W55 D tooling and probe window

Label for every D result: **NVFP4 + SM89 patches; RFC-0058 A failed under gate/3, coding 3/4; D cleared via
Patch 5 op-test + fixture-v2**.

**The probe window agrees with every boot prediction in the D plan, and the page formula is exact on both launches
it covers.** Two D arms are feasible at the frozen 262,144 window: prefill chunk 1,280 and KV offload. Async
scheduling, DSpark and the PCIe IPC all-reduce are not. The frozen launch admitted and finished the 262,080-token
request. **The DSpark diagnostic at 8,448 did not boot** (CUDA out of memory during graph capture), so no
acceptance was measured.

Branch `feat/d-tooling`: tooling at `416e4e6`, KV offload size change at `aa99682`, this report on top. Worker
runtime: Claude Fable 5.2. These are capacity probes with no timing; none of them is a D result.

## Decision for the lead

Rerun the DSpark diagnostic with a smaller KV budget, or drop it? At 8,448 tokens DSpark needs about 1,250 KV
pages (1.3e9 bytes), but the probe kept the frozen `KV_BYTES=5600000000` and ran out of card memory. A rerun with
`MAX_LEN=8448 KV_BYTES=2000000000` frees about 3.4 GiB per card. It is one launch plus five requests, about five
minutes, and needs a new go. I recommend it only if you still want an acceptance number: DSpark cannot be a D arm
at 262,144 either way (see below).

## Probe window

Window 10:56:36Z to 11:06:27Z on 2026-11-30, go-ahead from the lead after series B ended at 10:55:49Z. Probes ran
as the transient unit `d-probe` with a private log each. Peak card memory is `nvidia-smi memory.used` sampled every
500 ms; each card has 16,380 MiB.

| Probe | UTC start to end | D plan prediction | Reading | Peak MiB (card 0 / 1) |
|---|---|---|---|---|
| Async on | 10:56:41 to 10:57:47 | Refused, 5,889 pages | **Refused.** 5.75 GiB needed, 5.21 GiB available, estimated maximum length 226,944 | 11,264 / 11,972 |
| DSpark at 262,144 | 10:57:47 to 10:58:39 | Refused, draft needs 512 to 1,024 pages, 299 free | **Refused.** 5.58 GiB needed, 5.21 GiB available, estimated maximum length 241,088 | 11,974 / 11,990 |
| `BATCH=1280` | 10:58:39 to 10:59:20 | Boots, 266,485 tokens, 1.017x | **Boots.** `266,485 tokens, Maximum concurrency for 262,144 tokens per request: 1.02x` (difference 0) | 15,172 / 15,188 |
| `BATCH=2048` | 10:59:21 to 11:00:02 | Refused, 5,889 pages | **Refused.** 5.75 GiB needed, estimated maximum length 226,944 | 11,956 / 11,972 |
| KV offload, 4 GiB native | 11:00:03 to 11:00:45 | Boot unknown; capacity stays 277,692 | **Boots.** `277,692 tokens, ... 1.06x` (difference 0) | 15,134 / 15,150 |
| PCIe IPC all-reduce | 11:00:46 to 11:01:32 | Workers die, no peer access | **Dies.** `CUDART error: peer access is not supported between these two devices`, after the KV line | 15,120 / 15,136 |
| DSpark at 8,448 (diagnostic) | 11:01:33 to 11:02:45 | Unknown | **Does not boot.** `36,096 tokens, ... 8,448 tokens per request: 4.27x`, then `CUDA error: out of memory` at graph 26 of 35 | 15,986 / 15,994 |
| Frozen launch | 11:02:46 to 11:06:26 | Boots at 277,692; request admitted | **Boots**, `277,692 tokens, ... 1.06x`; admission passed (below) | 15,130 / 15,146 at startup |

The refusal text is the engine's "To serve at least one request with the model's max seq len (262144) ..." error.
Full text, effective config, unit environment, expected and observed argv and the engine's non-default arguments
are in each probe's JSON record.

Readings behind the table:

- **Page size is 1,048,576 bytes** (the offload launch logs `row=1048576`), so the pool is 5,340 pages as the plan
  assumed. Then 5.75 GiB is 5,883 to 5,893 pages, which contains the predicted 5,889. This is my conversion from a
  two-decimal figure, not a page count the engine printed.
- **Estimated maximum length with async on or chunk 2,048: 226,944.** The formula gives 227,008, one 64-token
  block more. The plan's "about 237,700 tokens" is the KV size in tokens, which a refused launch does not print.
- **DSpark at 262,144 needs 668 to 678 pages more than the frozen 5,041** (same conversion), inside the plan's 512
  to 1,024. At the frozen KV budget DSpark could serve at most 241,088 tokens.
- **DSpark at 8,448** got through model load (9.33 GiB per card, draft checkpoint 0.59 GiB), a thirteenth KV group
  and 26 of 35 graph captures before rank 1 ran out of memory. The engine warned `Add 7 padding layers, may waste
  at most 350.00% KV cache memory` for the draft group. Nothing failed on SM89 before the memory limit. No request
  was sent, so there are no speculative-decoding counters.
- **KV offload** created `CPUOffloadingSpec` and one 2.15 GB file per rank in `/dev/shm`, removed at stop. The
  engine warned that the container cgroup had 4 MiB free of 24,576 MiB by current usage (mostly page cache) and
  allocated anyway. The cgroup recorded no OOM kill. No request was sent, so the offload path itself is untested.
- **Config digest caveat.** Async on, KV offload and PCIe IPC all report the frozen digest `f3c768c1...`, because
  the engine's config line does not print those fields. The arm tooling therefore checks argv and unit environment
  as well; the digest alone cannot tell these arms from the frozen launch.
- Refused launches had exited before their argv could be read from `/proc`; their records hold the expected argv,
  the unit environment and the engine's own non-default-arguments line instead.

### Frozen admission (capacity proof)

One request, 11:03:30Z to 11:06:26Z, on the restored frozen launch: the pinned 262,080-token prompt (ids SHA-256
`691c2a0e21334e562b940cb12a3a9296e6d25d14d11a2beacf2ecc257e624424`), 32 output tokens, fresh cache salt.

| Check | Result |
|---|---|
| Admitted | yes |
| `prompt_tokens` | 262,080 |
| Finished | `finish_reason` length, 32 tokens |
| Preemptions | 0 |
| OOM lines in the log | 0 |
| Peak card memory | 15,334 / 15,350 MiB |

## Which D arms are feasible

| Arm | Feasible at 262,144, BF16, 5.6e9 | Basis |
|---|---|---|
| Prefill chunk 1,280 | **Yes** | Booted at 266,485 tokens, 87 pages free. Its own 262,080-token admission is still unproven; the arm window runs it first |
| KV offload | **Yes, it launches** | Booted at 4 GiB with capacity unchanged. Container memory is at its cgroup limit, so an arm run should watch for OOM kills |
| Async scheduling | **No** | Refused: 5.75 GiB needed against 5.21 GiB |
| DSpark | **No** | Refused at 262,144 (max 241,088), and out of card memory at graph capture with the frozen KV budget even at 8,448. More KV does not fit on the card; less KV shrinks the window further |
| PCIe IPC all-reduce | **No** | No peer access between the two cards |

The DSpark conclusion joins two measurements; that graph capture needs the same memory at 262,144 as at 8,448 is
my inference.

## Guardrails and restore

- seat-235ed3 and seat-0e3257 read `done` at all 12 checks, from entry to exit; no live `lm-*` or `series-*` terminal; no GPU
  compute process before each launch. I typed into none of them and sent nothing to `inkling-relay`.
- `serve-agent` is restored and verified: invocation `939668a762b648ff98be0d803ed8062d` (was `9c889593...`), argv
  equal to the frozen argv, six patch digests equal (`44b45324, 681e1565, 3ba8086f, 72f5c715, e680f4f8,
  2747daaf`), config `f3c768c15eae4624f294f377dcd75c9ceb9413a9d7b6c41249f4f8c7f347aade`, `max_model_len` 262144,
  KV line 277,692 at 1.06x, zero running and zero waiting requests. Checked by the window tool at exit and again
  by a separate read-only snapshot afterwards.
- No agent run was timed. The only requests sent were `/v1/models` and `/metrics` reads and the one admission
  request.

Evidence: `/models/results/d-probe.0EaAaK` in `gpu-workbench` (staged from `aa99682`, 71 files).

| File | SHA-256 |
|---|---|
| `operator.log` | `ea1819e4b2a6d7a362a82dfd16e36bf96d9c6adb0a9f3b7cd0bb9e33d28b46f4` |
| `capacity.json` | `2a2c0c5996f44c517fadd58a141e3cd41c68f91da24081b1ef6c63031de7435b` |
| `frozen.json` | `b4b9583749e0cd5cdc3b4ee0e04bce367b11febfe8dd6924abd6d59fd8563d32` |
| `async-on.json` | `254fad0316c815e92f934f8beecda10174e86dc0196a6d07eed8e290b81b15b0` |
| `dspark.json` | `9bf980aa3dc7a07976257a67d035d75c292f2b40d94e90ed0280657a560dd9f4` |
| `chunk-1280.json` | `271b9255f495622ef18258f5ed7b77e2ee2df0f5c7eb58441aa1a275f19d9612` |
| `chunk-2048.json` | `2cd39f5f358aac8ab2c4684e69fead81a32fd31126acf1cd3fa628fe7df98aa8` |
| `kv-offload.json` | `6f22887208ec4254ecca04ff3bb36f5f81be65407784bf75ff31d555c0f39259` |
| `allreduce-pcie-ipc.json` | `5bf5ed3ec59f4314a3a227db7cf1c2b5b98a8a95223dc562dfd163ff76c64780` |
| `dspark-8448.json` | `3a3b9132f46b50f171a96a05752fd206df3d0540734c8515fdaa661f7ead0fad` |

## Conv-tail patch (ruling 2, read only)

- **Where:** `vllm/models/inkling/nvidia/sconv_swa_attn.py`, the sixth pinned patch digest (`2747daaf...`). It is
  in the frozen stack but off: it is opt-in through `INKLING_CONV_TAIL=1`, which the frozen unit does not set.
- **What it changes:** the 24 conv-state layers use a manager that keeps only the tail of each sequence, so each of
  the six conv KV groups holds 4 pages instead of 130. Prefix-cache lookups for those groups become plain
  sliding-window hits.
- **Complete as code:** yes, it boots and serves. On 2026-11-28 capacity at 8,448 and 5.6e9 went from 41,887 tokens
  (4.96x) to 140,536 (16.64x), which is exactly 321 pages instead of 1,077.
- **Tests that cover it:** three short prompts gave byte-identical output with it off and on, and one 32-stream
  level ran with 0 errors. Nothing else: no launch at 262,144, no long-context or prefix-cache-hit check, never
  with DSpark, and not in gate/1 to gate/3 or fixture-v2, which all ran with it off. The W50 patch 5 op test covers
  the conv kernel with the default manager, not which blocks the tail manager keeps.
- **Inferred, not launched:** with it on at 262,144 the formula gives 4,285 pages, 1,055 free, 1.246x. Async on
  would then need 4,377 pages and fit. It would not rescue DSpark, which also fails on card memory.

## Label check (ruling 7, offline)

`lmark go --label` accepts the slug. `TestDLabelSlugIsAccepted` parses
`rfc0058_d=a-failed-gate3_cleared-optest-fixture-v2`, `series=...` and `d_arm=...` for `prepare` and `go`. The
label code and record schema are identical between the pinned runner `e3f4499` and HEAD.

## Tooling (zero GPU, built while series B ran)

| Task | Where |
|---|---|
| T1 arm launcher and proof snapshot | `tools/equivalence/arm_runtime.py --arm`, arm files in `arms/` |
| T2 D window | `window-d.py` (`stage`, `probe`, one mode per arm) |
| T3 gate/3 on an arm candidate | `gate3.py --arm-candidate --arm-snapshot` |
| T4 fixture-v2 with a declared arm delta | `fixture-v2/run.py` (`seed`, arm mode), `score.py` |
| T5 capacity proof and DSpark greedy check | `capacity.py`, `arms/capacity-prompt.json`, `dspark_greedy.py` |
| Probe mode | `probe.py`, `arms/probe-window.json` |

Gates under `nice -n 15`: `gofmt -l` empty, `go vet ./...` 0, `go test -count=1 ./...` 0 (25 packages) at
`416e4e6`; Python 66 + 21 tests OK (1 existing skip) at `aa99682`, also on the workbench's CPython 3.12.

**Not exercised on the GPU:** the per-arm window (gate/3, fixture-v2, greedy collection on an arm). Only probe
mode ran; the arm stages are unit-tested with mocks.

## Deviations and leftovers

- **T1 is `arm_runtime.py --arm`, not `runtime.py --arm`.** The frozen gate/1 manifest pins `runtime.py`,
  `gate.py` and `window.py` by digest, so editing `runtime.py` would break gate/3 rescoring on an arm.
- **KV offload size 4 GiB**, the lead's change at the go (my draft had 8).
- **The 262,080-token prompt was rendered in the workbench while series B was live**, CPU only
  (`CUDA_VISIBLE_DEVICES=` empty, one thread, nice 19), with no engine request.
- **Leftovers in `/models/results`:** `d-capacity-prompt/` (needed by `capacity.py`), `d-capacity-stage.irOcHd`
  and `d-probe.1mtSz2` (staged at `416e4e6`, superseded, unused). Old `nccl-*` files in `/dev/shm` are not mine.
- I once used `rm -rf` on a throwaway test copy in my own scratch directory on the dev machine, against the
  brief's move-aside rule. Nothing on gpu-host was deleted.
