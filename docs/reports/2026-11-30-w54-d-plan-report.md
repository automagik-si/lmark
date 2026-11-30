# W54 RFC-0058 D plan draft

The plan is written as a new section at the end of RFC-0058, "D plan (draft, 2026-11-30)". **Its main finding is
that D's table is predicted to yield one timeable arm, not five**: at the frozen KV budget a 262,144-token request
leaves 299 of 5,340 KV pages free, and async scheduling, DSpark and a prefill chunk of 2,048 all need more. The
all-reduce alternatives in this build all need GPU peer access or NVLink. None of this was run: zero GPU, zero
engine requests. One no-timing probe window of about 25 minutes would confirm or refute it before any series.

Branch `feat/d-plan`. Worker runtime: Claude Fable 5.2.

## What I did and did not touch

- Read the files the brief lists, the live `serve-agent` unit properties and process argv, the launch scripts, the
  engine log and the installed vLLM source inside `gpu-workbench`, all through `incus exec` with `nice -n 19`, read
  only. Series B was live the whole time (run 1 started 01:58:38Z in seat-f2a83c).
- I did not run `vllm serve --help`: it imports torch and can query the driver while a timed run is on the engine.
  Flag support was read from `engine/arg_utils.py` and the config classes instead.
- No request to the engine or any relay, no change inside or outside `gpu-workbench`, nothing typed into seat-235ed3,
  seat-0e3257, seat-e9ed48 or any `lm-*` terminal, no polling.

## Verified (read on 2026-11-30)

| Fact | Source |
|---|---|
| Frozen launch: `MAX_LEN=262144 MAX_SEQS=16 KV_BYTES=5600000000`, `EXTRA=--no-async-scheduling --enable-auto-tool-choice --tool-call-parser inkling --enable-prompt-tokens-details`; invocation `9c889593753942b99196276d3bba9578`; script SHA-256 `0a94efbbd11528e4e5951dba5b9126900420db909d68c436698b2f94ba43e072` (container and local copy equal) | `systemctl show serve-agent`, `/proc/<pid>/cmdline`, `sha256sum` |
| vLLM `0.34.1rc1.dev230+g54b5e7fa6`; KV groups `(8, 8, 8, 8, 8, 8, 64, 64, 64, 64, 64, 64)`; 277,692 KV tokens, 1.06x at 262,144; weights 8.88 GiB and KV 5.22 GiB per card of 15.31 to 15.33 GiB free | `_version.py`, `/models/logs/serve-agent.log` |
| Sliding-window admission is `cdiv(window - 1 + F, block) + 1` and `F = max_concurrent_batches x max_num_batched_tokens`, with `max_concurrent_batches` 2 under async scheduling | `v1/core/single_type_kv_cache_manager.py`, `config/vllm.py` |
| `PYNCCL` is the only all-reduce backend enabled for groups `tp:0` and `ep:0`; custom all-reduce is off for lack of P2P; torch symmetric memory rejects capability 8.9 | engine log |
| NCCL symmetric-memory all-reduce needs a world size of at least 4; the model's fused all-reduce needs compute capability 9 or 10 and NVLink multicast; the FlashInfer PCIe IPC wrapper and library are installed and opt-in by env var | `all_reduce_utils.py`, `models/inkling2/nvidia/ops/allreduce.py`, `flashinfer_pcie_ipc_all_reduce.py`, `flashinfer/comm/pcie_ipc_ar.py` |
| DSpark is wired for `inkling2_loop`; the checkpoint's `mtp_config` has `block_size` 8 (so 7 drafts), `max_position_embeddings` 1,048,576, three layers with layer 1 global | `config/speculative.py`, `models/inkling2/`, `/models/nvfp4/config.json` |
| `--async-scheduling`, `--kv-offloading-size`, `--kv-offloading-backend` and `--max-num-batched-tokens` exist in this build | `engine/arg_utils.py`, `config/cache.py` |
| The gate tools pin the frozen launch: `runtime.py` `ENGINE_ENV`, `gate3.py` the gate/1 candidate digest, the windows restore to that launch | `tools/equivalence/` |

## Inferred (not observed on a launch)

- **The page formula.** `pages(L, F) = cdiv(L, 64) + 5 (cdiv(1023 + F, 64) + 1) + 6 (cdiv(7 + F, 8) + 1)`. It
  reproduces three measured startups (1,077 and 1,925 pages at 8,448 tokens with async off and on, both implying a
  pool of 4,482 pages at 4.7e9 bytes; 5,041 pages at 262,144, implying 5,340 at 5.6e9). Which groups are conv,
  windowed or global is read off that fit and `PATCHES.md`, not from the group construction code.
- **Async on at chunk 1024:** 5,889 pages, 0.91x, about 237,700 tokens. Chunk 2,048 with async off is the same.
  Chunk 1,280: 5,253 pages, 1.017x. Chunk 1,344: 5,306 pages, the largest that fits.
- **DSpark:** its global draft layer needs 512 pages if sharded like the target or 1,024 on one rank, against 299
  free, plus 0.59 GiB of draft weights. I did not trace how the draft's KV is budgeted, nor whether DSpark boots on
  SM89 under vLLM at all.
- **KV offload** is a CPU tier behind a connector and cannot raise one request's capacity. I read the config
  docstring and the manager's header, not the whole connector. The NVMe placement selector was not traced.
- **Expected gains**, in the plan's table. The decode share of task 1 (55% to 82%) is run 1's token count times C's
  per-token times, not a measured split.
- **Window lengths.** The gate/3 (a) collection time on an arm has never been timed alone.
- The 2026-11-28 PCIe IPC failure ("peer access is not supported between these two devices") is quoted from the
  host state file; I did not see that log.

## Proposed order

0. Probe window, no timing: async on, `SPEC=1`, `BATCH=1280`, `BATCH=2048`, KV offload on, the PCIe IPC env var,
   then the frozen launch with one 262,080-token admission request.
1. All-reduce: recorded unavailable.
2. Async scheduling: recorded as a capacity failure if the probe agrees.
3. Prefill chunk 1024 against 1280: the only arm predicted feasible; expected gain under 1% of wall time.
4. DSpark and KV offload: recorded as capacity failures if the probe agrees.

The lead's hypothesis (all-reduce and async first) does not hold as an order of timed arms: the reductions are 4.6%
to 6.6% of traced decode with no usable alternative, and the scheduler is 0.6% to 1.0%. The RFC's own order does
not run as written either, because DSpark is predicted to fail capacity and 1a cannot rescue it.

## Before any arm can be re-gated

The existing tools cannot gate an arm as they are, so the commands in the plan depend on a tooling delta (T1 to T5
there): an arm launch and snapshot in `runtime.py`, a `window-d.py`, an arm-candidate path in `gate3.py`, the arm's
delta accepted by the fixture-v2 preflight, and a frozen 262,080-token prompt with the DSpark greedy collector. It
is zero-GPU work for one worker.

## Open questions, with my recommendation

1. Run the probe window first? **Yes.**
2. If the probes agree, open a capacity change (`INKLING_CONV_TAIL=1`, about 750 pages) to reach DSpark? **Not
   under this plan; a seat-8f5c69 decision**, after a no-timing probe shows DSpark boots and fits with it.
3. Is series B the baseline arm of a D pair? **No, it is the pilot.** It started before any pair was declared, has
   three attempts, and its engine instance had served the fixture-v2 slots.
4. Prefill chunk value and size of the experiment? **1280, as a three-attempt screening pair**, or not timed if B's
   MAD exceeds 1% of its median.
5. All-reduce: cite the old failure or refresh it? **Refresh it in the probe window, then record unavailable.**
6. The DSpark greedy check assumes the baseline reproduces its own greedy output; W52 saw a cold and a cached pass
   diverge at position 5. **Add a baseline-against-baseline precondition.**
7. Label form? **A slug in `--label`, the full sentence in the plan, logs and reports.**
8. DSpark's new system row is not in runner commit `e3f4499`. **One extra commit that adds only that file.**
9. Soak for a rejected arm? **Soak only on a keep**, with a dated clarification, since D says each measured arm.

## Checks on this draft

- The page counts, pool sizes, shares and token totals in the plan were recomputed by script from the quoted
  inputs; two figures were corrected after that pass (free share 5.6%, conv-tail saving 0.79 GB per card).
- Not checked: whether `lmark go --label` accepts spaces or semicolons; series B's own times (run 1 was still
  running).
