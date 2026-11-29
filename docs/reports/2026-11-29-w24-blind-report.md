# W24 blind text packager and leakage harness

Implemented on `feat/blind-go`. Worker settings were `gpt-6.2-sol`, high reasoning effort, fast tier. All rehearsal evidence is **jailed, unofficial** and private.

## Packaging and handoff

`lmark blind --plan NAME` accepts one or two ordered run IDs from a private plan. It opens each frozen revision through offline `lmark verify` and checks the task and starter against the sealed task version. It records source pins, omissions, verified answers and their private family mapping, and the line map in a `blind/1` inventory. When the runner has no measured workspace archive, the final signed shadow can supply source for a rehearsal without gate, probe, or integrity evidence.

The request carries a pinned rubric and response schema with tools disabled. The side fields contain line-numbered source, the six inert `lmark.json` fields and the allowlisted result. The result exposes checked public observations with side-local evidence IDs. It withholds hidden cases and selectors, process fields, raw evidence, media, and demo artifacts. Probe and integrity reports, when supplied, must match the frozen inputs and each other. The operator can designate source paths whose masking or omission would block the view. Source files use whole-line identity replacements to preserve citation boundaries. Direct identity-bearing filenames receive fresh opaque names. A name supplied by an unchanged fixture can be kept when the file matches the pinned starter. The scanner also checks configured hidden literals and exact files from the available private fixture tree.

Two-run packaging stages AB and BA together. Each request gets a separate RFC-0018 scan receipt over its exact serialized body and source inventory. The receipt binds the policy, trusted request, verified revisions, shared starter, view, recipient and order. Handoff rechecks both receipts, both bodies and the sealed records, then hands the requested byte slice to the local double. A different scanner binary or policy requires restaging. The rehearsal retains the exact binary alongside the receipts.

Plans are mode 0600 JSON files under `blind/plans` in the mode 0700 verifier root. A `blind-plan/1` supplies `recipient`, ordered `runs` with `run_id`, `rubric`, `response_schema`, `settings.max_output_tokens` and the W15 dictionary terms for hidden or restricted content. Optional per-run fields are `verified_answer_families`, `probe_report`, `integrity_report` and `required_source_paths`.

```sh
lmark blind --plan pair.json
lmark blind handoff --recipient local-double --order AB <package-digest>
lmark blind cite --recipient local-double --order AB --side A --path app.js --line 12 <package-digest>
lmark blind register --plan cohort.json
lmark blind leakage --plan trials.json
```

## Ship evidence

Three existing null-run records provided the chain and measurements for synthetic signed workspace controls. The Go rehearsal copied those inputs into scratch space and used a fresh verifier key. It did not invoke the app gate or run probe calibration. The first control used a synthetic measured failure to exercise the result projection.

| Control | Observed result |
| --- | --- |
| Filename | Renamed the identifying JavaScript filename. Both bodies omitted the original name. |
| Manifest command | Replaced the marked build command with `[redacted]`. Both bodies omitted the unlisted manifest key. |
| Result key | The marked run-label key and the marked gate observation value were absent. The public failing gate verdict remained and its evidence ID followed the side. |
| Comment and co-author line | The marked JavaScript comment was masked with its CRLF boundary intact. The README co-author line was masked. |
| README | The marked README line was masked and its following ordinary text survived. |
| Clean fixture-name control | Aurora survived in the unchanged, starter-pinned methodology fixture and the source line. |
| Citation and delimiter | Blind line 3 resolved to the original filename, line 3, the original file digest and verified seal revision. The literal closing delimiter stayed inside the source field. |
| Media withholding | The seeded PNG frame and marked VTT caption were absent from both bodies. Both omissions carried the offline frame-inspection reason. |
| Single run and both pair orders | A, AB and BA staged and handed off at exit 0. Both pair orders went to the local double byte for byte. The same two opaque handles swapped sides. A separate comparison received a fresh handle. |
| Hidden fixture sentinel | The scanner returned 1 for the staged hidden text and wrote a private failure receipt. Handoff returned 2. |
| Changed body | Appending one newline to BA blocked AB handoff at exit 2. |
| Missing receipt and wrong recipient | Both handoff attempts returned 2. Restoring the receipt and body restored exit 0. |
| Original seal | The first signed fixture's offline verification JSON matched exactly before staging and after the controls. |

## Leakage rehearsal

A `blind-cohort/1` registers the task and starter, eligible build IDs and sealed revisions, request and policy pins, judge pins, view, seed, prompt, and decision rule. Registration freezes the draw and refuses an exhausted reserve. `blind-trial-packages/1` supplies exactly 100 ordered package slots. Evaluation checks each package, both receipts where paired, and the selected side. It archives the trial guesses, confusion matrices, bounds and decision. A held decision can be referenced by a fresh cohort on a revised policy. A completed cohort can replay its original decision.

The deterministic synthetic control reserved 200 distinct target and companion builds, sampled the companion system independently, and balanced target sides 50/50. The archived fixture uses synthetic build references and synthetic checked-body inputs to exercise the statistics and decision logic. The separately signed CLI controls exercise actual verification and handoff. A development chance seed produced 53/100 and correctly failed the upper-bound criterion. The archived synthetic control had the following results.

| Judge | Correct | Truth rows by guess columns (alpha, beta) | One-sided exact 95% upper bound | Upper-tail p | Result |
| --- | ---: | --- | ---: | ---: | --- |
| Chance double | 46/100 | (27, 32) and (22, 19) | 0.547029 | 0.815899 | Pass |
| Planted-marker double | 100/100 | (59, 0) and (0, 41) | 1.000000 | 7.8886091e-31 | Hold, explicit leak |

The combined decision held the view. A separate missing-body control yielded 99 valid trials and also held. The exact 50/100 reference calculation returned a 0.586378 upper bound and an upper-tail p of 0.539795. The unqualified release view still needs independently collected eligible builds and the authorized judge pins.

## Gates and remaining release evidence

The following ran under `nice -n 15` with Go 1.26.9, `GOTOOLCHAIN=local` and `GOPROXY=off`. The existing module dependencies were sufficient.

```sh
CGO_ENABLED=0 go build -o bin/ ./cmd/...
go vet ./...
go test -count=1 ./...
go test -count=1 -run '^(TestSignedBlindCLI|TestLeakageFrozenDrawsAndDecision)$' -v ./internal/blind
gofmt -l .
git diff --check
```

All commands exited 0. Formatting and whitespace checks returned no paths or findings. The optional signed rehearsal used host bubblewrap namespace support and retained the binary, frozen controls, receipts, exact bodies and archived leakage decisions in the private scratch directory `/tmp/lmark-w24-signed.IajFED`.

The rehearsal provides only the private text path. Unsupported encodings or media references can block the whole package. External use still requires recipient-specific brand clearance, official container evidence and live qualification with the authorized, pinned judges. Media needs the pinned decoder and OCR, frame and metadata review, and requalification. The voter view and pre-vote client inspection are deferred to 0.6. No RFC disagreement.
