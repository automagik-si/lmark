# RFC-0059: DSpark at 262,144 tokens as a new system row

- **Status:** Accepted (2026-11-30)
- **Version:** lmark/0.2 "Fast and stable"
- **Prerequisites:** RFC-0006, RFC-0009, RFC-0010, RFC-0058
- **Owner decision:** 2026-11-30, "go" on the lead's proposal: open this RFC, probe route A and route B (including
  `INKLING_CONV_TAIL=1` in probes), pick the route that fits 262,144, re-gate it, then time it as a new system.

## Summary

RFC-0058 D found no timeable serving change at 262,144 tokens on two RTX 4060 Ti 16 GB cards. DSpark (the
checkpoint's own 7-token drafter) decodes 1.49x as fast at short context (W56) but does not reproduce the target's
greedy output and does not fit in VRAM at 262,144. This RFC makes it fit, checks its quality, and times task 1 on it
as a **new system row**, compared with series B as one system against another.

## Evidence it starts from

- W55 probe window: DSpark at 262,144 with the frozen `KV_BYTES=5600000000` is refused (needs about 670 more 1 MiB
  KV pages; maximum length 241,088). At 8,448 with the frozen `KV_BYTES` it runs out of VRAM at CUDA graph 26 of 35.
- W56 diagnostic (`MAX_LEN=8448 KV_BYTES=2000000000`): decode 1.49x (1.25 to 1.72), acceptance 33.2%, 2.33 accepted
  per draft; greedy output diverges on all five prompts (first at 97 to 313); DSpark adds about 1,036 MiB per card,
  so it would need about 16,425 of 16,380 MiB at the frozen `KV_BYTES`.
- The shortage is VRAM. CPU RAM does not help: KV offload boots but cannot raise one request's capacity (W55).

## Specification

### 1. Two memory routes, probed without timing

Both keep BF16 KV, TP 2 + EP 2, `MAX_LEN=262144`, the same checkpoint, patches and DSpark config
(`num_speculative_tokens` 7, `draft_sample_method` probabilistic). Each changes only what it names.

- **Route A, no patch change.** Lower `MAX_SEQS` (16 today) so fewer CUDA graphs and less activation memory are
  reserved, and raise `KV_BYTES` until 262,144 plus the draft group fits (about 6.0e9 by the W55 arithmetic). The
  probe tries the largest `MAX_SEQS` that fits, down to 1.
- **Route B, conv-tail.** `INKLING_CONV_TAIL=1` (the sixth pinned patch, already in the stack, off today): each of the
  six conv-state KV groups keeps 4 pages instead of 130, freeing about 756 pages per request. Lower `KV_BYTES` just
  enough that the card fits (about 5.2e9 by the arithmetic) while 262,144 plus the draft group still fits.

Each probe records: the startup KV line (tokens >= 262,144 and concurrency >= 1.00x), peak VRAM per card, argv and
unit environment, one full-length admission request (the pinned 262,080-token prompt, 32 output tokens, 0
preemptions, 0 OOM), and the five W56 short prompts for acceptance and decode speed against W56's numbers. A route
fits when all of that passes with at least 150 MiB VRAM headroom per card. **Choice:** route A if it fits (it changes
no kernel path), else route B; if neither fits, the RFC closes with that result.

### 2. Quality gate for the chosen route

DSpark's output is not the target's (W56), so the row is judged on quality, not identity:

- **gate/3 (a)** teacher-forced logits on the chosen launch against the frozen Q8 reference and Q4 control (bars
  unchanged). Route B must pass it; it is the check that conv-tail did not change the target model's numerics.
- **fixture-v2** (8 tasks x 5 seeds, sampled, the pre-registered NVFP4 bars: pass rate, loop and cap rates, adverse
  difference bounds against the frozen Q8 baseline) on the full chosen launch with DSpark on. Probabilistic draft
  sampling is meant to preserve the target's distribution; this is the measured check.
- Route B only: one long-context prefix-cache check, a second request sharing a 150,000-token prefix with the first,
  whose output on the cached path matches the uncached path to the same tolerance gate/3 uses.

A failed gate closes the route; the other route may then be probed and gated once.

### 3. Timed series

- New system file `systems/omp-19.2.1_inkling-2-mini_nvfp4-dspark_think-high.json` (or the name the registry
  derives), added as one commit on top of the pinned runner `e3f4499`; both commits and the runner binary's SHA-256
  are recorded.
- N >= 3 completed, app-gated think-high task-1 runs (target 5 attempts), one engine instance started for the series
  with a cold prefix cache, the same runner, harness, profile and jail as series B. Report median, MAD, min, max,
  output-token median and gate pass rate, next to series B (median 10,346.3 s, MAD 1,043.6 s).
- Labels: RFC-0058's mandatory D label sentence, plus "DSpark new system row; greedy check failed (W56)"; and the
  route (`rfc0059_route=A` or `B`).
- RFC-0010 stability for this row only if its median beats series B's by more than the larger MAD.

### 4. Guardrails (every window)

One GPU workload at a time; the owner's terminals seat-235ed3 and seat-0e3257 idle or done at entry; no live `lm-*` terminal from
another run; lmark launches run as their own unit inside gpu-workbench; at exit the owner's frozen `serve-agent`
launch is restored and verified (argv, six patch digests, config, 262,144, KV line). The owner's daily engine
configuration does not change under this RFC; adopting the DSpark row for daily use would be his separate decision.

## What ships it

The probe result for both routes, the chosen route's gate results, and either a timed series with its comparison to
series B or a recorded reason why DSpark cannot run at 262,144 on this hardware.

## Comparability note

A DSpark row is a different system from series B: its output differs from the target's greedy output, and route B
changes the KV layout. Times compare system against system, never as an RFC-0009 tuning verdict.
