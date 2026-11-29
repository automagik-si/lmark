# W29 private judge runner

Implemented RFC-0020’s local task-1 rehearsal on `feat/judge-go` at `9d0c86d`. Worker settings were `gpt-6.2-sol`, high reasoning effort, fast tier. The judge layer is **jailed, unofficial**. Its data stays in the private verifier root.

## Running the local panel

```sh
lmark blind --task-1-judge --plan pair.json --verifier-root "$verifier"
lmark judge freeze --plan schedule.json --verifier-root "$verifier"
lmark judge run --verifier-root "$verifier" "$manifest"
lmark judge replay --verifier-root "$verifier" "$manifest"
```

The blind plan under `blind/plans` supplies two ordered runs, their evidence pins and the scrub dictionary. The flag supplies the embedded task-1 rubric, response schema and settings. The `judge-plan/1` schedule under `judge/plans` supplies ordered run IDs and blind package digests, the answering model-to-lab map, each seat’s local double, and a separate simulated judge allowance in nano-USD and tokens. It can preselect related-family audit calls, pin archived score snapshot IDs and declare a private rehearsal anchor with a common disjoint opponent slate. Both plan directories take mode 0600 JSON files.

`freeze` binds the schedule to the verified seals, inventories and both exact request receipts before calls. `run` returns a private snapshot digest and exits 1 if a scheduled pair is pending. The snapshot points to per-run layer files, the self-preference audit and the separate cost ledger. `replay` recomputes from the stored checked verdicts. `judge review` records a verifier’s contextual adjudication of a cited excerpt. `judge reconcile` records a pinned receipt when simulated billing is unknown. Both commands use private plans and append records to the existing schedule.

## Ship evidence

The signed CLI rehearsal used the existing synthetic measurements template and a fresh private key, with synthetic signed relay attribution, sealed workspace bytes, and synthetic app-gate, probe and integrity receipts. Bubblewrap confined the repository’s offline signing and verification commands. The active host probe calibration was left alone.

| Control | Observed result |
| --- | --- |
| AB and BA, delimiter and citations | Both checked request bodies reached the double byte for byte. A literal closing delimiter stayed inside its source field. The known-good side won 1 to 0, and the equivalent controls tied at ½ each with eight genuine rubric ties. Unit checks also exercised order disagreement, which gives half credit separately from a genuine tie. |
| Invalid source line, wrong pass, malformed JSON | Each control produced two recorded attempts and a pending pair. The invalid source line failed the sealed line check. The wrong pass failed the side and pass check. The malformed response failed JSON validation. |
| Family assignment and missing third lab | The related Fable double produced four own-family item wins for audit. The independent Astra verdict gave the same side zero credit. A Fable–Astra pair without the independent seat recorded four audit-only calls and stayed pending. Adding the unrelated third seat made the pair 1 to 0 using its two checked orders. Unit checks also covered unknown attribution and fallbacks from several labs. |
| Model pin, timeout and retry | Wrong model and retired pin each stayed pending after one attempt per order. A persistent timeout exhausted one retry per order. A single transient timeout recovered in each order, with the retry linked to its original pin and exact body. |
| Cost and cap | The eight-call control recorded 121,388 synthetic tokens and 17,061,200 simulated nano-USD. It retained per-call usage, simulated price, request and raw response digests, requested and served identities, and citation checks. The cap admitted zero calls. Unknown billing kept its reservation and blocked further calls until a pinned reconciliation permitted a retry. |
| Soft finding and grader reviews | Both orders recorded the soft finding, its plausible alternative and uncertainty. A checked allegation held a comparison after AB. The verifier’s innocent-quote decision let the comparison complete. A confirmed instruction retained sealed context and byte offset 174. The other contestant’s separate comparison proceeded. |
| Derived layer, replay and existing evidence | The common-slate rehearsal mapped a candidate J of 0 and reference J of ½ to 50. Unit checks covered 500 for ¼ over ½, the 2000 cap, zero reference and mismatched slates. Repeated run and replay returned the same snapshot digest. Offline verification output for the source seal and the original score file matched byte for byte before and after. |

## Verification and interpretation

Used Go 1.26.9, `GOTOOLCHAIN=local`, `GOPROXY=off`, `GOSUMDB=off` and the existing Go dependencies. Ran the Go build, vet, test and formatting checks under `nice -n 15`.

```sh
CGO_ENABLED=0 nice -n 15 go build -o bin/ ./cmd/...
nice -n 15 go vet ./...
nice -n 15 go test -count=1 ./...
nice -n 15 gofmt -l .
git diff --check
LMARK_JUDGE_REHEARSAL="$(mktemp -d /tmp/lmark-w29-signed.XXXXXX)" \
  nice -n 15 go test -count=1 -run '^TestSignedJudgeCLI$' -v ./internal/judge
```

The gates exited 0. Formatting and whitespace checks found no issues. Go printed a read-only module stat-cache notice during the build. The committed implementation’s signed rehearsal passed in 42.78 seconds. The exact verifier binary and the private evidence are retained in `/tmp/lmark-w29-signed.jnLFuM`.

The local price schedule counts UTF-8 bytes as synthetic input and output tokens. A shared in-process panel recipient serves the three synthetic seats. Each execution reference includes the blind side handle as a pass key. The verifier resolves it against the selected order and records the underlying private execution receipt. The local own-family control reacts to planted style cues in the synthetic source. The audit describes the local test sample. Grader intent and attribution come from the verifier’s review of the sealed excerpt and context. Related-seat allegations remain audit evidence until independently verified.

The owner still needs to supply the exact live releases, provider keys, tariffs and a separate approved judge allowance, and to name the two blind human readers. The judge release still needs at least 30 frozen, held-out distinct run pairs, the 70% human agreement threshold and panel agreement within ten percentage points of the human baseline, blind-view leakage checks, cleared live tool-less receipts, recipient-specific clearance, eligible disposable-container runs and release approval. The later RFC-0031 mapping also requires an eligible official anchor. Returning live pins and regrading a replacement panel remain release checks.
