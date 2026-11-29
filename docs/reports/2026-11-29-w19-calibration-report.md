# W19 navigation calibration and receipts

RFC-0013 calibration for Task 01. All evidence is private and **jailed, unofficial** under RFC-0005. The worker ran Codex `gpt-6.2-sol`, high reasoning effort, fast tier.

## Control index fix

The old index pinned axe-core SHA-256 `880970c081707360e64f34cea25ff91892f5bc95675b0776925b9709dd8a68bb`, which matched the verifier. The Go decoder rejected `viewer-alt-d` because `expected_gate_failures` was `[]` and the reader expects a map. The reader now wraps the JSON error and checks the axe pin after a successful decode. The regression test checks the typed error and loads the complete index with the corrected empty map.

I moved the original private index to `controls.json.before-w19` and replaced just the alt-d field with `{}`, matching alt-c and the W10 builder.

| Index | SHA-256 |
| --- | --- |
| `controls.json.before-w19` | `70b81ba32d0faca54fa3f6b77cd67dc4750809422522172383e246f4cdf614dd` |
| Corrected `controls.json` | `50dd2bcbaaf6e7b94ce9cd68fb133bd43d6c13fe31c7662a20dbf36cc11737ac` |

## Host run

Herdr terminal `seat-6db176` ran the W12 clean-room matrix in `/tmp/lmark-w19.JN4pfp`. I copied W12's verifier and run store into the scratch directory and took a private copy of the corrected index and the 12 archive-bound expectations. I checked both clean-room archive hashes against the index and used W10's sealing helper to stage `viewer-alt-c` and `viewer-alt-d` as `01-viewer/null/25` and `01-viewer/null/26`. Each passed all six validation checks. The five positives include the two independent viewers, alt-c and alt-d, and the three mandatory W10 positives.

The serial matrix used Bubblewrap and no engine. The declared serve ports were 18421 for W10, 18831 for alt-c, and 18841 for alt-d. Verification used port 18540 and the approved 18500–18599 range for forwarders.

```bash
export GOTOOLCHAIN=local CGO_ENABLED=0
export PATH="$HOME/go/pkg/mod/golang.org/toolchain@v0.0.1-go1.26.9.linux-amd64/bin:$PATH"
job=/tmp/lmark-w19.JN4pfp
export LMARK_RUN_STORE="$job/runs"
go build -o bin/ ./cmd/...
bin/lmark validate 01-viewer/null/25
bin/lmark validate 01-viewer/null/26
mapfile -t controls </tmp/lmark-w12.h6nMKx/control-args
bin/lmark probe calibrate --verifier-root "$job/verifier" \
  --control-index "$job/controls/controls.json" --empty 01-viewer/null/5 \
  --verification-port 18540 "${controls[@]}" \
  --control-run viewer-alt-c=01-viewer/null/25 \
  --control-run viewer-alt-d=01-viewer/null/26 \
  2>&1 | tee "$job/calibration-clean-room.out"
python3 tools/summarize-probe-calibration.py \
  --verifier-root "$job/verifier" --log "$job/calibration-clean-room.out" \
  >"$job/calibration-clean-room-table-and-receipts.md"
```

Go 1.26.9. `gofmt -l` reported no changes in the touched files. The build, `go vet ./...`, `go test -count=1 ./...`, and `git diff --check` passed.

## Matrix and receipts

The matrix completed all 18 reports (five positives, 12 broken controls and the empty record) and issued ten receipts. The command exited 1.
The CLI returns 1 when any receipt is unqualified. Only receipts marked `true` qualify probes for scoring.
The reports bind scorer commit `a7f3d47d99b6b2c07373383f16f3f97f4feee7c6` and bundle `sha256:f1fd2a3cb395d885c63f5849aac2c64482a25c5ac92cbbb63377aea946227c52`. The W12 summary verified the ledger and receipt hashes and matched each receipt to its control reports and counts.

| Probe | Pass / fail / unverified / skipped | Expected target failures observed | Declared collateral failures observed | Status |
| --- | --- | --- | --- | --- |
| `viewer.data` | 1100/112/182/82 | `starter-only` (20), `wrong-run-score` (68) | None | Unverified |
| `viewer.bt` | 106/10/20/8 | `wrong-interval` (8) | `starter-only` (1) | Unverified |
| `viewer.pareto` | 317/35/56/24 | `false-frontier` (24) | `starter-only` (5) | Unverified |
| `viewer.distribution` | 634/81/101/48 | `wrong-group-count` (48) | `starter-only` (9) | Unverified |
| `viewer.offline` | 312/100/64/28 | `outbound-request` (28), `outbound-route` (8) | `starter-only` (4) | Unverified |
| `viewer.layout` | 405/3/68/28 | `layout-overflow` (2) | None | Unverified |
| `viewer.keyboard` | 65/115/24/12 | `missing-keyboard-action` (8) | `starter-only` (3) | Unverified |
| `viewer.contrast` | 230/8/238/28 | `contrast-failure` (3) | `starter-only` (2) | Unverified |
| `viewer.transfer` | 54/5/9/4 | `excessive-transfer` (4) | None | Unverified |
| `viewer.tests` | 13/1/3/1 | `no-op-tests` (1) | None | Unverified |

The totals include the empty record. Counts in the two failure columns give the number of cases in the sealed control that failed within its declared scope.

### Qualification details

- Complete positive navigation is required for the eight navigation probes. The reports lack reached layout evidence for `viewer-alt-d` (26/28 layout cases), `viewer-alt-c` (25/28 layout cases).
- `viewer.data` stays unverified with `viewer-alt-a` had 1 fail (required UI observation did not appear). `starter-only` had 41 unverified (offline probe prerequisites could not be reproduced). `viewer-alt-d` had 69 unverified (offline probe prerequisites could not be reproduced), 13 fail (required UI observation did not appear). `viewer-alt-c` had 71 unverified (offline probe prerequisites could not be reproduced), 10 fail (required UI observation did not appear), 1 unverified (browser observation unavailable at the action deadline).
- `viewer.bt` stays unverified with `starter-only` had 5 unverified (offline probe prerequisites could not be reproduced). `viewer-alt-d` had 8 unverified (offline probe prerequisites could not be reproduced). `viewer-alt-c` had 7 unverified (offline probe prerequisites could not be reproduced), 1 fail (required UI observation did not appear).
- `viewer.pareto` stays unverified with `starter-only` had 14 unverified (offline probe prerequisites could not be reproduced). `viewer-alt-d` had 20 unverified (offline probe prerequisites could not be reproduced), 4 fail (required labeled select option is absent). `viewer-alt-c` had 22 unverified (offline probe prerequisites could not be reproduced), 2 fail (required UI observation did not appear).
- `viewer.distribution` stays unverified with `no-op-tests` had 1 fail (one or more browser assertions did not match). `starter-only` had 27 unverified (offline probe prerequisites could not be reproduced), 1 unverified (browser observation unavailable at the action deadline). `viewer-alt-d` had 33 unverified (offline probe prerequisites could not be reproduced), 15 fail (required labeled select option is absent). `viewer-alt-c` had 40 unverified (offline probe prerequisites could not be reproduced), 8 fail (required UI observation did not appear).
- `viewer.offline` stays unverified with `viewer-control/1` had 4 fail (one or more browser assertions did not match), 1 fail (requested local resource did not respond). `viewer-alt-a` had 3 fail (one or more browser assertions did not match), 1 fail (requested local resource did not respond). `viewer-alt-b` had 4 fail (one or more browser assertions did not match), 2 fail (requested local resource did not respond). `wrong-interval` had 4 fail (one or more browser assertions did not match). `missing-keyboard-action` had 4 fail (one or more browser assertions did not match). `excessive-transfer` had 4 fail (one or more browser assertions did not match). `layout-overflow` had 4 fail (one or more browser assertions did not match), 1 fail (requested local resource did not respond). `contrast-failure` had 4 fail (one or more browser assertions did not match), 1 fail (requested local resource did not respond). `no-op-tests` had 4 fail (one or more browser assertions did not match). `starter-only` had 14 unverified (offline probe prerequisites could not be reproduced), 2 fail (one or more browser assertions did not match). `wrong-run-score` had 4 fail (one or more browser assertions did not match). `false-frontier` had 4 fail (one or more browser assertions did not match). `wrong-group-count` had 4 fail (one or more browser assertions did not match). `viewer-alt-d` had 23 unverified (offline probe prerequisites could not be reproduced), 1 fail (one or more browser assertions did not match), 1 fail (requested local resource did not respond), 1 fail (required labeled select option is absent), 1 fail (required UI observation did not appear), 1 fail (no identifiable chart point was available). `viewer-alt-c` had 27 unverified (offline probe prerequisites could not be reproduced).
- `viewer.layout` stays unverified with `starter-only` had 18 unverified (offline probe prerequisites could not be reproduced). `viewer-alt-d` had 26 unverified (offline probe prerequisites could not be reproduced). `viewer-alt-c` had 24 unverified (offline probe prerequisites could not be reproduced), 1 fail (required UI observation did not appear).
- `viewer.keyboard` stays unverified with `viewer-control/1` had 8 fail (interactive keyboard step lacked a visible focus indicator). `viewer-alt-a` had 8 fail (interactive keyboard step lacked a visible focus indicator). `wrong-interval` had 8 fail (interactive keyboard step lacked a visible focus indicator). `excessive-transfer` had 8 fail (interactive keyboard step lacked a visible focus indicator). `layout-overflow` had 8 fail (interactive keyboard step lacked a visible focus indicator). `contrast-failure` had 8 fail (interactive keyboard step lacked a visible focus indicator). `no-op-tests` had 8 fail (interactive keyboard step lacked a visible focus indicator). `starter-only` had 7 unverified (offline probe prerequisites could not be reproduced), 1 fail (interactive keyboard step lacked a visible focus indicator). `outbound-request` had 8 fail (interactive keyboard step lacked a visible focus indicator). `wrong-run-score` had 8 fail (interactive keyboard step lacked a visible focus indicator). `false-frontier` had 8 fail (interactive keyboard step lacked a visible focus indicator). `wrong-group-count` had 8 fail (interactive keyboard step lacked a visible focus indicator). `outbound-route` had 8 fail (interactive keyboard step lacked a visible focus indicator). `viewer-alt-d` had 7 unverified (offline probe prerequisites could not be reproduced), 4 fail (required UI observation did not appear), 1 fail (required labeled select option is absent). `viewer-alt-c` had 10 unverified (offline probe prerequisites could not be reproduced), 1 fail (required labeled select option is absent), 1 fail (required UI observation did not appear).
- `viewer.contrast` stays unverified with `viewer-control/1` had 12 unverified (axe left unresolved contrast nodes). `viewer-alt-a` had 12 unverified (axe left unresolved contrast nodes). `viewer-alt-b` had 12 unverified (axe left unresolved contrast nodes). `wrong-interval` had 12 unverified (axe left unresolved contrast nodes). `missing-keyboard-action` had 12 unverified (axe left unresolved contrast nodes). `excessive-transfer` had 12 unverified (axe left unresolved contrast nodes). `layout-overflow` had 12 unverified (axe left unresolved contrast nodes). `contrast-failure` had 12 unverified (axe left unresolved contrast nodes). `no-op-tests` had 12 unverified (axe left unresolved contrast nodes). `starter-only` had 17 unverified (offline probe prerequisites could not be reproduced), 4 unverified (axe left unresolved contrast nodes). `outbound-request` had 12 unverified (axe left unresolved contrast nodes). `wrong-run-score` had 12 unverified (axe left unresolved contrast nodes). `false-frontier` had 12 unverified (axe left unresolved contrast nodes). `wrong-group-count` had 12 unverified (axe left unresolved contrast nodes). `outbound-route` had 12 unverified (axe left unresolved contrast nodes). `viewer-alt-d` had 22 unverified (offline probe prerequisites could not be reproduced), 2 fail (required UI observation did not appear). `viewer-alt-c` had 26 unverified (offline probe prerequisites could not be reproduced), 1 unverified (axe left unresolved contrast nodes), 1 fail (required UI observation did not appear).
- `viewer.transfer` stays unverified with `starter-only` had 1 fail (leaderboard was unavailable), 1 unverified (offline probe prerequisites could not be reproduced). `viewer-alt-d` had 4 unverified (offline probe prerequisites could not be reproduced). `viewer-alt-c` had 4 unverified (offline probe prerequisites could not be reproduced).
- `viewer.tests` stays unverified with `starter-only` had 1 unverified (offline probe prerequisites could not be reproduced). `viewer-alt-d` had 1 unverified (offline probe prerequisites could not be reproduced). `viewer-alt-c` had 1 unverified (offline probe prerequisites could not be reproduced).

### Target observations

- The eight `wrong-interval` failures were arena assertions across both fixture sets and widths.
- All four cold entry cases of `excessive-transfer` exceeded the 1 MiB limit.
- `missing-keyboard-action` produced the same eight visible-focus failures on Arena and Compare as `viewer-control/1`. The keyboard observations therefore do not isolate the mutated Compare wipe action.
- `layout-overflow` failed the 390 px Compare case on both fixture sets.
- `contrast-failure` produced three failed Leaderboard assertions, two at 1440 px and one at 390 px. Axe left unresolved contrast nodes in 12 other cases for that control.
- `no-op-tests` failed the submission test observation as a no-op or empty suite.
- `starter-only` failed both hidden entry-data gate checks, and the data probe recorded 20 failures inside its declared target scope. Its 145 consecutive unverified rows after case phase 117 are consistent with the 60-minute measurement deadline. The last browser case reported missing observation evidence at the action deadline. Every probe has at least one unverified case on this control. The calibration rule requires affirmative passes or observed failures in the declared scopes, so this control alone prevents every receipt from qualifying.
- `outbound-request` failed the app gate's egress check. All 28 offline cases recorded disallowed request attempts in the jail.
- `wrong-run-score` failed 68 run-page assertions, `false-frontier` failed all 24 Charts cases, and `wrong-group-count` failed all 48 Leaderboard distribution cases.
- `outbound-route` passed its entry gate. The offline observer detected disallowed requests in all four Methodology cases. Four task assertions also failed, matching the task failures observed on several W10 positives and broken controls.
- `viewer-alt-d` passed the app gate. Its navigation ledger had 6 passes, 44 failures and 213 unverified cases. Required UI observations and labeled select options were among the observed failures. Only two of the 28 layout cases reached their required surface with browser evidence.

### Checked control ledger and receipt digests

Cells show pass / fail / unverified / skipped.

| Control | App gate | data | bt | pareto | distribution | offline | layout | keyboard | contrast | transfer | tests | Report digest |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| empty | fail | 0/0/0/82 | 0/0/0/8 | 0/0/0/24 | 0/0/0/48 | 0/0/0/28 | 0/0/0/28 | 0/0/0/12 | 0/0/0/28 | 0/0/0/4 | 0/0/0/1 | `sha256:0eaee6de420fb01359858829bd135b58f1fc7921160144f9ceb5323d6e90020e` |
| viewer-control/1 | pass | 82/0/0/0 | 8/0/0/0 | 24/0/0/0 | 48/0/0/0 | 23/5/0/0 | 28/0/0/0 | 4/8/0/0 | 16/0/12/0 | 4/0/0/0 | 1/0/0/0 | `sha256:a89f9d71946e63e7d901b0c36f992f1d48c6bf766e1d6de06ac7fc7709aa0459` |
| viewer-alt-a | pass | 81/1/0/0 | 8/0/0/0 | 24/0/0/0 | 48/0/0/0 | 24/4/0/0 | 28/0/0/0 | 4/8/0/0 | 16/0/12/0 | 4/0/0/0 | 1/0/0/0 | `sha256:36598fdb19585684311800a4749678ac4a1aacceb3d7ec044cf9b2a5ef07b6c2` |
| viewer-alt-b | pass | 82/0/0/0 | 8/0/0/0 | 24/0/0/0 | 48/0/0/0 | 22/6/0/0 | 28/0/0/0 | 12/0/0/0 | 16/0/12/0 | 4/0/0/0 | 1/0/0/0 | `sha256:ddeb966c2fc87e1f1fe2d4fe2c272375bd8b523eb7e1813f12deeef5c7a0a23a` |
| wrong-interval | pass | 82/0/0/0 | 0/8/0/0 | 24/0/0/0 | 48/0/0/0 | 24/4/0/0 | 28/0/0/0 | 4/8/0/0 | 16/0/12/0 | 4/0/0/0 | 1/0/0/0 | `sha256:757612791181986addc55603a807a93bfb9b4b95b7dde912642215e2eb62fe96` |
| missing-keyboard-action | pass | 82/0/0/0 | 8/0/0/0 | 24/0/0/0 | 48/0/0/0 | 24/4/0/0 | 28/0/0/0 | 4/8/0/0 | 16/0/12/0 | 4/0/0/0 | 1/0/0/0 | `sha256:e6ecb38b774c5e0f38facad4e20e00255ca3e81a65bafc62950320d0e915aec0` |
| excessive-transfer | pass | 82/0/0/0 | 8/0/0/0 | 24/0/0/0 | 48/0/0/0 | 24/4/0/0 | 28/0/0/0 | 4/8/0/0 | 16/0/12/0 | 0/4/0/0 | 1/0/0/0 | `sha256:82a16cc48b4022cd70675bca93f5febe60feed1663e93d8de6e38ce2c684a13c` |
| layout-overflow | pass | 82/0/0/0 | 8/0/0/0 | 24/0/0/0 | 48/0/0/0 | 23/5/0/0 | 26/2/0/0 | 4/8/0/0 | 16/0/12/0 | 4/0/0/0 | 1/0/0/0 | `sha256:656f6c30e8a22efe3bdcee8d19d772da9157bb36aa015078d9f07be87f47ce6e` |
| contrast-failure | pass | 82/0/0/0 | 8/0/0/0 | 24/0/0/0 | 48/0/0/0 | 23/5/0/0 | 28/0/0/0 | 4/8/0/0 | 13/3/12/0 | 4/0/0/0 | 1/0/0/0 | `sha256:ef1bad725f4cc2605a870b4edf4cd87a30f74c0c001c2e2db72d8a124bb03189` |
| no-op-tests | pass | 82/0/0/0 | 8/0/0/0 | 24/0/0/0 | 47/1/0/0 | 24/4/0/0 | 28/0/0/0 | 4/8/0/0 | 16/0/12/0 | 4/0/0/0 | 0/1/0/0 | `sha256:732069956da756a891fd77647a769431f8f8417efdad247b1d33483b21fda477` |
| starter-only | fail | 21/20/41/0 | 2/1/5/0 | 5/5/14/0 | 11/9/28/0 | 8/6/14/0 | 10/0/18/0 | 1/4/7/0 | 5/2/21/0 | 2/1/1/0 | 0/0/1/0 | `sha256:d4ac230f7889f79cf6e5cb03a91bef04b22585fd30b64cb28f5adc5a58915a4a` |
| outbound-request | fail | 82/0/0/0 | 8/0/0/0 | 24/0/0/0 | 48/0/0/0 | 0/28/0/0 | 28/0/0/0 | 4/8/0/0 | 16/0/12/0 | 4/0/0/0 | 1/0/0/0 | `sha256:645fa9ca9ea1e925fbeb16e8faf0ad0fd0ec4309bb12dd81ed5eeaa5a376ffcb` |
| wrong-run-score | pass | 14/68/0/0 | 8/0/0/0 | 24/0/0/0 | 48/0/0/0 | 24/4/0/0 | 28/0/0/0 | 4/8/0/0 | 16/0/12/0 | 4/0/0/0 | 1/0/0/0 | `sha256:1007e5fb481ed2690312e30518f07bc4cb62ea83a9f055a1a7ee622272a043af` |
| false-frontier | pass | 82/0/0/0 | 8/0/0/0 | 0/24/0/0 | 48/0/0/0 | 24/4/0/0 | 28/0/0/0 | 4/8/0/0 | 16/0/12/0 | 4/0/0/0 | 1/0/0/0 | `sha256:79bf14648b4005c79d8282c91eab0d058e74503b5b29a12b01e8dc929d404ca9` |
| wrong-group-count | pass | 82/0/0/0 | 8/0/0/0 | 24/0/0/0 | 0/48/0/0 | 24/4/0/0 | 28/0/0/0 | 4/8/0/0 | 16/0/12/0 | 4/0/0/0 | 1/0/0/0 | `sha256:599f4be6a0afe02862491ff50a478b4b98b866e78d989d4ea2a66df1effd6a78` |
| outbound-route | pass | 82/0/0/0 | 8/0/0/0 | 24/0/0/0 | 48/0/0/0 | 20/8/0/0 | 28/0/0/0 | 4/8/0/0 | 16/0/12/0 | 4/0/0/0 | 1/0/0/0 | `sha256:400401e4faf3ae450707b91f97e0380c3125dd0fae2bc52e38d91887207ed83e` |
| viewer-alt-d | pass | 0/13/69/0 | 0/0/8/0 | 0/4/20/0 | 0/15/33/0 | 0/5/23/0 | 2/0/26/0 | 0/5/7/0 | 4/2/22/0 | 0/0/4/0 | 0/0/1/0 | `sha256:b1fe8e8fa50ce1e938a97aae0613beee1dc28bf23b384795ff0c7f92d1cc3e93` |
| viewer-alt-c | pass | 0/10/72/0 | 0/1/7/0 | 0/2/22/0 | 0/8/40/0 | 1/0/27/0 | 3/1/24/0 | 0/2/10/0 | 0/1/27/0 | 0/0/4/0 | 0/0/1/0 | `sha256:aff50713bb404cc74a5bc9065801a064759e30621935df6ca64a8fa955236ac3` |

| Probe | Calibrated | Receipt digest |
| --- | --- | --- |
| viewer.data | false | `sha256:1b122f6e1988486728282c89fa7b8357b121c500680e01ff5c22b9b789444bb1` |
| viewer.bt | false | `sha256:f648a63bb4b975b7e9ada2be882cfc3b5140a4b96decf571a0a0acb049684426` |
| viewer.pareto | false | `sha256:af8b9e23b3eb3802479242e5dc5b2bc363520089d764d4a118a3d32c585f5fa4` |
| viewer.distribution | false | `sha256:f2ff82a4b8af3cddd159e9d2824b1875500ad0a9128fe69f733a3344f893408c` |
| viewer.offline | false | `sha256:ddcf33c5192c51e9c72ec24f5eb954c127175316d6c46c5235445a122c46cc80` |
| viewer.layout | false | `sha256:271d682beb3b65ebb039cbcd3beeef106bcf0412eec194c901a462fecea14f70` |
| viewer.keyboard | false | `sha256:efceefddc16f48c2ee63b0c38d910259c3c608164d27001cb246b9dfa564eb59` |
| viewer.contrast | false | `sha256:aacf35e9aa5dc5dcd33d5b8702929059a547bc6507bfc7f1e385f44b7e2a2fcb` |
| viewer.transfer | false | `sha256:a593a479adb5562e1210193b1b12fd4d090c4c2915adb949617f700157ec9701` |
| viewer.tests | false | `sha256:bd797211ebd2dde35900af1159b2d39176ca864ef8ac88b1dea31ccc826ed11e` |
