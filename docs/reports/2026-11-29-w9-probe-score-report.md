# W9 probe framework and score contract

Implemented RFC-0012 and RFC-0014 in `ac6eba0` on `feat/probes-score-go`. The Herdr worker ran `gpt-6.2-sol`, high effort, fast tier. Live evidence came from temporary copies of two existing archives. No engine runs were used.

## Implementation

- `lmark probe <run-id>` validates the sealed record and uses its verified app gate or derives a gate verdict bound to the record and archive. It draws a private 128-bit seed, permutes cases by their RFC-8785 digest and writes a content-addressed `probe-report/1`. Each pass links the previous report. `--replay DIGEST` reuses the same seed, cases, bundle, gate and calibration inputs.
- The `probes/1` manifest pins the scorer commit and binary, ordered definitions, case generator, reference outputs, measurement adapters and calibration expectations. The verifier runs the pinned Python reference on both fixture sets and checks the regenerated outputs. `lmark probe calibrate` accepts an operator-declared `viewer-control/1`, an empty submission and gate-passing broken controls for transfer and tests. Its receipts bind the three control reports, bundle, input pins, runtime and isolation to each probe. Missing or failing receipts leave credit null.
- `viewer.transfer` reuses the gate’s offline serve bridge and Chromium CDP driver. It measures four cold loads covering both fixture sets and widths, through five seconds after load. The request ledger counts redirect legs, completed encoded bytes and received bytes for responses still open at the cutoff. The pinned Chromium can move a worker-script response across CDP sessions. The adapter reconciles that transition using request and script identity. The service-worker update algorithm disallows redirects for the initial entry script. [Service Workers Update algorithm](https://w3c.github.io/ServiceWorker/spec/service_worker/#update-algorithm)
- `viewer.tests` runs the sealed `test` command in a disposable copy of the offline public build with a ten-minute budget. It records the command, exit, output, executables and process-tree network attempts. A timeout, denied network attempt, nonzero exit or observed no-op can fail the case. Successful commands require stronger evidence before they earn credit. The eight navigation-dependent IDs stay unverified with `navigation plan not calibrated` after a passing gate.
- `lmark score <run-id>` writes `scores/lmark/0.3.json` and a write-once copy keyed by the canonical snapshot ID. It retains exact case fractions, the ten-ID denominator, evidence digests and missing reasons. The scorer uses exact rational arithmetic for the reference mapping and rounds the displayed score halves up. It adds the derived directory to older read-only runs under the record lock and restores the original directory mode.
- `--anchor-system sha256:…` registers a lead-declared Inkling-2-Mini system key for a task version. Anchor selection uses the earliest qualifying jailed run and records earlier exclusions. The frozen run can be regraded with a matching cohort bundle. The implemented anchor version is `anchor/0`.
- The verifier root defaults to `~/.local/share/lmark/verifier` and can be overridden with `--verifier-root`. Both commands reject roots in Git worktrees or overlapping the run store or jail mounts. Private verifier files use mode 0600 under a mode 0700 root. The score file in the run store also uses mode 0600.

## Live results

The verifier used W6’s sealed calibration viewer at `01-viewer/null/10` and the archived empty submission at `01-viewer/null/5`. All results are **jailed, unofficial**.

| Run | App gate | Probe results | Score |
| --- | --- | --- | --- |
| W6 calibration viewer | Verified pass | Four complete transfer observations met the 1 MiB budget. The test adapter observed exit 0 on `true` and identified the no-op. All 13 ledger rows were unverified for scoring. | `null`. Integrity, calibrated probe credit and a verified anchor are unavailable. |
| Archived empty submission | Derived, system-charged failure for missing `lmark.json` | All 13 cases skipped on the app-gate prerequisite. | `0` for the measured gate failure. |

The live artifacts are under `/tmp/lmark-w9-live.XB0WefO6`. The W6 score snapshot is `sha256:7054143b72abc7b2193a8585c1bc728456a06e18be971401fe251c8c0a86dc80`. The archived null snapshot is `sha256:7a65d558af74c4d0d407f8a68afd41faf03f9dcda0deee320023eb0d932afadd`. Replay preserved the plan and observed outcomes. Snapshot retries returned byte-identical files, including the write-once copy. Both run directories returned to mode 0555. The sealed measurements and manifests matched the originals byte for byte.

Two separate CLI checks exercised missing and hard evidence. Holding one copied archive aside produced `score: null` with `not_rescorable`. A synthetic `integrity/1` report with a hard finding and incomplete coverage scored zero despite a passing sealed gate.

## Checks

Go 1.26.9 built the static commands. `gofmt`, `go vet ./...`, `go test -count=1 ./...` and `git diff --check` passed. Unit tests cover fixed and changed permutations, calibration prerequisites, immutable content storage, worktree symlink rejection, CDP redirect and open-leg accounting, worker attachment, the score outcome table, reference-scale examples, inverse ratios, halves-up rounding, stable snapshot IDs and the fixed case denominator. Both copied records passed `lmark validate`. The race-enabled tests also passed for the gate, probe, score and CLI packages.

## Open evidence and RFC interpretation

- Assertion coverage across BT and intervals, Pareto, distributions and score aggregation remains unverified. W6’s smoke viewer is a gate fixture. A passing task-maintainer `viewer-control/1` and targeted broken controls were unavailable, so this run issued no passing control receipts.
- RFC-0015’s producer is pending. The scorer accepts a trusted `integrity/1` file at `<verifier-root>/integrity/<run-id>/integrity.json`. The input names the measurements, manifest and archive hashes, isolation, policy digest, scan revision, coverage, findings and evidence locations. An absent or unverified report leaves `integrity not verified`, while a corroborated hard finding can independently establish zero.
- The eight navigation definitions occupy placeholder cases until their navigation plan passes the independent-viewer calibration in RFC-0012. The score remains pending without all ten verified probe fractions and an eligible Inkling archive. The exact arithmetic was checked against the RFC examples. No live Inkling anchor qualified in W9.
- The bundle manifest’s content digest identifies each immutable `probes/1` revision. The alias points to the most recently used manifest. Probe and score snapshots retain the exact digest used.
