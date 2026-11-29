# W8 crash telemetry and between-run evidence

Branch `feat/crash-gap-go`. Herdr launch metadata recorded Codex `gpt-6.2-sol`, high effort, fast tier.

## Delivered

- The runner writes `telemetry.crashes` from serving-unit identity, restart count and health, the per-run relay's lifecycle, bubblewrap's child status and Herdr's terminal status for omp. The crash evidence artifact identifies the source files, distinguishes a recorded runner teardown from an unexpected exit, and preserves observed failures when the aggregate count is null. The measurements schema already accepts the nullable field.
- Prepare captures engine evidence before the baseline and warm-up. Run captures it again after teardown. The manifest seals both snapshots. The W2 probe reads `systemctl show`, `GET /metrics` and cumulative OOM and fatal indicators from the engine log through `incus exec`.
- `lmark series verdict` compares the previous run's end snapshot with the next run's prepare snapshot, including the gap before the soak. The verdict shows both artifact links, observation bounds, event deltas, foreign POSTs and exclusivity. An observed event fails the series. Missing evidence leaves it inconclusive. Foreign POSTs or a nonempty boundary queue close the series for loss of exclusivity. A declared `gaps` entry takes precedence and appears as a manual override. An opening gap still needs operator evidence when the plan starts before the first timed run.
- The null agent keeps both guard waits and starts a per-run relay on a spare port. Its models health response is served locally and it performs no engine counter reads.

## Verification

| Command | Exit | Result |
| --- | --- | --- |
| `gofmt -l cmd internal`, `git diff --check` | 0 | No formatting or whitespace differences. |
| `go vet ./...`, `go test -count=1 ./...` | 0 | All 14 packages with tests passed. The opt-in engine test stayed disabled. |
| `CGO_ENABLED=0 go build -o bin/ ./cmd/...` | 0 | Both binaries built with Go 1.26.9. Go emitted a nonfatal stat-cache warning for the read-only module cache. |
| `bin/lmark validate testdata/verdict/01-viewer/synthetic/1` | 0 | W5's sealed fixture passed all six checks. |
| `bin/lmark validate ~/.local/share/lmark/runs/01-viewer/null/5` | 0 | The archived null record passed all six checks. |
| `timeout 55s bin/lmark go --task 01-viewer --system null --guard seat-235ed3,seat-0e3257` | 124 | seat-0e3257 was working. The runner stopped its local relay during Prepare and no measurements record was produced. |

The synthetic gap cases cover clean zeros, invocation change, a restart-count change without an invocation change, preemption, counter reset, OOM, foreign requests, a missing snapshot and a manual override. Crash cases cover verified zero, unexpected omp or relay exit, a failed unit, and a jail failure with missing omp evidence. The local null relay test confirms its models response and that it has no metrics upstream. In a temporary copy, ignoring the sealed snapshots made the clean-gap regression test turn inconclusive and fail.

One live snapshot completed at `2026-11-29T00:27:10.037825815Z`. The engine returned `ActiveState=active`, `Result=success`, `InvocationID=de935a74c0f34d67aec342f870d55ccb`, and `NRestarts=0`. Metrics showed 786 chat-completion POSTs, zero preemptions, one running request and zero waiting. The engine log had zero matching OOM and fatal lines in 1,419,691 bytes. This was one read-only sample, with no inference request, benchmark run or unit change. The snapshot is in `/tmp/lmark-w8-boundary.json`. The guarded null attempt log is in `/tmp/lmark-w8-null.DaS9Yj/run.log`.

## Coverage and RFC interpretation

- The guarded null attempt did not reach the jail or record step. A complete dry run and the live omp teardown path remain unverified. Synthetic tests cover both the exit-status path and the missing-evidence path.
- Gap counts cover the two captured boundaries. The verdict shows their times alongside the timed run bounds. A changed log file, counter reset or missing input can leave a count unknown. OOM counts from the log represent matching indicators and can include repeated lines for one incident. The inference host's kernel journal remains outside W2's observation boundary.
- RFC-0010 calls for retaining observed failures despite incomplete coverage. The measurements count stays null when any required crash source is missing. The sealed artifact carries the observed count so the verdict can still fail and keep the aggregate count unknown.
- RFC-0010's per-run relay evidence remains tied to each relay lifecycle. A gap shows zero relay drops when the boundary counters and queue gauges verify an idle, exclusive interval. The accepted soak and spread thresholds are unchanged.
