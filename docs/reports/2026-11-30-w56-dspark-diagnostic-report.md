# W56 DSpark short-context diagnostic

**DSpark boots at `MAX_LEN=8448 KV_BYTES=2000000000` and decodes 1.49 times as fast as the non-speculative launch
(median of five prompts, range 1.25 to 1.72), but its greedy output is not the non-speculative output: all five
prompts diverge, the earliest at output position 97.** The engine accepted 33.2% of the draft tokens, 2.33 per
draft. The frozen `serve-agent` launch is restored and verified.

This is a diagnostic, not a D arm: no agent run was timed and nothing here is a D result. Branch
`feat/dspark-diag`, tooling at `8fb8139`. Worker runtime: Claude Fable 5.2.

## What ran

One window, 11:14:24Z to 11:19:16Z on 2026-11-30, go-ahead from the W56 brief at `2ef948a`. Two launches as the
transient unit `d-probe`, both `MAX_LEN=8448 KV_BYTES=2000000000`, everything else frozen; the second adds
`SPEC=1` (DSpark, 7 draft tokens). The only argv difference between them is `--speculative-config`. Each launch got
the five W48 coding prompts (93 to 154 prompt tokens), greedy, cap 1,024, one at a time, each with a fresh
`cache_salt`.

| Launch | UTC | Startup KV line | Peak MiB (card 0 / 1) |
|---|---|---|---|
| Non-speculative | 11:14:26 to 11:16:40 | `14,958 tokens, Maximum concurrency for 8,448 tokens per request: 1.77x` | 11,956 / 11,972 |
| DSpark | 11:16:41 to 11:18:29 | `12,888 tokens, Maximum concurrency for 8,448 tokens per request: 1.53x` | 12,992 / 13,008 |

Peak memory is `nvidia-smi memory.used` sampled every 500 ms over the whole launch, requests included. Each card
has 16,380 MiB.

## Per request

Decode time is the engine's own: the difference of `vllm:request_decode_time_seconds_sum` in `/metrics` read before
and after each request. It runs from the first output token to the last, so tokens/s is (output tokens - 1) /
decode seconds. The client's wall time is in the records too and gives ratios within 0.02 of these on four prompts
(1.32 against 1.49 on `intervals`, where the two launches produced different lengths).

| Prompt | Non-spec tokens | Non-spec decode s | Non-spec tok/s | DSpark tokens | DSpark decode s | DSpark tok/s | Speed ratio |
|---|---|---|---|---|---|---|---|
| intervals | 673 (stop) | 11.405 | 58.92 | 757 (stop) | 8.630 | 87.60 | 1.49 |
| csv | 1,024 (cap) | 17.398 | 58.80 | 1,024 (cap) | 10.116 | 101.13 | 1.72 |
| dependencies | 1,024 (cap) | 17.421 | 58.72 | 1,024 (cap) | 13.909 | 73.55 | 1.25 |
| splice | 1,018 (stop) | 17.342 | 58.64 | 1,024 (cap) | 12.375 | 82.67 | 1.41 |
| cents | 1,024 (cap) | 17.437 | 58.67 | 1,024 (cap) | 10.610 | 96.42 | 1.64 |

**Speed ratio speculative / non-speculative: median 1.49, minimum 1.25, maximum 1.72** (N=5, one attempt each).
Over all five prompts together it is 87.13 against 58.74 tokens/s, 1.48. The non-speculative rate barely moves
(58.64 to 58.92); the DSpark rate follows acceptance.

One draft-and-verify step took about 38.1 ms (37.7 to 38.3) against 17.0 ms for one plain decode step, 2.24 times
as long. So DSpark is faster only above 1.24 accepted draft tokens per step, and its speed-up is
(1 + accepted per draft) / 2.24. That division is my arithmetic from the table, not an engine figure.

## Acceptance (DSpark launch)

From the engine's `vllm:spec_decode_*` counters in `/metrics`, read before and after each request.

| Prompt | Drafts | Draft tokens | Accepted | Acceptance rate | Mean accepted per draft |
|---|---|---|---|---|---|
| intervals | 226 | 1,582 | 532 | 33.6% | 2.35 |
| csv | 264 | 1,848 | 762 | 41.2% | 2.89 |
| dependencies | 369 | 2,583 | 654 | 25.3% | 1.77 |
| splice | 323 | 2,261 | 701 | 31.0% | 2.17 |
| cents | 279 | 1,953 | 748 | 38.3% | 2.68 |
| **All five** | **1,461** | **10,227** | **3,397** | **33.2%** | **2.33** |

- Acceptance rate is accepted tokens / draft tokens. Mean accepted per draft is accepted tokens / drafts, out of 7.
- The engine's own log line "Mean acceptance length" counts the verified token as well, so it reads one higher
  (2.33 + 1 = 3.33 over the window by that definition).
- Acceptance by draft position, 1 to 7: 72.2%, 51.3%, 37.4%, 26.8%, 20.6%, 13.9%, 10.4%.

## Token match

**No prompt matches.** Positions count from 0, so "220" means the first 220 output tokens are identical.

| Prompt | First differing position | Non-spec token | DSpark token | Lengths (non-spec / DSpark) |
|---|---|---|---|---|
| intervals | 220 | 153223 | 156289 | 673 / 757 |
| csv | 176 | 150379 | 150011 | 1,024 / 1,024 |
| dependencies | 128 | 149891 | 150130 | 1,024 / 1,024 |
| splice | 313 | 150592 | 150054 | 1,018 / 1,024 |
| cents | 97 | 152286 | 150665 | 1,024 / 1,024 |

- The non-speculative launch at 8,448 reproduced W48's saved greedy rows exactly on all five prompts, over every
  position it generated (673, 1,024, 1,024, 1,018, 1,024). The difference therefore comes from the DSpark launch,
  not from the shorter window or the smaller KV budget.
- I did not look for the cause. No logprobs were requested, so I cannot say whether the differing positions are
  near-ties.
- After each divergence the two launches generate different text. The speed ratios above compare the same prompts,
  not the same continuations.

## Memory

- DSpark used 1,036 MiB more per card than the non-speculative launch at the same settings (12,992 against 11,956
  on card 0). It adds a thirteenth KV group; the engine warned `Add 7 padding layers, may waste at most 350.00% KV
  cache memory` for it. KV capacity fell from 14,958 to 12,888 tokens.
- DSpark's graph capture finished this time (35 piecewise, 16 full and 16 speculator graphs, 0.98 GiB).
- Adding back the 3,433 MiB between the two KV budgets puts DSpark at about 16,425 MiB per card at the frozen
  `KV_BYTES`, above the 16,380 MiB card. That agrees with W55's out-of-memory failure, and is my arithmetic.

## Restore and guardrails

- `serve-agent` is restored and verified by the window tool at exit and again by a separate read-only snapshot at
  11:20Z: invocation `9bfc60d377464b868220eaf17a60c21b` (was `939668a7...`), argv equal to the frozen argv, six
  patch digests equal (`44b45324, 681e1565, 3ba8086f, 72f5c715, e680f4f8, 2747daaf`), config
  `f3c768c15eae4624f294f377dcd75c9ceb9413a9d7b6c41249f4f8c7f347aade`, `max_model_len` 262144, KV line
  `277,692 tokens, Maximum concurrency for 262,144 tokens per request: 1.06x`, zero running and zero waiting
  requests, `d-probe` inactive. Startup peak 15,130 / 15,146 MiB.
- seat-235ed3 and seat-0e3257 read `done` at all 7 boundary checks from entry to exit and again afterwards; no live `lm-*` or `series-*`
  terminal; no GPU compute process before each launch. I typed into none of them and sent nothing to
  `inkling-relay`.
- Requests sent: the ten completions above, plus `/v1/models`, `/health` and `/metrics` reads. No request went to
  the restored frozen launch other than those reads.

Evidence: `/models/results/d-diag.yuEjxA` in `gpu-workbench` (staged from `8fb8139`, 72 files). Each record holds
the output token IDs, the timings, the counters before and after each request, the argv and the effective config.

| File | SHA-256 |
|---|---|
| `operator.log` | `fa2d3a062e4b6458023eb537b72ac95f3ec3cb8039c34d5bf1983c5326f501eb` |
| `window-entry.json` | `aadfcbc4acc554857926a46a3d5174ad142f22e275383e659586b918d4f4e3c9` |
| `nospec-8448.json` | `ef0882e85548fd1edfbac9bb391b3da31200381232e7f80bcf703b1704af1174` |
| `nospec-8448.serve.log` | `12c613372de02d66074feba4ec6902f17ef67334bbe153aa7d277e5715dca759` |
| `dspark-8448.json` | `ae9292ab8e1286ea3bc492b6e0ee9a25b05d61dd2f24f84e5f7bc82576203038` |
| `dspark-8448.serve.log` | `661e34085899744d8ba60880fa872469b9eea2611011fe964eaa0a8e660b3273` |
| `frozen.json` | `1b324418b0c6fa07f13b1d3bdb2a327fe29a1100bab62042de45e4a4969c4286` |

## Limits of these numbers

- One attempt per prompt per launch, single stream, prompts under 160 tokens, at most 1,024 output tokens. Nothing
  here says how acceptance or speed behave at long context or under an agent's workload.
- DSpark's decode time may start after a first step that emits more than one token, so its tokens/s is understated
  by under 1%.
- Both launches logged Triton JIT compilations at the start of their first requests. They fall at request start;
  whether any of that time landed inside the decode interval of `intervals` I did not check.
- The engine warned on the DSpark launch that `max_num_scheduled_tokens` stays 1,024 with speculative decoding and
  "may lead to suboptimal performance". The brief froze that setting, so I did not change it.

## Tooling

| Change | Where |
|---|---|
| Plan for this window: two diagnostic launches, then the frozen launch restored without the admission request | `tools/equivalence/arms/dspark-diag-window.json` |
| `--plan`; per-request engine timings; the counters before and after each request; token and speed comparison with an earlier launch (`compare_with`); `"admission": false` on the frozen step | `tools/equivalence/probe.py` |
| `diag` mode (stage and window) | `tools/equivalence/window-d.py` |

`runtime.py`, `gate.py` and `window.py` are untouched (their gate/1 digests still match). Tests: 73 in
`tools/equivalence` and 21 in `fixture-v2` pass on the build host (1 existing skip); the 52 arm, capacity, greedy,
probe and window tests also pass on the workbench's CPython 3.12. No Go code changed.

## Deviations and leftovers

- **The exit did not send the 262,080-token admission request** that W55's frozen step sent. The brief asks for the
  restore and its verification only, so the frozen step restores, verifies and reads the queue.
- The records keep the label text "diagnostic (lead ruling 1), no timing; not a D arm" from the W55 tool. Timing
  was recorded here, as the brief asks; the "not a D arm" part holds.
- Leftover in `/models/results`: `d-diag.yuEjxA` (the evidence). Nothing was deleted or moved.
