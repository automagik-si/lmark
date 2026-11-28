# RFC-0010: Stability bar

- **Status:** Draft (stub)
- **Version:** lmark/0.2 "Fast and stable"
- **Prerequisites:** RFC-0006

## Summary

What "stable" means for the owner's "fast and stable" bar: consecutive gated runs with no infra event, a measured
spread, and one soak run near 256k.

## Scope (council)

"N>=3 consecutive gated runs with 0 crashes, OOMs, preemptions and relay drops; the coefficient of variation of
wall time and the worst-to-best ratio; one soak run near 256k. An omp or engine upgrade starts a new speed series."
(Synthesis, 0.2.)

Lens detail to carry into the full RFC:

- Architecture: the worst-to-best ratio is "in the spirit of 3DMark's frame rate stability", with "an infra-failure
  count of 0".
- Unmeasured: whether the patched vLLM nightly stays up through a multi-hour run near 262,144 tokens with 1.06x
  concurrency and about 1 GB free per card, and what omp does when the incus-exec relay drops mid-stream.
- Unmeasured: whether the inference host's state stays stable for a whole campaign (driver pack, shared
  containers, pending OS work).

## Dissent

- **delivery** is stricter on N and different on preemptions: "RFC-008 Stability bar (needs 005): N≥5 runs with 0
  server crashes or OOMs, preemptions reported, CV and p90 of wall time, and a soak run."
- **dissent**: "S-4: stability means 3 consecutive real runs with 0 preemptions, engine restarts and relay drops."
- **product**: "Stability means zero crashes or preemptions and a stated spread limit."

## To be specified

The spread limit, the soak-run definition (context size, duration), how a series starts and ends, ship evidence and
the comparability note.

## References

- Synthesis: Conditions, 0.2 RFC-0010; Evidence gaps (stack stability near 256k; host state).
- Lenses: architecture (RFC-0008 of its numbering, stability), delivery (RFC-008), product (RFC-0010), dissent
  (S-4).
- Prior art: §2 3DMark stress test (Frame Rate Stability = worst loop / best loop).
