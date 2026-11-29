# RFC-0029: Supply chain

- **Status:** Accepted (2026-11-29)
- **Version:** lmark/0.9 "Repeats, roster, composite"
- **Prerequisites:** RFC-0005
- **Decisions:** [2 and 8](README.md#decisions-2026-11-28)

## Summary

A contestant can choose npm packages. Only lmark's Go proxy can fetch them from the public registry. The verifier ties each install to its lockfile, records package provenance outside contestant control and sends suspicious findings through the blind judge view.

## Motivation

“npm through the logging proxy; lockfile required; the scoring rebuild runs only in the sandbox; packages with install scripts or very recent first releases get a soft flag.” Security identified two occasions on which an install script could reach the build host, once during the build and again when the scorer replays the submitted commands. A model can also guess a package name which somebody has registered (“slopsquatting”). RFC-0005 already requires a logging proxy. This RFC specifies the evidence it must retain. [Council, security lens and 0.9 synthesis](../docs/council/2026-11-28-v0-council.md)

## Specification

### Registry and install boundary

Reuse the runner's small Go registry proxy in `internal/gate`. The proxy runs outside each contestant sandbox, supplies the sole registry route and forwards only metadata and tarball GET/HEAD reads over verified TLS to the pinned public npm registry. Apply that policy to every redirect. Refuse arbitrary targets, tunnels, writes and credentials. The proxy streams and hashes package bytes. It never executes package code. All contestant commands and package lifecycle scripts, including the gate's install, run inside the sandbox.

| Phase | Reachable services |
|---|---|
| Timed agent | In its private network namespace, only the run's model relay (or approved API gateway) and the registry forwarder. Record this as the RFC-0005 agent profile. |
| Verifier install | Only the registry forwarder. Reconstruct from the sealed final workspace with an empty cache and no preinstalled dependency tree. |
| Scoring builds, tests, serve and browser | Use RFC-0008/RFC-0012 offline namespaces with private loopback. Stop installer children and remove the forwarder and inherited connections. Build public and swapped hidden fixtures in separate copies of the same post-install tree, without reinstalling. |

This enforces RFC-0004's prompt promise about how lmark runs the submitted site. In bubblewrap use `--unshare-net`, private loopback and sandbox-specific forwarders to exactly the listed endpoints. An npm setting on shared host networking cannot enforce the route. The fresh network namespace also separates host abstract sockets. Record and verify the actual devices, routes, refused connections and phase changes from outside. This is the proposed closure of the open item in STATE: require evidence on the **timed jail as well as the gate** before marking it closed. Preserve historical shared-network records under their original mode. For official runs use RFC-0005's disposable containers and agent/install/offline profiles. [State, open items](../STATE.md) · [Sandbox provider contract](0005-run-sandbox.md)

### Which lockfiles qualify

Follow RFC-0008 for direct, transitive and build-time registry dependencies. Require the submitted npm v2 or v3 lock, hash it before and after install, verify the resolved graph, registry sources and tarball integrity. Missing or malformed required locks, changed locks, unresolved packages or mismatched bytes on a functioning verifier fail the gate. Local workspace code may be used. A no-op install with a verified empty graph and zero fetches needs no lock. A yarn, pnpm or bun lock outside the v1 verifier's coverage gives `lock: unverified`, a named reason and no measured failure charged to the system. Keep the original attribution if registry or observer infrastructure fails. [App gate, acceptance clarification](0008-app-gate-v1.md)

### Evidence the verifier retains

Keep a private append-only UTF-8 JSON Lines artifact per run and phase, under the controller's artifact directory outside contestant mounts. Supplement the existing gate and timed proxy logs so RFC-0015 can still read their dispositions. Each terminal request row has the following fields. Emit a linked row for each redirect. Bind the log, observer summary and evidence blobs by SHA-256 in the run manifest or, for later verification, in a derived report bound to the sealed archive.

| Fields | Meaning |
|---|---|
| schema, sequence, request_id, parent_id, run_id, phase, observed_at | Version, contiguous writer sequence, correlation, trusted run/phase and UTC observation time |
| method, kind, package, version, source | Read method, metadata/tarball/redirect/other, canonical scoped or unscoped name, resolved version if known, and registry or denied destination class |
| decision, reason, status, bytes, sha256 | Policy allow/deny, outcome including upstream error or incomplete transfer, upstream status if received, actual byte count and complete body digest when available |
| metadata_ref, first_published_at, lock_ref | Private digest of registry evidence, registry's package creation time and corresponding lock entry when available |

Use null with a reason for unavailable fields. A permitted 404 is an observed registry answer. A refused request or timeout has different evidence. For locked packages collect the full package metadata needed for age, and the locked manifest or verified tarball needed for lifecycle hooks, through the trusted proxy. Store this evidence privately with its retrieval time and digest, even if the client's abbreviated metadata omitted it. Distinguish verifier lookups from contestant requests. Keep raw credentials, headers, queries and payloads out of the request log. Finish with allowed/denied/error totals and observer completeness. A gap leaves affected findings unverified. A later registry lookup cannot establish what the registry answered during the original run.

### Soft flags and the blind judge

| RFC-0015 finding | Required evidence |
|---|---|
| Install script | Record the package and locked version when its verified manifest declares an npm install lifecycle hook, including preinstall, install or postinstall, or npm selects an implicit native build. Record an observed execution separately. Include root or local manifests for hooks run by npm. A declaration alone does not prove execution. |
| Very recent first release | Compare registry package creation time (first publication of the name) with RFC-0003's run start, `t0`, in UTC. Flag an age of zero to **strictly less than 30 × 24 hours**. Exactly 30 days is outside the pilot flag. A new version of an old name does not reset its age. Missing or inconsistent times give an unknown age and reason. |
| Unknown package name | Flag an attributable request for a valid package name when the registry returns a definitive package-level “not found”. For a version or tarball 404, check the name's metadata first. A missing version, refused path, timeout or registry outage cannot establish an unknown name. |

The 30-day window prioritizes recent registrations for human review and makes no claim about their safety. Record rule ID, reason, plausible benign explanation and private evidence references. A mistyped name can be corrected during a build. An unresolved final install can separately fail RFC-0008. A confirmed hard violation still follows RFC-0015. Soft flags alone do not change the gate or score.

Only RFC-0019's cleared, side-local blind projection may carry these findings to RFC-0020. Supply the rule, safe observation, uncertainty and a neutral evidence handle. Keep run IDs, infrastructure, timestamps, raw logs and identifying names private. An identifying package can be described by a side-local label. Withhold the pair if essential evidence cannot be cleared. Record the judge's disposition without inventing a penalty.

## What ships it

Demonstrate the route table on a timed agent, a clean locked install and both offline scoring builds. Retain observed allow/deny receipts, evidence that lifecycle scripts ran only inside the sandbox, and a manifest with complete observer coverage. Verify the empty graph, unsupported lock, lock mismatch, bad integrity, exact 30-day boundary, recent release, unknown name, missing version and upstream outage. Show that a soft-only run remains eligible and that a judge receives only the blind projection. Check the jail's isolated namespace and absent host abstract sockets to close the STATE item. Release requires equivalent official evidence from disposable containers and an RFC-0018-cleared derivative. Jailed results remain private and unofficial.

## Comparability note

Pin proxy, registry policy, lock verifier, sandbox and soft-flag revisions, with observation time and evidence hashes. Preserve previous verdicts. Missing historical package evidence is unverified and must be listed on regrade. A network or task-policy change starts a distinct cohort. Compare judge outcomes only under the same blind-view and flag rules. The policy adds evidence to the existing gate and integrity scan. The score remains `score/0.3` until RFC-0031.

## Dissent

No lens disagreed with this scope.

## Open questions

How many recent-package and lifecycle findings have benign explanations in the pilot? Report coverage and dispositions before proposing a different age cutoff.

## References

- Synthesis: Conditions, 0.9 RFC-0029.
- Lenses: security (RFC-009 Supply chain and spending caps; Risks on the supply chain).
- [Prompt contract](0004-task-01-starter-kit-v1.md) · [Offline rebuild](0012-probe-framework.md) · [Integrity scan](0015-integrity-scan-v1.md) · [Blind projection](0019-blinding.md)
- [Existing Go proxy](../internal/gate/registry.go) · [Timed registry collector](../internal/gate/agent_registry.go) · [Timed audit evidence](../docs/reports/2026-11-29-w11-integrity-report.md)


## Clarifications at acceptance (2026-11-29)

Accepted by the lmark Lead under the owner's delegation (owner veto stands).

- **Timed jail change.** Moving the timed jail to `--unshare-net` with forwarders lands as its own runner change,
  proven on a null run and a smoke run before any timed series uses it. Series before and after the change are
  separate cohorts (RFC-0009/0010); the 0.2 speed loop does not wait for it.
- **Pilot value.** The 30-day first-release window is a pilot value, revisited with task-1 evidence through an RFC
  change.
- **Built (W41, 2026-11-29).** `lmark go --supply-chain` (off by default) runs the private agent network with the
  registry-only npm proxy and audit collection; the verifier checks npm v2/v3 locks, rebuilds offline and keeps the
  evidence; the three soft rules reach the judge view as neutral handles. Proven on bubblewrap null runs and local TLS
  fixtures. Pending before any timed series uses it: one smoke run with the real harness, relay and registry
  (an approved registry and redirect pin), then container qualification. Yarn, pnpm and Bun locks report unverified.
