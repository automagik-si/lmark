# W27 ranking statistics

Implemented RFC-0023, RFC-0027 and RFC-0032 in Go on `feat/stats-go`. The Herdr launch recorded Codex `gpt-6.2-sol`, high reasoning effort and fast service tier. All evidence below is private and synthetic.

- `internal/rating` aggregates eligible, finalized ballots into canonical run-pair counts, retains distinct-voter counts without person keys, and refits raw system, raw run and style-controlled system ratings. The fit uses anchored maximum likelihood, per-ballot sandwich intervals and interval-overlap ranks. The raw system fit provides decision 5 and exclusion receipts.
- `internal/repeats` validates the registered slot histories, follows linked infra reruns and charges system failures to their original slots. It consumes exact stored score fractions, computes gate and attempt counts, selects the earliest highest-score showcase, and derives conditional build intervals and cohort rank ranges. It counts the independent joint ranks with weighted opponent counts and arbitrary-precision integers, without materializing the joint draws.
- The repository ship tests exercise the Go entry points directly. A CLI and JSON interchange were unnecessary for this rehearsal. The caller supplies the eligible ballot cut, predeclared close and pool receipts, build measurements, and launch registration. Cut IDs, persistence and publication belong to the caller.

## Ship evidence

| Check | Observed result |
| --- | --- |
| RFC-0027 linked infra rerun and system failure | The completed rerun filled slot 1. An unfinished rerun left its slot pending. The stalled, system-charged gate failure consumed slot 2 and contributed 0. Four 1000-point scores gave mean **800** and CI **[400, 1000]**, 4/5 gates, system failure rate 1/5 and all-started-attempt rate 2/6. The earliest tied verified score, the slot 1 rerun, was the showcase. |
| RFC-0027 flat and tied cohort | The 50-point systems each had CI [50, 50] and ranks [2, 3]. The 100-point system had rank [1, 1]. Twelve tied systems also gave [1, 12] for each system with joint counts beyond machine integer precision. |
| RFC-0027 missing score and hard finding | An unverified gate and score occupied their slot and left score mean, interval and badge pending. A replacement build was rejected. A confirmed hard finding yielded score 0 with the passing gate and pass^5 badge retained. |
| RFC-0027 conditional draws | Four admissible builds including measured zeros produced 3,124 defined draws and one empty draw, with CI [0, 0]. A one-build layer disclosed 2,101 defined draws and 1,024 empty draws. A fully excluded layer was unavailable. |
| RFC-0027 pending arena layer | The raw system fit was estimable, but the disconnected run graph left the per-run fit and the build summary pending. |
| RFC-0023 canonical cut and pending rows | Side reversal gave identical receipts and fits. The retained cut had 67 canonical A wins, 121 B wins, 20 ties and 10 both-bad ballots. The first one-sided vote showed counts and separation. Missing anchor and empty input each gave a specific reason. Touching intervals overlapped. |
| RFC-0023 decision 5 | The validated close passed at 200 comparisons and 20 voters per system with a 48.152115-point largest half-width. The 199-comparison and 19-voter cases failed independently. The width check accepted exactly 100 and rejected 0 and 100.001. Public-tier evidence above the quantitative floors and a validated cut before the closing cut were ineligible. |
| RFC-0032 planted coefficients and side reversal | The same ballots gave B raw 1111.796127 and adjusted 1120.411998, adjusted CI [1054.476999, 1186.346998]. LOC and UI recovered +1 and −1 with the expected augmented sandwich variances. Reversed sides and outcomes produced identical results. |
| RFC-0032 controlled pending reasons | One build per system was rank deficient. A disconnected cut, missing UI count and separated augmented design each gave a specific pending reason. A finite design with a one-sided pair converged. |

## Private reference comparison

The read-only reference was imported with Python bytecode writes disabled. The comparison used only the synthetic inputs authored in `TestRawReferenceCut`, `TestSlotLedger` and `TestBootstrapReferenceCut`. The Go tests printed the observed values and a separate Python invocation asserted equality against `bt_fit`, `rank_ranges`, `mean_distribution`, `bootstrap_interval` and `weighted_quantile7`.

| Data | Row | Point or mean | Both 95% endpoints | Rank range |
| --- | --- | ---: | --- | --- |
| Raw arena | A | 1000.0 | [1000.0, 1000.0] | [3, 3] |
| Raw arena | B | 1176.1 | [1114.4, 1237.9] | [1, 2] |
| Raw arena | C | 1116.3 | [1050.2, 1182.4] | [1, 2] |
| Score bootstrap | A | 744.2 | [184.3, 1304.1] | [1, 3] |
| Score bootstrap | B | 640.0 | [634.0, 646.0] | [2, 3] |
| Score bootstrap | C | 900.0 | [894.0, 906.0] | [1, 2] |

Arena ratings and both endpoints agreed at the reference's one-decimal output precision. The reference's normal multiplier is 1.959963984540054 and the RFC explicitly specifies 1.96. Both reference runs agreed at that precision. The production code applies 1.96 and uses unrounded endpoints for ranks and decision 5. The score checks matched within 1e-12. The independent comparison multiplied weights over 55,566 distinct mean tuples from the reference distributions, giving 30,517,578,125 joint draws in each reference rank histogram. It recovered the same rank bounds and the RFC example's [400, 1000] endpoints.

## Interpretation

- The ledger checks that each rerun uses a higher run number and names its immediate infra predecessor. Run numbers can advance for other slots between those attempts. Slot order comes from pre-registration and resolves showcase ties.
- Missing covariates on a balloted build make the whole controlled fit pending. Coverage counts the distinct builds used on that cut. Disconnected fits retain the registered zero-count rows and all observed counts.
- A zero-width interval is valid for the standalone fit. Decision 5 requires a strictly positive free-system half-width.
- The all-attempt failure rate uses started attempts, including infra reruns and unverified verdicts. The system-only rate uses system-charged measured gate verdicts. A required layer observation stays pending after a verifier outage on an occupied slot.

## Verification

Pinned Go `go1.26.9 linux/amd64`, `GOTOOLCHAIN=local`, `GOPROXY=off`, `GOMAXPROCS=4` and a writable temporary Go build cache. No dependencies added.

```sh
gofmt -w internal/rating internal/repeats
test -z "$(gofmt -l internal/rating internal/repeats)"
nice go test -count=1 -v ./internal/rating ./internal/repeats
nice go vet ./...
nice go test -count=1 ./...
CGO_ENABLED=0 nice go build -o bin/ ./cmd/...
git diff --cached --check
```

All commands passed. The build emitted a warning when Go tried to cache the main module's VCS version in the read-only module cache. The build exited 0.
