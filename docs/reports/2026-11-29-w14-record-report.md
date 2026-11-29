# W14 private run records and shadow snapshots

Branch `feat/record-go`. Worker launch settings were `gpt-6.2-sol`, high reasoning effort, fast tier.

## Record and verifier

- `lmark go --record` and `lmark prepare --record` enable capture before the relay accepts traffic in Prepare. The split `lmark run` inherits the policy and rejects late opt-in. The measurement label enters `time_key`. The flag-off control produced the same system and config keys as the recorded zero-call control, and a different time key.
- The relay writes the observed request and response entities, including empty entities, HTTP errors, compressed SSE and interrupted prefixes. Its record headers are limited to content type and encoding in each direction. It strips query strings and drops raw heads and trailers. Body files use SHA-256 addresses and private permissions. Existing relay telemetry and integrity audit readers keep their event and statistics inputs.
- Both producers write private, synchronized outboxes. One host writer locks, drains and reconciles them after the relay and snapshot producer stop. It publishes the RFC 8785 chain atomically and retains the outboxes. The chain carries source ordinals and observation times independently of append sequence. Missing stop receipts, producer sequence gaps, unparsed traffic, unmatched attempts and runner-observed relay restarts prevent traffic certification. A witnessed interruption can have complete capture of the observed bytes. `served_by` counts relay response identities once per request and keeps known counts when other evidence is missing.
- The verifier freezes the ordinary measurement and manifest files and their exact listed artifacts. The signing key is encrypted, with its unlock material and the independently trusted public key held under the mode-0700 verifier root. Cosign runs in a dedicated network namespace with explicit empty Sigstore service lists and trust metadata. An exploratory dummy sign probe without the explicit trust root opened network sockets. The final implementation has network isolation and no configured transparency upload.
- `lmark verify [--verifier-root DIR] <run-id>` emits one JSON object with `run`, `revision`, `sandbox`, `reasons` and `seal_sha256`. Both digests identify the exact seal bytes and use `sha256:<hex>`. Exit 0 requires an empty list of reasons. The verifier checks local trust, signature, run identity, confined manifest paths and bytes, chain structure and references, coverage, attribution counts and the RFC-0002 checks. The original revision stays separate from the owner preview.

## Shadow snapshot mechanism

The runner takes a confined tar view between two matching workspace walks and checks an inotify watch set for changes or overflow across the copy. It checks path, identity, mode, metadata and file bytes, and rejects escaping links. Untracked files, lockfiles and executable modes remain in the archive. All `node_modules`, VCS internals and the omp profile are excluded. Temporary tar files and compressed objects are kept under the private run store. Compression begins after the timed boundary.

Delivery binds the baseline to the verified starter tree before sending the prompt. A monotonic schedule starts at session `t0` and preserves each 600-second slot, including explicit misses. The ledger records delivery and end UTC/monotonic pairs, the signed delivery-to-`t0` offset, scheduled and actual observations, copy and compression durations, and the ending wall-clock boundary. The final view requires an executor exit that establishes `t_end` and a stable tree with no retained entry changed later. Session- or watchdog-derived ends get an explicit final miss when the executor exit cannot establish that earlier state. The ledger records change-log availability and discrepancies for adjacent verified snapshots with alignable logs. A snapshot interval cannot reveal the order of edits within it.

The shipped controls are **jailed, unofficial**. `testdata/record/control.sh` runs them through the regular runner and checks the results independently. The no-engine and no-model rules were kept. The mock upstream listened in the 18600–18699 range and the run relays kept their standard range. The controls used `--guard none`, skipped the app gate, and allowed local environment drift. The preview fixture provides its own static page and starts no external service.

## Control results

Private evidence is under `/tmp/lmark-w14-controls.mxHVof` on the build host.

| Control | Chain entries | HTTP requests | Model answers | Baseline check and copy | Baseline compression | Final check and copy | Final compression | Timed wall |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Flag off, `01-viewer/null/1` | — | — | 0 | — | — | — | — | 16 ms |
| Zero model calls, `01-viewer/null/2` | 10 | 1 | 0 | 132.6 ms | 74.5 ms | 63.7 ms | 54.0 ms | 1 ms |
| Mock traffic, `01-viewer/null/3` | 16 | 4 | 2 | 292.3 ms | — | 111.1 ms | 45.6 ms | 4 ms |

The mock control installed a small preview fixture before delivery. Its baseline records that the delivery tree differed from the verified starter. Its final snapshot was available and the signed traffic coverage was complete.

The zero-call control captured the sandbox health GET and verified an empty `served_by`. The mock control captured the health GET and three calls before `t0`. A 429 carried the exact error body, the retry streamed a chunked gzip entity including `[DONE]`, and the interrupted stream retained its observed prefix and model frame. An independent tally found two answers for the response alias. Both controls verified offline twice. The mock preview opened twice, and the original signed revision still verified after the second close. Dummy credential and query canaries were absent from the private run and frozen spools. The jailed client could not read either store.

The snapshot test restores distinct baseline, periodic and final states and checks a missed slot on an accelerated clock. It also checks excluded paths, an executable file, a relative link and rejection of an escaping link and a post-boundary state. This exercises slot accounting without a ten-minute live control. The controls measure copy and compression cost directly. Their millisecond null-agent wall times are too short to estimate steady-state relay overhead.

## Tamper controls

Every case exited 1. The verifier ran against private scratch copies except for the deliberately incomplete control sealed after loss was injected into its producer journal.

| Change | Failing check |
| --- | --- |
| Change a body blob | `manifest_artifact_mismatch` for a body |
| Change a shadow archive | `manifest_artifact_mismatch` for a snapshot |
| Delete a middle chain line | `chain_invalid` with an invalid link |
| Reorder chain lines | `chain_invalid` with an invalid link |
| Truncate the chain tail | `chain_invalid` because the close record is missing |
| Swap signed runs | `wrong_run` |
| Substitute the local trusted key | `untrusted_key_fingerprint` |
| Drop a producer event before sealing | `authentic_incomplete_capture` with producer count, source ordinal and unmatched-terminal reasons |
| Edit the signed seal | `bad_signature` |
| Replace a body with a symlink to matching bytes | `manifest_artifact_unavailable` |

## Gates and open issues

`CGO_ENABLED=0 go build -o bin/ ./cmd/...`, `go vet ./...`, `go test -count=1 ./...`, `bash -n testdata/record/control.sh` and `git diff --check` exited 0. `gofmt -l .` returned no paths. The full jailed control script exited 0. The rebuilt verifier returned the same digest for the signed mock and emitted the frozen JSON shape on a runner-context error.

Go 1.26.9, cosign v3.1.2, zstd 1.5.7. There are no new Go dependencies. Cosign v3 uses a detached Sigstore signature bundle with a local key. The outboxes drain into the immutable chain at close, so the live private evidence during a run is in the producer journals.

The mock exercises this branch's local HTTP route. A paid auth-gateway route, sustained streaming/storage measurements, and the RFC-0005 disposable-container repeat remain unverified. A hard process or host interruption before the runner reaches ordinary recording can leave private outboxes without a signed revision. The final snapshot policy deliberately records a gap when the end boundary cannot be established. RFC-0017's scripted media capture and RFC-0047's replay and gate traversal are outside the W14 brief.
