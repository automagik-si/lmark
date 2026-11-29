# W33 private arena rehearsal

Implemented the RFC-0021 and RFC-0022 loopback rehearsal on `feat/arena-go`. The worker launched with `gpt-6.2-sol`, high reasoning effort and fast service tier. All evidence is synthetic, private and unofficial.

## Run it locally

```sh
private=$(mktemp -d /tmp/lmark-arena.XXXXXX)
bin/lmark arena init --dir "$private"
bin/lmark arena serve --dir "$private" --port 8443
```

The trusted shell listens on HTTPS at `127.0.0.1`. A and B have separate hosts at `127.0.0.2` and `127.0.0.3`. The server creates `trust.pem` for an isolated local browser profile and writes the synthetic owner and test credentials to the mode-0600 `local-codes.json` at initialization. Two single-use local codes per person exercise login and credential recovery. They stand in for local passkey assertions in this rehearsal. The owner tier stays separate from the two synthetic test tiers. Add `--withhold-media` at initialization to exercise the pending voter view.

The frozen batch supplies four simulated gate-passing builds over two systems and eight private control pairs with three predeclared synthetic reader answers per pair. The two embedded VP8 recordings contain generated dashboard shapes. Serving requires the binary frozen at initialization. The shell exposes only the scanned brief and assignment-specific handles before commit. Each player serves two allowlisted files by digest under its own sandbox policy. The browser shell uses an expiring session cookie, a separate device cookie and per-session CSRF protection.

The private store uses one durable, immutable event per protocol transaction, a writer lock and a separate identity registry. Viewing counters survive restart while continuation tokens expire. Quality finalization drives the first, UTC day-end, closing and correction cuts. Each rehearsal directory is one private site and has its own UTC snapshot sequence. The owner can inspect dated system boards during the batch. After closing, use the private operator commands:

```sh
bin/lmark arena refit --dir "$private" --cut arena/YYYY-MM-DD/NUMBER --ledger
bin/lmark arena refit --dir "$private" --cut arena/YYYY-MM-DD/NUMBER
bin/lmark arena review --dir "$private" --receipt PRIVATE --decision hold
```

Review also accepts `revoke` and `purge`. A confirmed invalidation can generate a new cut with links back to affected snapshots. Withdrawal erases linked events, access and local codes. Scheduled retention leaves non-identifying refit inputs and snapshot receipts locally. Replay of a cut from linked events is available while its input remains in the private ledger. The retained aggregate can reproduce the fit after erasure. Restore and backup integration remain release work, and small-cell evidence stays private.

## Ship evidence

| Control | Observed result |
| --- | --- |
| TLS campaign | 24 synthetic validated people submitted 48 counted comparisons across four run pairs. The A/B order was reversed on 24 of 48. Canonical outcomes were 12 wins, 20 losses, 8 ties and 8 both-bad. All 32 completed checks passed and stayed outside the fits. The synthetic public board counted 2 comparisons and the owner board counted 0. |
| Blind view and commit | The pre-vote response contained seven allowed fields and opaque side URLs. Committed votes returned a receipt and system reveal. Concurrent identical submissions returned byte-identical receipts and accounted for one durable vote. A conflicting retry returned 409. A recovered credential kept the same person-level exposure history. |
| Server timing | Early votes returned 409, including after A reached 30 seconds with B at zero. A parallel start and repeated continuation returned 409. A hidden observation and an 11-second gap left the counter at 5 seconds. Restart preserved that credit and rejected the old continuation. |
| Quality and expiry | One wrong control purged both preceding ordinary votes. A skipped assigned check left an idle-finalized session ineligible. An unspent assignment expired after 15 minutes. |
| Rolling limit | Thirty distinct people used one synthetic browser's device cookie. Assignment 31 returned 429 with `Retry-After: 3600`. Issuance resumed when the oldest debit aged out. |
| Output boundary | The two HTTPS hosts returned exact inventoried VP8 bytes, no cookies and no CORS access. Trusted cookies stayed on the shell host. Unknown handles, wrong-host handles, traversal, modified URLs and writes returned 404. A changed asset returned 503. The output policy had `connect-src 'none'`. A simulated output-origin write and opaque-origin request returned 403 from the arena, and its cross-origin preflight returned 405. |
| Withheld media | The pending response contained the scanned brief and withholding reason. The response omitted ballot and media handles. |
| Withdrawal and retirement | Withdrawal removed the person's events and recovery code, produced a correction linked to the original and reduced the counted total to zero in its control. Time advanced to 30 days after batch close, leaving cuts and no linkable records in the test store. |
| Dated cuts | UTC day-end cut `arena/2026-11-29/000002` retained its original data and linked to correction `arena/2026-11-30/000001` after restart recovered an already recorded revocation. |
| Raw and controlled fits | In the closing synthetic cut, Alpha anchored at 1,000. Beta was **1,058.45**, with raw 95% interval **[977.64, 1,139.26]** and controlled interval **[853.95, 1,262.95]**. Both fits gave ranks 1–2. The raw run fit was estimable for all four runs. |
| Decision 5 | Pending. The raw maximum half-width was 80.81, and each system had 24 distinct people and 48 comparisons. The eligible validated pool and the 200-comparison floor were missing. |
| Replay | The closing cut `arena/2026-11-29/000003` had digest `sha256:45e5a48322da25bf8403797c43d45b215ab589ab3cac9f27afac4b76c50706f3`. The built CLI reproduced the same cut from the private ledger and from aggregate counts. `cmp` found byte-identical JSON. |

## Verification

Go `go1.26.9 linux/amd64` ran with `GOTOOLCHAIN=local`, `GOPROXY=off`, `GOSUMDB=off`, `GOMAXPROCS=4` and a writable temporary build cache. The existing Go dependencies were sufficient.

```sh
CGO_ENABLED=0 nice -n 15 go build -o bin/ ./cmd/...
nice -n 15 go vet ./...
nice -n 15 go test -count=1 ./...
CGO_ENABLED=1 nice -n 15 go test -race -count=1 ./internal/arena
LMARK_ARENA_EVIDENCE="$evidence/campaign" nice -n 15 go test -count=1 -v ./internal/arena
test -z "$(nice -n 15 gofmt -l .)"
git diff --check
```

All checks exited 0. Go printed a read-only module stat-cache notice during build. The built CLI also initialized a withheld-media batch, served the shell on a kernel-assigned loopback port with local TLS verification, and shut down on SIGTERM. The private evidence directory `/tmp/lmark-w33-evidence.I5nsEI` contains the campaign store, detailed test log and the two refit outputs.

## Remaining browser and release checks

Use an isolated browser profile and local trust anchor to verify playback and looping under the opaque-origin sandbox, direct frame navigation, sandboxed fetch and storage restrictions, actual focus and hidden-tab behavior, keyboard navigation, screen-reader labels and the private player channel across frame navigation. These remain browser checks because the host calibration job was using the browser. The HTTP suite and timing harness ran without launching a browser or the app gate.

Real media ballots stay pending until measured container recordings clear exact-byte inventory and receipt checks, frame and metadata review with the pinned decoder and OCR, recipient and brand clearance, and voter-view leakage qualification. Owner authorization is required separately for the privacy wording and publication, live sign-in provider and passkey verification, external exposure, domain and DNS, deployment, output publication, invitations and actual voter validation. Official board release and entry into a future composite also require the RFC-0023 cut evidence and authorization.
