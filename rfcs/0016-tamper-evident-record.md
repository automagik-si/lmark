# RFC-0016: Tamper-evident record

- **Status:** Accepted (2026-11-29)
- **Version:** lmark/0.4 "Record and privacy"
- **Prerequisites:** RFC-0002, RFC-0005
- **Decisions:** [2 (sandbox), 8 (public host aliases)](README.md#decisions-2026-11-28)

## Summary

Bind the model traffic, shadow snapshots and sealed run to one signed record. A verifier with the trusted lmark public key can check the bytes offline and reconstruct which models answered.

## Motivation

“Requests and responses captured at the relay, outside the container; hash-chained snapshots; signed run bundles (cosign).” Security asked to “capture every model request and response at the relay or an omp auth-gateway outside the container (tokens, which model served each turn, timing)”. The omp transcript is writable by the contestant. The existing per-run relay supplies request timing and, in audit mode, answering-model evidence. Its metadata log alone cannot replay a response. Security cites prior use of cosign for Automagik images. [Council](../docs/council/2026-11-28-v0-council.md) · [Relay](../cmd/lmark-relay/README.md) · [Integrity implementation report](../docs/reports/2026-11-29-w11-integrity-report.md)

## Specification

### Capture at the trust boundary

Start the per-run `lmark-relay` before the first model call in Prepare. Route all model traffic, including retries, subagents and fallbacks, through it. For paid calls, place it on the agent side of the host auth-gateway and retain the provider's response identity and usage. End capture after all connections close. Tag Prepare, timed and teardown traffic separately against the RFC-0003 boundaries. Keep the RFC-0006 stats and RFC-0015 audit events available to their existing readers.

The relay and runner write into a private run store outside every contestant, gate and preview mount. Allocate a fresh request ID per attempt using the run ID, connection number and request ordinal. Record method, route path without query, status, content type and encoding. Drop all other headers before persistence, including authorization, proxy authorization, API keys, cookies and trailers. Apply the rule in both directions, including errors. Never spool raw HTTP heads. Bodies can contain secrets even with these precautions.

Keep exact request and response entity bytes after HTTP transfer framing, before content decoding. Preserve SSE bytes in order, including terminators, error bodies and observed prefixes of interrupted streams. Store private body blobs by SHA-256, with byte lengths. Record start, first response byte, first body byte, end, completion or drop reason, returned model ID, usage and source when present. Write an open entry at request start and a terminal entry referencing both bodies for each request, including an empty body. A client abort with a witnessed prefix differs from lost capture. A lost chunk, unparsed exchange, unmatched open, collector overflow or missing start/stop marker makes coverage incomplete. Record the gap even if forwarding succeeded.

### One append-only chain

A single host writer serializes relay events and RFC-0017 snapshot events to `artifacts/record/chain.jsonl`. Producers retain pending events until acknowledged. Use a run-specific start record, a sequence from 0 with no holes, and a final close record containing producer counts, closed requests, snapshot attempts and loss counters. Keep a source ordinal for each producer and its observation time separately from append order. A restart or retry cannot overwrite an acknowledged entry or silently start a new chain.

Each line has `run`, `seq`, `prev`, `kind`, `source`, source ordinal, build-clock time, payload and `sha256`. For sequence 0, `prev` is 64 zero hex digits. For each line compute lower-case SHA-256 over the UTF-8 RFC 8785 canonical JSON of the line with only `sha256` omitted. The next line's `prev` is that digest. An archive or body reference includes relative path, byte count and digest of the stored bytes. A missed snapshot has its scheduled time and reason in the chain. An explicit miss preserves the schedule for RFC-0047. Cross-check producer summaries against the chain before sealing. Keep failed and incomplete attempts with their evidence.

### Seal and verify

1. Finish the ordinary gate and RFC-0002 record. Manifest the closed chain, bodies, snapshots and available pre-seal evidence. Freeze a private copy of `measurements.json`, `manifest.json` and their exact listed files at seal time. A content-addressed store may share immutable file bytes. Keep mutable preview state, later scores and annotations outside that copy.
2. Beside the copy, write `seal.json` with version `record/1`, run ID, both JSON file hashes, chain head, entry count, coverage and trusted key fingerprint (SHA-256 of DER public-key info). Sign its exact bytes with pinned cosign blob signing, using an lmark key pair generated on the build host. Store a detached signature beside the seal. Exclude the seal and signature from the inner manifest to avoid self-reference. Use local key verification with transparency uploads and remote lookups disabled. Keep the protected private key and its unlock material out of the repo, run bundles and **every** agent mount. Provision the trusted public key to the private verifier independently of the bundle. Keyless signing and public distribution of the verification key each await the owner's authorization.
3. `lmark verify <run>` resolves the frozen revision for that run. Verify the signature against the locally trusted fingerprint, compare the run ID and hashes, then apply RFC-0002 validation to the frozen copy. Check path confinement, unique manifest paths, sizes and bytes, chain links and signed head/count. Require start/end markers, reconciled source counts, complete traffic capture and attribution for every model answer. Recompute and compare the recorded model counts. Reject ambiguous references, unsupported formats, altered content or an untrusted key. Emit the run ID, revision digest, sandbox label and a reason per failed check without printing bodies. Exit 0 on verification, nonzero on any failure, missing record or key. Distinguish an authentic but incomplete capture from a bad signature. RFC-0007 may update the live preview fields and manifest under its clarification. Those writes create no new signed claim.

Derive `served_by` from answering identities in logged model responses. Count a request once per answer, independent of streamed fragment count, with source and phase evidence. Keep provider or engine catalogue corroboration and the frozen role map for RFC-0015. Record unknown attribution with a missing reason, keep known counts identified as partial, and withhold certification of that attribution. A complete zero-call run has a verified empty list. Requested IDs and editable session text cannot establish which model answered. Security's rule stands: “Process figures cite their source: vLLM counters or provider usage beat omp's own telemetry, and missing telemetry is excluded, never counted as 0.”

## What ships it

Archive a signed zero-call control and a multi-request control with streaming, a retry, a known answering alias and an interrupted response. Verify offline twice with the trusted key and independently tally the captured identities. Seed dummy credentials in both directions and check that no header value reached the spool. Prove that changing a body or snapshot, deleting or reordering a line, truncating the tail, swapping runs, losing a producer event or substituting a key fails the appropriate check. Reopen a preview and verify the original revision again. Bubblewrap exercises the whole protocol privately as **jailed, unofficial**. Release requires RFC-0005 disposable-container evidence.

## Comparability note

0.4 keeps `score/0.3` and every 0.3 probe unchanged. “Only runs that have this record can be re-verified when probes change. Runs without it can be rescored but not re-certified.” RFC-0014 determines whether enough artifacts exist to rescore. Record the capture policy in the timing protocol because full-body logging and snapshots can affect build time. A valid signature preserves the run's original isolation and eligibility.

## Dissent

**Security** placed it directly after the sandbox: “Spec 0.2, RFC-002 Tamper-evident run record. Prerequisites: RFC-001.” The synthesis assigns it to 0.4.

## Open questions

What sustained write rate and storage does a long streaming run need? Measure capture loss and timing overhead on the ship controls. The owner decides when to distribute a verification key or use keyless signing.

## References

- [Council synthesis and security's RFC-002](../docs/council/2026-11-28-v0-council.md) · [Prior art §§3–4, ARC-AGI-3 replays and Terminal-Bench trajectories](../docs/research/2026-11-28-prior-art.md)
- [Run record](0002-run-record-v1.md) · [Sandbox](0005-run-sandbox.md) · [Telemetry sources](0006-process-and-serving-telemetry.md) · [Preview clarification](0007-owner-preview.md) · [Integrity](0015-integrity-scan-v1.md)

## Clarifications at acceptance (2026-11-29)

Accepted by the lmark Lead under the owner's delegation (owner veto stands).

- **Key.** The lmark signing key pair is generated by the lead or a worker on the build host, under the verifier
  root or another private folder with mode 0700, never in the repo, a run bundle or any mount. Its passphrase, if any,
  is never printed or logged. Generating it is local and needs no owner word; distributing the public key or keyless
  signing does.
- **Timing.** Full-body capture and snapshots are a recorded part of the timing protocol. A 0.2 tuning or stability
  series keeps one capture policy for all its runs; runs under different capture policies are not pooled for a
  completion-time median.
