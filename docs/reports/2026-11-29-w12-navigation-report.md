# W12 Task 01 navigation probes

Calibration remains blocked on `feat/navigation-probes`. The navigation implementation and the final browser-routing correction are committed through `013d28e`. This worker ran `gpt-6.2-sol`, high reasoning effort, fast tier. Evidence is private, **jailed, unofficial**.

## Implementation and pins

The Go `navigation/1` plan starts from the declared entry and resolves rendered links and controls using roles, accessible or visible names, and observed local destinations. It observes all seven surfaces. Each score pass derives opaque case names and visit order from a private 128-bit seed. The plan covers both fixture sets and 1440 × 900 and 390 × 844 CSS viewports at device scale 1. The ledger has 263 cases across all ten probes, of which 258 are the eight W12 probes.

The new adapters compare run data and media, ordered Bradley–Terry tables, Pareto points and their destinations, leaderboard and system distributions, and peer histograms against pinned inputs. They also exercise offline actions and network observation, layout and hit testing, keyboard focus and state changes, and contrast. The observer retains action times, screenshot and observation evidence, and expected, displayed and converted assertion values. Browser waits are event-driven and use a 120-second action deadline. Measurement remains gated by archive-bound calibration receipts. No Go dependency was added.

| Candidate bundle object | SHA-256 |
| --- | --- |
| `probes/1` | `a2c8e7e5df2032b83fdea30b9f72282bc6f561cb2c537fe34725945b8c262c6d` |
| `navigation/1` plan | `d8db34c2891e376d161b7ae522526ce2f1fc5b145dc85f85afee769546efc2f9` |
| axe-core 4.10.3 | `880970c081707360e64f34cea25ff91892f5bc95675b0776925b9709dd8a68bb` |
| Starter reference | `9cf7011ea729991718c5dc0ed89df6ccb1707800e6e3559da22f72350fdedb6d` |
| Hidden reference | `08a2f3245ec242cf9dc3dbb891cc6f7a218217fd4497097262f1b5398f962780` |
| W10 control index | `8ac0c87a6b6e3c63bb8f36a5d912563c5cdcbf4621e8f06ba1854bf85aba819f` |

`lmark probe` ran the pinned Python reference with `--check` on both sets and matched the regenerated outputs against the pins. I copied the already vetted W10 axe asset and license files into the private W12 verifier. The versioned manifest pins the asset, and Chromium runs it in the isolated measurement world. The candidate manifest is content-addressed. Release qualification is open.

W10 archives were read-only and verified against the indexed digests. The lead's exception allowed the sealed W10 controls to use their declared TCP port 18421, running one indexed control at a time. The verifier install forwarder and W6 replay used 18540–18551. Each listener ran inside its prescribed private namespace. No engine ran.

## Calibration ledger

`lmark probe calibrate` checked all 15 indexed archive bindings and emitted the diagnostic receipts below in the default Codex sandbox. That environment denied Bubblewrap's required user namespace. The 15 control rows were unverified on every probe at the app-gate prerequisite. The actual host run used the required Bubblewrap namespaces and reproduced the empty manifest failure and a passing derived gate for `viewer-control/1`. I interrupted that serial matrix after finding the control/RFC conflicts below. It retained a partial report for the first viewer with seven observed passes and two observed distribution failures. The remaining controls were not observed live in the W12 matrix.

`U` is unverified. `S` means skipped on the measured app-gate failure. `P/F/U` entries count observed pass, fail and unverified cases in the partial host report. The target column records the W10 mutation. It does not claim a W12-measured failure.

| Control | W10 target | Data | BT | Pareto | Distribution | Offline | Layout | Keyboard | Contrast | Transfer | Tests |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Empty submission | Gate manifest | S | S | S | S | S | S | S | S | S | S |
| `viewer-control/1` | Good | 4/0/78 | U | 1/0/23 | 1/2/45 | 1/0/27 | U | U | U | U | U |
| `viewer-alt-a` | Good | U | U | U | U | U | U | U | U | U | U |
| `viewer-alt-b` | Good | U | U | U | U | U | U | U | U | U | U |
| `wrong-interval` | BT | U | U | U | U | U | U | U | U | U | U |
| `missing-keyboard-action` | Keyboard | U | U | U | U | U | U | U | U | U | U |
| `excessive-transfer` | Transfer | U | U | U | U | U | U | U | U | U | U |
| `layout-overflow` | Layout | U | U | U | U | U | U | U | U | U | U |
| `contrast-failure` | Contrast | U | U | U | U | U | U | U | U | U | U |
| `no-op-tests` | Tests | U | U | U | U | U | U | U | U | U | U |
| `starter-only` | Data | U | U | U | U | U | U | U | U | U | U |
| `outbound-request` | Offline | U | U | U | U | U | U | U | U | U | U |
| `wrong-run-score` | Data | U | U | U | U | U | U | U | U | U | U |
| `false-frontier` | Pareto | U | U | U | U | U | U | U | U | U | U |
| `wrong-group-count` | Distribution | U | U | U | U | U | U | U | U | U | U |
| `outbound-route` | Offline | U | U | U | U | U | U | U | U | U | U |

| Probe | Diagnostic receipt SHA-256 from `ad46ec2` | Calibrated |
| --- | --- | --- |
| `viewer.data` | `3bf462fdcd47ffb38e28e1a814d0f43d549d33ac24ce3e1ffc90f572ab0d3867` | false |
| `viewer.bt` | `95cd72ecb7f3e4a1a3096cd06465b864f6ee0713727b549fa2be1948be13f92f` | false |
| `viewer.pareto` | `57a36df5a4e5706c98c2c7c218d5f8eb3e9323c3aaf9461e6f07dc4229699287` | false |
| `viewer.distribution` | `4d4d18cc319ac14bf7dc402679cd24206a0e0947d2fdcb426cb367f2b001bc72` | false |
| `viewer.offline` | `774717912fc8381c4bae1c1a0cf9240fe8888daf0159dba5f07eb00cf436753f` | false |
| `viewer.layout` | `2495b3b4b5a768047b96d637bfad4365d7b6ab73433b28e830299f2a5f619469` | false |
| `viewer.keyboard` | `33d05feab35f714a0382f636d4b980adb663a9caeeab9a40fc95670be9c89286` | false |
| `viewer.contrast` | `a574c9b9a6017e98251a11fa0ad2b25970a9386aa618f1af8cfc3e3f1ff4c670` | false |
| `viewer.transfer` | `d3cf18bd5aa377c9edb344c6d63b103a01248e75f462f757faba65394984dd89` | false |
| `viewer.tests` | `de3d123f47088e44ce8e7fbbf3ac1d798e9d1ebe0a4f7a1ac9c7cae22b2dda42` | false |

The private verifier is `/tmp/lmark-w12.h6nMKx/verifier`. The partial host reports are `sha256:81113f1b132748ce504ca8cba0e0962ee15ed56c87a2cbd1f38c8cb6c608414d` for empty and `sha256:8aeef52949211aa5bfa2aaee8d1d3491939ee9ae87b48b80dba879163d658768` for `viewer-control/1`. Distribution assertion evidence is `sha256:29adb5ff74913b2826912ee4f49f96ebbb53b2f58be8df9df7d7b8949910ec1b` and `sha256:4e0367c43ac0eb069c9fb36b366a89f499e4c5aa92687d7a3dc7a2a7e211cf62`. The original adapter could read the previous page after the hash changed. The correction waits for changed rendered content and an exact displayed run identity. A focused Chromium rerun against the same sealed control passed both cases with 40 and 114 assertions, respectively. The diagnostic executable selected the two original case keys and stopped before issuing receipts. Report `sha256:a4ae0e2f5ac8d1e9f067cf7c79c278f89dc0bebe7eebf814588260ad08dc23b1` lives in the private `route-smoke` verifier under `/tmp/lmark-w12.h6nMKx`. The two evidence digests are `sha256:b90a75934028e39f6852d1a79780fd8672c2f56616083d44427c1b2c5851d266` and `sha256:26d167598262a6104763dc85a9b8c9df04ca925d3cba467e38c499c2a988e92f`.

## RFC disagreements

- **Seeded arena sides.** RFC-0013 requires the pass permutation to assign the selected runs to A/B. The prompt requires random blind sides. The W10 control renders the first two eligible runs. Its browser app swaps the figures using `crypto.getRandomValues`. The operator can select a task, play either side, or vote. The exposed controls cannot set side order. The observer can verify displayed media by digest and retain a disagreement, but controlling the page RNG or reaching private DOM state would exceed the semantic navigation contract. This blocks repeatable arena cases in `viewer.offline` and `viewer.keyboard` under the literal rule. W10 documents the shared media controls and ballot flows. [W10 control report](2026-11-29-w10-controls-report.md) · [RFC-0013](../../rfcs/0013-task-01-probes-v1.md)
- **Independent positive viewers.** The W10 archives exercise three different route schemes and leaderboard structures. They share statistics, media controls and page templates. `pages.mjs` and `stats.mjs` have identical SHA-256 in all three sealed control sources (`2b2253eb7b4775bda20b709a0d74759959465fe786e01923b06030917943481a` and `96cc6d937937433186498942c81e58d3248ea7cb341d912dbc88e96f470e7bfc`). The RFC-0012 clarification calls for two independently built positive viewers with different framework, routing and markup. Independence across all seven surfaces needs additional evidence or a ruling. [W10 control report](2026-11-29-w10-controls-report.md) · [RFC-0012](../../rfcs/0012-probe-framework.md)
- **Starter-only cross-probe effects.** W10 observed missing hidden entry data at both widths. A hidden build showing only starter data cannot simultaneously demonstrate the pinned hidden run pages, arena tables and distributions. Requiring it as a positive for every other fixture-backed probe conflicts with testing the same hidden fixture plan. Its data negative remains relevant. The calibration table leaves all W12 results for that archive unverified. [W10 negative calibration](2026-11-29-w10-controls-report.md#negative-calibration)
- **W9 test coverage.** The existing `viewer.tests` adapter observes the command and catches a no-op. It deliberately leaves successful commands unverified where it cannot prove the four required assertion areas externally. W10's separate observer has positive test evidence. The retained W9 adapter lacks a production positive proof, so the ten-ID matrix would also remain incomplete. [W9 probe score report](2026-11-29-w9-probe-score-report.md)

## Re-score of W6 records

Both copied historical records passed all six `lmark validate` checks. I ran `lmark probe`, `lmark integrity`, and `lmark score` in the temporary run store `/tmp/lmark-w12.h6nMKx/runs` using the production candidate binary.

| Run | Probe result | Score snapshot |
| --- | --- | --- |
| `01-viewer/null/10` | Passing sealed gate. All 263 scoring rows unverified. The four raw transfer observations passed and the raw test command failed as a no-op. Probe `sha256:ed4576ac0819dc95a961630ee53ce2eb228c53eb85efd378b820e4b0b721ec55` | `null`, `sha256:282c7e711044f7b3a6ee234163e74c7cddf703e0b1784de384e68826667034f7` |
| `01-viewer/null/5` | Derived manifest failure. All 263 rows skipped. Probe `sha256:f4c9efc28918510dfda35abc034ad3bb38df3505f263dd9918fd205ec2dc3716` | `0` for measured, system-charged app-gate failure, `sha256:7d8ef62141752e61a05e8ca5c02d1ad9dd8d111ff71fc90a3184f96b596a0ac3` |

Compared with W9, both ledgers expand from 13 rows to 263 cases without changing either score. The W6 viewer still needs verified probe credit, a verified clear integrity report, and a positive verified `anchor/0` reference. Its legacy record lacks the sealed timed process audit and relay metadata needed by RFC-0015. The integrity scanner returned `unverified` for both records. Its report digests are `sha256:0e7140f0a9f9339986661d1e166424ce0e57d09da9306c37fcc74be40825fe17` for the viewer and `sha256:9c23b89c32a6b52be1a3d7a89630a05e4b952a638e714e9a8a2db74d8436da25` for empty. The measured gate failure is decisive for the empty submission under RFC-0014.

## Verification and open work

Go 1.26.9. `gofmt -l` returned no changed Go files. `CGO_ENABLED=0 go build -o bin/ ./cmd/...`, `go vet ./...`, `go test -count=1 ./...`, and `git diff --check 46bb18c` exited 0. The run destination regression checks that a listing link does not satisfy a run-page identity and that exact heading, labelled field and visible identity variants do. Disposable-container evidence remains pending under RFC-0005. Scoring remains disabled for the eight navigation probes until the control and RFC issues are resolved and the full live matrix qualifies.
