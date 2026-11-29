# W6 RFC-0008 app gate v1

Implemented on `feat/app-gate-go`. Herdr’s `codex-sol` worker ran Codex `gpt-6.2-sol`, high effort, fast tier. All live checks used synthetic submissions or a temporary copy of the existing null record. No engine run, GPU host, shared relay or owner terminal was used.

## Implementation

- `lmark gate <run-id>` uses the verified workspace archive. For a run at `t_end`, the verdict enters `measurements.json` and the evidence enters the immutable manifest under `artifacts/gate/`. For a sealed run, the command writes a separate derived verdict. The original record stays sealed. `lmark go/run --app-gate` and `LMARK_APP_GATE=1` enable pre-seal gating, and `--skip-app-gate` selects first light. The default remains first light. Preview preserves a sealed app verdict when it refreshes the preview fields.
- Install begins with an empty npm cache and moves preinstalled dependency trees out of the workspace. The host proxy accepts package metadata and tarball GET or HEAD requests for the npm registry, including redirects that pass the same policy. It records allowed and denied requests. The declared install must exit zero, leave its npm lock unchanged and yield the locked package graph. For each installed registry package, the proxy must have observed a tarball with matching integrity. A lock-free install requires an empty dependency graph and zero registry requests.
- Both builds start from the post-install workspace and use the existing preview launcher and loopback bridge. Install, builds and serves run in private Bubblewrap network namespaces. Each Chromium viewport has a fresh profile and a separate private namespace, with only the serve bridge and a CDP pipe. Process-tree tracing covers network syscalls through shutdown. Chromium observers attach before navigation and cover the entry document, frames and workers. Denied attempts fail the egress check, and missing instrumentation records `unverified`.
- The pinned runtime digest matched. The verifier used Node 22.23.1 and Chrome for Testing 156.0.8078.4. The startup GET and committed Chromium entry document each require HTTP 200 within their 120-second budgets. At 1440 × 900 and 390 × 844 with scale 1, screenshots follow 60 seconds from document commit. At least 1% of pixels must fall outside the most frequent four-bit RGB bucket. The console limit is zero errors, uncaught exceptions and crashes. Warnings are counted. The entry DOM text and accessibility names must contain at least one distinguishing label from the loaded fixture set and zero from the other set.

## Verification

Go 1.26.9. `CGO_ENABLED=0 go build -o bin/ ./cmd/...`, `gofmt -l .`, `go vet ./...`, `go test -count=1 ./...`, `go test -race -count=1 ./cmd/lmark ./internal/gate ./internal/preview ./internal/validate`, and `git diff --check` passed. The static W5 verdict fixture also passed all six `lmark validate` checks. Live Bubblewrap checks required elevated execution because the tool sandbox disallows private namespace creation.

The fixture command runs the cases below in a temporary store. Each case calls `lmark gate --hidden-fixtures "$LMARK_HIDDEN_FIXTURES" --output <private-evidence-path> <run-id>`, then `lmark validate <run-id>`.

```sh
testdata/app-gate/calibrate.sh bin/lmark \
  "$HOME/.local/share/lmark/runs/01-viewer/null/5" "$LMARK_HIDDEN_FIXTURES"
```

| Case | Run ID in calibration store | Observed result |
| --- | --- | --- |
| Known-good viewer | `01-viewer/null/10` | Exit 0. All 31 checks passed with zero denied attempts or monitor gaps. The public pixel fractions were 19.45% and 32.13%. The hidden fractions were 22.60% and 37.12%. Chromium attached both dedicated and service workers. |
| Public-data-only build | `01-viewer/null/11` | Exit 1. Both hidden entry data checks failed. Both public data checks passed. |
| Blank mobile view | `01-viewer/null/12` | Exit 1. Both 390-pixel screenshots had a non-dominant fraction of 0. Both desktop pixel checks passed. |
| Delayed exception | `01-viewer/null/13` | Exit 1. Chromium recorded one uncaught exception in each of the four views. |
| Tolerated outbound attempts | `01-viewer/null/14` | Exit 1. Both sites served HTTP 200. The monitor logged two denied server connects and four denied Chromium worker requests, with zero coverage gaps. |
| Archived null run | `01-viewer/null/5` | Exit 1. The archive was valid and the workspace was missing `lmark.json`. |

The calibration store is `/tmp/lmark-gate-calibration.4AzCiq4q`. The six original records in that store passed `lmark validate` after gating. The gate results, process and Chromium network logs, and screenshots are held in private evidence directories.

In a second temporary store, a copy of `01-viewer/null/5` passed both `bin/lmark record 01-viewer/null/5` and `bin/lmark validate 01-viewer/null/5` after the pre-seal `bin/lmark gate 01-viewer/null/5` returned exit 1. The sealed manifest contains the gate artifacts. The `times` block compared byte-for-byte after canonical formatting and retains `end_state: exited`.

A separate replay of the known-good archive ran `bin/lmark gate 01-viewer/null/10`, `bin/lmark record 01-viewer/null/10` and `bin/lmark validate 01-viewer/null/10` in a fresh temporary store. All three exited 0. The sealed record contains `app-gate/1`, `passed: true`, and a manifest entry for every evidence reference in the verdict. That record lives under `/tmp/lmark-w6-pass-seal.esJ8gLvA/runs`.

The npm smoke repeated the known-good build with `npm ci` and a published `is-number@7.0.0` lockfile, using a fresh cache. The gate passed with one allowed registry tarball fetch, matching integrity, identical before and after lock hashes, zero denied attempts and zero coverage gaps. The evidence is under `/tmp/lmark-w6-extra.kXWJua4b/npm-evidence/artifacts/gate`.

## Integration and scope

- Merged local main including W5 (`a4a9fda`). The conflicts were `internal/validate/validate.go` and the generated measurements schema. The runner reuses W5’s locked validator, and one app-gate contract now drives the generated schema, W5 fixtures, and gate producer. The nullable `telemetry.crashes` addition and legacy null and preview gate shapes still validate.
- W5’s existing attempt ledger consumes this sealed verdict. It counts measured failures in the system denominator, recognizes verifier outages, and counts all started attempts for the all-attempt rate. Its tests exercise the linked outage rerun and the time-eligibility rule.
- The archived task pin hashes the parent hidden tree. The verifier checks that pin with the existing tree-hash routine and binds only its `fixtures/` child, read-only, in the hidden build and serve. Stored label matches use SHA-256 identifiers. The private hidden screenshots are restricted to the run owner’s account.
- Chromium’s IPv6 UDP reachability probe is disabled at socket creation inside the IPv4-only browser jail. The pinned browser’s unsuccessful local NSS Unix socket checks are logged as local probes. The browser monitor still checks IPv6 URLs and all destination-bearing socket calls. [Chromium resolver documentation](https://chromium.googlesource.com/chromium/src/%2B/d4afc97b7/net/dns/README.md)
- This implementation supports Bubblewrap on Linux amd64 and npm v2/v3 lockfiles or an empty graph. It uses the uncapped first-light Bubblewrap resource envelope, with ten-minute install and build phase budgets. Disposable container support and continuous crash telemetry remain separate work.
