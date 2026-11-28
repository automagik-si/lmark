# RFC-0016: Tamper-evident record

- **Status:** Draft (stub)
- **Version:** lmark/0.4 "Record and privacy" (no score change)
- **Prerequisites:** RFC-0002, RFC-0005

## Summary

A run record that can be re-verified later: model traffic captured outside the container, snapshots hash-chained,
and the whole bundle signed.

## Scope (council)

"Requests and responses captured at the relay, outside the container; hash-chained snapshots; signed run bundles
(cosign)." (Synthesis, 0.4.)

Lens detail to carry into the full RFC:

- Security: "capture every model request and response at the relay or an omp auth-gateway outside the container
  (tokens, which model served each turn, timing)"; "Process figures cite their source: vLLM counters or provider
  usage beat omp's own telemetry, and missing telemetry is excluded, never counted as 0." RFC-0006 already applies
  the source rule.
- cosign is already used for Automagik images (security).
- This fills `served_by` (RFC-0002) from evidence the agent cannot write, which RFC-0015 uses to catch model swaps.

## Comparability (security lens)

"Only runs that have this record can be re-verified when probes change. Runs without it can be rescored but not
re-certified."

## Dissent

- **security** placed it at 0.2, directly after the sandbox ("Spec 0.2, RFC-002 Tamper-evident run record.
  Prerequisites: RFC-001."). The synthesis puts it at 0.4.

## To be specified

The capture format, what is redacted at capture time, the hash chain, the bundle layout and signing key handling,
the verify command, ship evidence and the comparability note.

## References

- Synthesis: Conditions, 0.4 RFC-0016.
- Lenses: security (RFC-002 Tamper-evident run record).
- Prior art: §3 ARC-AGI-3 (replays verify recordings); §4 Terminal-Bench (trajectories required).
