# W5 RFC-0009 tuning and RFC-0010 stability verdicts

Implemented on `feat/tuning-go`, fast-forwarded to local `main` at `ce3699a` to build on W3's sealed preview records. Worker launch metadata from Herdr records model `gpt-6.2-sol`, effort `high`, and tier `fast`.

## Delivered

- `lmark experiment verdict <plan.json>` reads a predeclared one-field experiment and ordered attempt ledger. It validates the linked measurements and manifests, keeps measured app failures in the gate denominator, and follows infrastructure replacement links within their original budget slots. The report includes the gate counts, all-attempt failures, raw measurements, medians, both MADs, exact guard comparisons and the result. The commands use `LMARK_RUN_STORE` or the runner's default store.
- `lmark series verdict <series.json>` evaluates the declared consecutive block and separate soak. It reports the five event totals, closes on a recorded restart or controlled-input change, and uses the entire block for sample CV and both ratio conventions. Soak coverage unions qualifying intervals within the two hours from the first qualifying request. An event or measured failure fails the series. Missing evidence or insufficient exposure leaves it inconclusive.
- Both commands print a short table and atomically write `<plan-stem>.verdict.json` beside the input. Computed outcomes exit 0. The commands use RFC-0002's six checks and W3's record lock when reading the sealed evidence.
- The plan schemas are [experiment-plan-1](../../schemas/experiment-plan-1.schema.json) and [stability-series-1](../../schemas/stability-series-1.schema.json). The additive measurements change accepts RFC-0008's `app-gate/1` results alongside RFC-0007's preview and null gates and permits a measured `telemetry.crashes` count.

The experiment's `order` lists the planned budget slots, in order, with exactly `attempt_budget` entries for each arm. `attempts` is the chronological ledger, including infra attempts before their linked replacements. Planned restarts identify the one-based `before_slot` and cite operator approval and idle evidence. Each restarted arm has its own series ID. An unlisted tuning field defaults to output-changing. The tool can verify an unlisted field from a sealed `tuning.<field>` run label when measurements have no field for it.

The series plan's `configuration` contains the first attempt's three stored keys. `runs` lists every block attempt, including interruptions, and `soak.run_id` links the separate soak when sealed. `gaps` entries summarize exclusive observation and event evidence for any positive-duration gap. Each names the next run, exact gap bounds, the engine invocation, and an evidence reference. The default series start is the first timed run. Set `started_at` and record the opening gap when the series began earlier.

## Verification

All commands below ran with Go 1.26.9. The build cache was redirected to a writable directory under `/tmp`. The opt-in live telemetry test stayed disabled.

| Check | Result |
| --- | --- |
| `gofmt -l .` and `git diff --check` | Exit 0. Formatting list empty. |
| `go vet ./...` | Exit 0. |
| `go test -count=1 ./...` | Exit 0. All 13 packages with tests passed. |
| `go test -race -count=1 ./cmd/lmark ./internal/validate` | Exit 0. Both packages passed. |
| `CGO_ENABLED=0 go build -o bin/ ./cmd/...` | Exit 0. |
| `bin/lmark validate testdata/verdict/01-viewer/synthetic/1` | All six checks passed for the synthetic app-gate record. |
| `bin/lmark validate ~/.local/share/lmark/runs/01-viewer/null/5` | All six checks passed for the archived preview record. |
| Binary smoke tests | Both verdict commands printed the expected table, exited 0 and wrote an inconclusive JSON verdict for incomplete input. A malformed plan exited 1 without creating a verdict. |

The test matrix seals synthetic variants with recomputed keys, manifest hashes and null reasons. It verifies the 96/100/104 vs. 92/96/100 rejection, a keep, a token-drop rejection, equality at the token tolerance floor, the failed gate denominator, a linked verifier outage, and inconclusive results with missing output, shared-engine telemetry, preview gates and null gates. It also checks acceptable planned restarts and unplanned interruptions.

The series matrix verifies that 90/100/110 gives sample SD 10 s, CV 0.10, max/min about 1.2222 and 100 × min/max about 81.82. It exercises nonzero and null event counts, reruns, gate and end-state breaks, engine and omp changes, and missing gap evidence. The synthetic soak checks overlap and clipping at exactly 3,600 s, the 3,599 s shortfall, and a 90%-context request outside the window. In a disposable copy, allowing a time tie or lowering the soak minimum by a second made the corresponding test fail with the expected wrong verdict.

## Per-request telemetry

`telemetry.requests.items[]` already joins `start`, `end` and `prompt_tokens` for each request. Relay usage gives total prompt tokens with cache hits included. The session fallback sums input and cache-read tokens. Per-request cached tokens are also available in `artifacts/telemetry/telemetry-detail.json` under `requests[].cached_tokens`, and in the relay's request usage. The soak uses the total directly and retains the request source and intervals in its verdict. It needs no per-request collector change.

## Open issues

- Existing collectors do not populate `telemetry.crashes`. A future collector needs to record this exact nullable integer from observed engine, relay, sandbox and omp health or exit evidence. It should record zero only with coverage and pair null with a `missing` reason. A sealed `infra-fail` already supplies positive crash evidence under RFC-0010.
- Current collectors bracket each run. The series calculations use the gap observations supplied in the plan and retain their references for review. Continuous observation and the production of those observations still need operational evidence.
- W6 owns app-gate production. The evaluator consumes the sealed verdict and check statuses. Browser pins and the hidden fixture hash are specified as manifested gate evidence by RFC-0008 and have no established typed measurements field to compare automatically in this branch.
- Verification used synthetic records and one archived real record. No model run or live soak was performed.

## RFC interpretation

- The accepted clarifications control the calculations. Tuning allows the larger output-token MAD as downward tolerance and keeps the strict gate rate comparison. The soak requires 75% prompt length, at least 3,600 qualifying seconds in a complete two-hour window, and one qualifying request reaching 90%.
- The runner can assign a different port to each run's own relay. The comparisons normalize that port in the specific relay route and corresponding observer URL. Stored keys still validate and appear in each row. Drift in the relay binary, upstream route, software or other controlled inputs remains visible.
- A confirmed verifier outage leaves the original build state intact and can be replaced in the same experiment slot. A preview or null gate leaves the experiment gate guard unverified. It does not supply evidence of an outage.
