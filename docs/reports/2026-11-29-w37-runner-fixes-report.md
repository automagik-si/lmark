# W37 runner fixes

Implementation commit `62ecd02` on `feat/runner-p-fixes`. Worker model `gpt-6.2-sol`, reasoning effort `high`, service tier `default` in the local Codex configuration.

- **F1.** After warm-up, prepare saves the model list from the run relay to `artifacts/serving/models-prepare.json`. The serving block uses this snapshot, so the system key survives a dropped relay or a changed end response. The runner retains the end response as `artifacts/serving/models.json` and records a failed end read or mismatch as infrastructure evidence and in `missing`. The comparison ignores per-response timestamps and generated permission IDs. Runs prepared by older runners fall back to their end snapshot.
- **F2.** Both `lmark prepare` and `lmark go` enable bubblewrap's `--new-session` by default. Pass `--new-session=false` to opt out. The jail record cites P4 at `00-smoke/omp-19.2.1_inkling-2-mini_nvfp4_think-medium/12`, where omp completed without a controlling terminal.
- **Think-high.** The new `omp-19.2.1_inkling-2-mini_nvfp4_think-high` system uses a dedicated profile. All 12 roles resolve to the same Inkling model with a high default effort. Warm-up and timed argv also pass `--thinking high`. `git diff --exit-code main` passed for the medium system and its profile.

## Verification

Go 1.26.9 with `GOTOOLCHAIN=local` and `CGO_ENABLED=0`. The build and checks ran under `nice -n 15` from a clean implementation commit with locally cached dependencies.

- `go build -o bin/ ./cmd/...` passed.
- `gofmt -l .` printed nothing.
- `go vet ./...` passed.
- `go test -count=1 ./...` passed. The regressions cover system key equality after a relay drop, missing and changed end snapshots, the legacy fallback, both CLI flag paths, and the copied high-effort profile and argv.

Verification used local tests and fixtures. The lead's P1 rerun under the new default and on-wire confirmation of high effort remain pending.
