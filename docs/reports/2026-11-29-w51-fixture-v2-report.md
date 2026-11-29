# W51b fixture-v2 draft

Drafted the coding portion of `inkling-equivalence/2` on `feat/fixture-v2`. The lead must commit the pre-registration and digested fixture on `main` before any fixture-v2 NVFP4 run. The draft also requires that freeze before Q8 collection.

Worker runtime was Codex `gpt-6.2-sol`, high reasoning effort, fast tier, as shown in the worker pane's launch arguments. The work used no GPU, engine operations, model calls, or external lookups. The named Incus paths supplied files through read-only commands.

## Frozen fixture

- Eight standalone tasks with independent tests. Intervals, CSV, dependencies, and splice retain the exact v1 user prompts, rendered bytes, token IDs, function names, and test bytes. The four new fictional tasks are first-fit crate packing, a simultaneous lantern-grid update, dispatch-ledger aggregation and ordering, and archive-path normalization.
- Five fixed seeds per task give 40 matching slots per arm at high effort (0.9) and an 8,192-token cap. The cached model card gives no sampling recommendation. I retained temperature 1.0 from the cached generation config and proposed top-p 0.95 to limit the low-probability tail. The saved template, stop policy, and final-function parser are pinned.
- Q8 qualifies at 36/40 passes, at least 4/5 on every task, and at most two loops or caps. NVFP4 requires at least 34/40 passes, at most four loops or caps, and both simultaneous one-sided adverse-difference bounds at or below 17.5 percentage points. RFC-0058 gives the rationale and KL-Chernoff interval method.
- Manifest SHA-256 `9bd1bb31487e95f1ec76f6ce1b7e176dfb4278693b072fada5cb9be3d88b2d95`. [RFC draft](../../rfcs/0058-serving-equivalence-and-decode-profile.md#fixture-v2-draft) · [Manifest](../../tools/equivalence/fixture-v2/manifest.json)

## Verification

- The byte and digest verification passed. Jinja 3.1.6 rendered the original template locally. The local byte-BPE implementation reproduced every token ID in all 13 inputs in the v1 manifest before encoding the four new prompts.
- All 11 fixture unit tests and all 17 existing gate/2 and gate/3 unit tests passed on the copied pinned CPython 3.12.3. The saved transcript test verified raw file digests and classified 20 outputs, including eight capped outputs, across gates 1–3.
- The gate/2 Q8 cents cap carried a 16-token cycle starting at token 1,505. The gate/3 NVFP4 CSV cap carried a 27-token cycle starting at token 2,873, and NVFP4 cents carried a 7-token cycle starting at token 452. The other historical cap cases include truncated outputs without a qualifying terminal cycle.
- The existing final-function parser and `Interpreter.check` executed all eight test files with handwritten solutions on pinned CPython 3.12.3. Each new test rejected a deliberately incorrect solution. This local check used the trusted solutions and the interpreter's script wrapper. Collection preflight still needs to verify the chroot, UID drop, resource limits, and seccomp on the workbench.
- `go vet ./...` and `go test -count=1 ./...` passed with Go 1.26.9, offline module resolution, and `nice -n 15`. `gofmt -l .` produced no paths. The staged diff passed `git diff --cached --check`.

## Collection prerequisites

The lead must land the draft on `main`, then replay the committed prompts with the pinned Transformers/tokenizers stack and verify sampled requests on both adapters before recording Q8. The existing Q8 adapter is greedy and needs a sampled path. Fixture qualification and the NVFP4 comparison are pending collection.
