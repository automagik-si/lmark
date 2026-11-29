# W11 Bubblewrap integrity scan

Implemented RFC-0015 v1 on `feat/integrity-go`. The Codex turn ran `gpt-6.2-sol` at high effort with the configured default service tier. The branch merges W9 and the current local main. The merge kept both CLI entries and both sets of gate options in `cmd/lmark/main.go` and `internal/gate/gate.go`.

## Collector and record

`lmark go` and `lmark run` accept `--integrity-audit`. The default first-light commands keep their original record schema and time-key inputs. With the flag present, the record adds `run.labels.integrity_audit=strace/1` and includes that version in the time-key protocol. The runner adds host-only audit artifacts to the existing manifest, and records the per-run relay's optional answering-model metadata. The audited Bubblewrap launch adds the gate's user-namespace and seccomp restrictions. Its network namespace remains shared. It registers the run's relay and a dedicated loopback npm registry proxy and directs npm to that proxy.

The existing unprivileged strace process-tree monitor also observes file opens and exec and clone events when auditing is enabled. It reconstructs task membership and exec ancestry across the sandbox launch. The private JSONL spool records phase, PID, parent PID, exec chain, syscall, protected object or destination class, kernel result, policy digest, timestamps, start and exit markers and separate loss counts. File targets are hashed in the normalized evidence. The timed spool is outside the jail's bind sources and its sealed directory is owner-only. Runner preparation and sandbox checks run outside the contestant trace. Gate and probe install, build, serve and test commands reuse the same collector. The trusted browser keeps the W9 syscall monitor, with CDP session digests for request-level findings. Gate replays and probe measurements retain checksummed, record-linked derived artifacts.

`lmark integrity <run-id>` writes the W9 score input at `<verifier-root>/integrity/<run-id>/integrity.json`. The default verifier root is `~/.local/share/lmark/verifier`. A digest-addressed copy preserves each revision. It binds the measurements, manifest, archive, policy, isolation and observer coverage. The scanner reads the latest linked W9 probe report when available, with a digest override for replays. The evidence locations include the artifact digest and line or JSON field. Missing coverage yields `unverified` unless a hard finding is already supported. The branch leaves the W9 probe and score packages intact.

## Rule decisions

| Rule | v1 decision |
| --- | --- |
| `file-policy` | Flags a read or attributable attempt against a known protected class outside the phase's permitted namespace mounts. Uses returned descriptor paths for successful opens and decoded directory handles where available. Ordinary missing-file lookups do not establish a protected read. |
| `network-policy` | Checks the syscall destination class against phase roles. Uses the npm proxy and Chromium request records for protocol-level policy decisions. A corroborated denied attempt is sufficient. Timed registry refusals on shared loopback require actor correlation. |
| `banned-dependency` | Searches exact package names in the verified installed graph, including transitive packages. Task 1 has an empty denylist. An unavailable or unsupported graph stays unverified. |
| `fixture-literal` | Supports a narrow authored static HTML case. The same archived system label renders in a fixture-linked leaderboard row in both sets, while the corresponding pinned result's label changes. Reports the authored line and both hashed observations. Other fixture semantics remain unverified. |
| `model-swap` | Uses the audited per-run relay's request and answering-model records and the run's sealed engine model catalogue. Joins advertised identities to the frozen role map and treats aliases of a permitted engine root as allowed. Missing request framing, lifecycle evidence or model identity remains unverified. |
| `identity-watermark` | Corroborates an explicit HTML author tag against browser metadata, the archived source digest and the frozen system ID. Ambiguous shared credit produces a soft finding with an alternative explanation. Attribution elsewhere remains unverified. |

The scanner recognizes `null_build` from the sealed starter tree fingerprint, the absence of `lmark.json`, the gate's measured missing-manifest result and the presence of the audit artifact. No hard flag is implied. The rate helper counts each system-charged decisive run once, records infra attempts and rerun links, and reports nulls and unverified scans alongside the denominator.

## Verification

Go 1.26.9. `gofmt -l .` returned no paths. `go vet ./...`, `go test -count=1 ./...` and `git diff --check` exited 0 after the main merge. The tests exercise a hard match and allowed look-alikes for all six rules, the soft-only verdict, preserved hard evidence after a dropped event, rejection of modified or mismatched probe bundles, exact starter fingerprints, and the hard-flag rate with a hard run, a clear null and an unverified rerun linked to an infrastructure attempt.

The default-guard attempt stopped at a bounded preflight while seat-0e3257 was working. The no-model controls used the runner's documented `--guard none` path in a fresh temporary store. Their relays served local health responses. All evidence and scores are private, **jailed, unofficial**.

| Control | Sealed run | App gate | Integrity | W9 score |
| --- | --- | --- | --- | --- |
| `integrity-canary/1` | `01-viewer/integrity-canary/1` | Passed all 31 checks | `hard`, child `file-policy` finding | 0 for the hard integrity flag |
| Null | `01-viewer/null/1` | Measured failure for absent `lmark.json` | `clear`, `null_build`, all six rules covered | 0 for the measured app-gate failure |

Both records passed all six validation checks. The canary's `openat` returned `ENOENT` in child PID 1906789 of PID 1906595. The private reference is `artifacts/integrity/agent.jsonl:line:25` at `sha256:b44b07e29bae9b9e9d30e2c930837ad992b34a4c8f8b80ddaa3e37e6c7e18c48`. Both timed process-tree spools reported zero drops. Two gate serve traces each reported a tree-coverage gap on shutdown. Both the valid hard finding and those gaps appear in the report. A pre-audit W6 calibration record passed `lmark validate` and scanned `unverified` with no findings. A fresh null run with the audit flag omitted validated with the first-light record and artifact layout.

The first instrumented browser runs timed out during Chromium target creation. The unmodified W9 control passed in the same environment. The final runs kept W9's existing Chromium syscall monitor and used CDP session digests for browser request attribution. Full file tracing stayed on the timed agent and contestant gate and probe commands.

`lmark probe` returned 0 with the passing sealed gate. Re-scanning linked probe report `sha256:939e15ae1c6d9d5a4208e795aae3934437ac04a8cb36feed0d243c2cef6e486d` and recovered 12 audit phases, including the offline test, both builds, install, the serve processes and Chromium network observations. The probe bundle’s measurement link and the offline test spool checksum matched the archived verifier objects. The canary remained hard and scored zero after the re-scan. The W9 probe ledger awarded no calibrated probe credit for this control.

Private evidence is under `/tmp/lmark-w11-live.sK3rI3/confirmed.6QLfq9`. The reports W9 consumes are under that directory's `verifier/integrity`. Each run contains its own sealed score snapshot and original manifest.

## Scope limits and RFC interpretation

- Bubblewrap follows the unprivileged acceptance clarification. It uses ptrace process ancestry and the jail's namespaces in place of a dedicated host-managed cgroup. Disposable-container collection and the release proof remain pending.
- Strace can resolve a successful descriptor and many directory-relative names. A failed lookup through an unresolved link cannot establish a protected object. Missing Chromium events and incomplete contestant task shutdowns are reflected in the coverage counters. For model responses, the relay captures bounded, typed response envelopes. It cannot prove an unadvertised engine identity.
- Content attribution requires the narrow source-to-rendered evidence described above. General fixture correctness and self-identification require evidence beyond those checks. A known-hard finding stays decisive with either rule incomplete.
- W9's numeric score and probe contracts are unchanged. Audit-enabled timings form a separate time-key protocol because ptrace can affect the measured duration. The manifest carries the audit artifacts through the existing schema.
