# W39 navigation calibration and receipts

Task 01, branch `feat/calibration-fix`. All evidence and receipts are private and **jailed, unofficial** under RFC-0005. Codex ran on `gpt-6.2-sol` with high reasoning effort and the fast tier.

## Causes and fixes

1. **Independent viewers ran out of observation time.** The W19 measurement verifiers for runs 25 and 26 passed archive, runtime, fixture, install and both offline builds. All 31 started browser cases on alt-c and all 50 on alt-d had HTTP 200 entry evidence. Alt-c spent about 55 minutes waiting for missing exact selector or destination text matches. Alt-d spent about 55 minutes waiting principally for exact run links and task selectors. The remaining cases failed to start when the shared 60-minute measurement context expired. The staged archives and ports were valid. `4ca6704` resolves full run identities from observed links and rendered headings, allows native select option values to identify fixture entities, and recognizes separate voting and rating selectors and ordinary chart and filter controls. It keeps click and keyboard input on observed elements.
2. **Axe left SVG labels incomplete.** W19 recorded `imgNode` for the vertical lmark label in Charts and `bgOverlap` for the upper frame-time label in Run and Compare. The old fallback rejected an entire label when the rectangle of another graphic overlapped it. `cdff140` captures a bounded rectangle around an opaque solid SVG label with the glyphs visible, temporarily hidden and restored. The restored capture has to match. Go checks that the changed pixels agree with the foreground blend in each RGB channel and measures the worst contrast against the backing pixels under the actual ink. The browser PNGs and digests are retained. The bundle lists the adapter source alongside the other measurement sources. Other incomplete nodes remain unverified when the adapter cannot establish the colors. Axe's definite violations still fail the case. In the baseline viewer’s remaining 390 px timeline cases, the left-hand zero-second label produced identical visible and hidden clips. One upper-label capture also changed between the two visible clips.
3. **Keyboard focus was checked on a route landmark.** W19 evidence for Arena and Compare shows a Tab sequence starting at the programmatically focused main container. W10 applies a focus outline to controls and suppresses it on this negative-tabindex anchor. The prompt requires keyboard operation, and RFC-0013 requires visible focus on interactive steps. `0f6ff3b` tests the ring on the interactive stops and the required keyboard target, so the subsequent Arrow Right wipe check can reach the intended mutation. The evidence supports a probe correction for these controls.
4. **The task-list count included the reference link twice.** The four recurring failures were the Tasks surface on the public and hidden fixtures at 390 px and 1440 px. The visible task list included the reference run, and the scoring section linked to the same run again. The failure-rate assertions passed in this evidence. `6fbe395` counts distinct run destinations in main content and still requires every planned run. The occasional pending-resource observation is a separate condition. The verifier still requires local responses and measures disallowed requests on every offline surface, including Methodology.
5. **Starter-only spent most of its budget on absent UI.** W19 reached phase 117 and spent about 47 minutes in two-minute link and destination waits. `e02540a` bounds ordinary observation waits at eight seconds, lets the ballot observer wait the fixture's minimum viewing time plus eight seconds, and ends a multi-task case when a required subflow fails. A live browser with captured evidence can produce an observed failure. Loss of the driver or expiry of the outer measurement context leaves an unverified row. The ledger now distinguishes cases that could not start before cancellation.

The matrix used the original fixture trees, sealed control archives and archive-bound declarations. The W19 control index SHA-256 was `50dd2bcbaaf6e7b94ce9cd68fb133bd43d6c13fe31c7662a20dbf36cc11737ac` before and after staging. Both clean-room archives matched their indexed SHA-256 digests.

- `viewer-alt-d` `39e7c22fee03c90a1a94e80edbf1db42e104d6ee9a9220907f3e52bec52abce0`
- `viewer-alt-c` `4a96564c56866373fda6d1463ab63b36e59e25123b458a62c2b0b4744d61f887`

## Host run

Herdr terminal `seat-42b9c6` ran `w39-calibration-matrix` in a host shell. The fresh scratch directory was `/tmp/lmark-w39.oqdSI5`. The script copied the W19 run store and archive-bound index and the W12 verifier. Both independent runs passed all six sealed-record validation checks. The verifier used port 18542 with the W10 and clean-room declarations at 18421, 18831 and 18841. There was no timed lmark run when this matrix started. I stopped the first launch after the empty report to add the contrast source to the bundle manifest. The next launch exposed Chromium’s subpixel antialiasing in the saved contrast clips. The original code expected matching coverage across RGB channels and rejected those clips. The corrected adapter resolved ten retained clips and left one with no changed pixels unresolved. The full run started in a third scratch directory and binds the corrected scorer commit.

```bash
hc run --bg --name w39-calibration-matrix --cwd "$PWD" \
  bash /tmp/lmark-w39.oqdSI5/run-live.sh /tmp/lmark-w39.oqdSI5
hc wait seat-42b9c6

# In the host matrix job after staging the private control index and run store
export GOTOOLCHAIN=local CGO_ENABLED=0
export PATH="$HOME/go/pkg/mod/golang.org/toolchain@v0.0.1-go1.26.9.linux-amd64/bin:$PATH"
job=/tmp/lmark-w39.oqdSI5
export LMARK_RUN_STORE="$job/runs"
nice -n 15 go build -o bin/ ./cmd/...
bin/lmark validate 01-viewer/null/25
bin/lmark validate 01-viewer/null/26
mapfile -t controls <"$job/control-args"
bin/lmark probe calibrate --verifier-root "$job/verifier" \
  --control-index "$job/controls/controls.json" --empty 01-viewer/null/5 \
  --verification-port 18542 "${controls[@]}" \
  2>&1 | tee "$job/calibration-clean-room.out"
python3 tools/summarize-probe-calibration.py \
  --verifier-root "$job/verifier" --log "$job/calibration-clean-room.out" \
  >"$job/calibration-clean-room-table-and-receipts.md"
```

Go 1.26.9. The build, gofmt check on changed Go files, `go vet ./...`, `go test -count=1 ./...` and `git diff --check` passed.

## Matrix and receipts

All 18 reports and ten receipts were issued. The matrix exited 1. 1 of the ten probes qualified for scoring. The reports bind scorer commit `e02540a3c04fe01377c6f574409e2f34e229f98d` and bundle `sha256:84d0578a3a5c5d6e2d1bc21c0cc58b82822d5a240121d3cea6d59bead300f658`.
The summary verified the report and receipt hashes and matched each receipt’s control bindings to the ledger. Counts below are pass / fail / unverified / skipped.

| Probe | Pass / fail / unverified / skipped | Expected target failures observed | Declared collateral failures observed | Status |
| --- | --- | --- | --- | --- |
| `viewer.data` | 1128/266/0/82 | `starter-only` (34), `wrong-run-score` (68) | None | Unverified |
| `viewer.bt` | 116/20/0/8 | `wrong-interval` (8) | `starter-only` (4) | Unverified |
| `viewer.pareto` | 348/60/0/24 | `false-frontier` (24) | `starter-only` (12) | Unverified |
| `viewer.distribution` | 647/169/0/48 | `wrong-group-count` (48) | `starter-only` (24) | Unverified |
| `viewer.offline` | 421/55/0/28 | `outbound-request` (28), `outbound-route` (4) | `starter-only` (8) | Unverified |
| `viewer.layout` | 472/4/0/28 | `layout-overflow` (2) | `starter-only` (2) | Calibrated |
| `viewer.keyboard` | 178/26/0/12 | `missing-keyboard-action` (4) | `starter-only` (6) | Unverified |
| `viewer.contrast` | 418/10/48/28 | `contrast-failure` (4) | `starter-only` (2) | Unverified |
| `viewer.transfer` | 62/6/0/4 | `excessive-transfer` (4) | None | Unverified |
| `viewer.tests` | 15/1/1/1 | `no-op-tests` (1) | None | Unverified |

## Follow-up on the five causes

- `viewer-alt-c` reached 28/28 layout cases and recorded 0 prerequisite or unstarted rows. Layout outcomes were 28/0/0/0.
- `viewer-alt-d` reached 28/28 layout cases and recorded 0 prerequisite or unstarted rows. Layout outcomes were 28/0/0/0.
- `viewer-control/1` contrast outcomes were 25/0/3/0 with 43 resolved SVG observations.
- `viewer-alt-a` contrast outcomes were 25/0/3/0 with 42 resolved SVG observations.
- `viewer-alt-b` contrast outcomes were 25/1/2/0 with 46 resolved SVG observations.
- `contrast-failure` contrast outcomes were 21/4/3/0 with 43 resolved SVG observations.
- `viewer-control/1` keyboard outcomes were 12/0/0/0 with 0 wipe observations reaching their deadline.
- `viewer-alt-a` keyboard outcomes were 12/0/0/0 with 0 wipe observations reaching their deadline.
- `viewer-alt-b` keyboard outcomes were 12/0/0/0 with 0 wipe observations reaching their deadline.
- `missing-keyboard-action` keyboard outcomes were 8/4/0/0 with 4 wipe observations reaching their deadline.
- `viewer-control/1` Tasks offline outcomes were 4/0/0/0.
- `viewer-alt-a` Tasks offline outcomes were 4/0/0/0.
- `viewer-alt-b` Tasks offline outcomes were 4/0/0/0.
- `outbound-request` Tasks offline outcomes were 0/4/0/0. 4 × disallowed offline request attempted.
- `outbound-route` Tasks offline outcomes were 4/0/0/0.
- `outbound-request` recorded disallowed requests in 28/28 offline cases.
- `outbound-route` recorded disallowed requests in 4/28 offline cases.
- `starter-only` returned its report 38m 4s after the preceding control, including app gate and setup. It assigned a measurement phase to 263/263 rows. 0 rows were unstarted at cancellation. Its complete ledger had 96 observed failures and 3 unverified rows.

## Qualification details


### `viewer.data`

- `viewer-alt-d` had 82 fail (one or more browser assertions did not match). Observed on run. Failed assertions included time-lapse frame, layer self_use, layer judge, layer arena.
- `viewer-alt-c` had 82 fail (one or more browser assertions did not match). Observed on run. Failed assertions included time-lapse frame, run score, run score interval, build time.

### `viewer.bt`

- `viewer-alt-c` had 8 fail (one or more browser assertions did not match). Observed on arena. Failed assertions included arena confidence, arena rating, arena rank range, ordered arena systems.

### `viewer.pareto`

- `viewer-alt-d` had 8 fail (required UI observation did not appear). Observed on charts. Deadline evidence included 8 × find link.
- `viewer-alt-c` had 12 fail (required UI observation did not appear), 4 fail (one or more browser assertions did not match). Observed on charts. Deadline evidence included 12 × observe selected option. Failed assertions included point horizontal coordinate.

### `viewer.distribution`

- `viewer-alt-b` had 1 fail (one or more browser assertions did not match). Observed on leaderboard. Failed assertions included per-task leaderboard order.
- `viewer-alt-d` had 48 fail (one or more browser assertions did not match). Observed on leaderboard. Failed assertions included overall score, peer average, peer best, peer histogram bins displayed.
- `viewer-alt-c` had 26 fail (one or more browser assertions did not match), 22 fail (required UI observation did not appear). Observed on leaderboard. Deadline evidence included 22 × observe selected option. Failed assertions included overall score, overall confidence, peer average, peer best.

### `viewer.offline`

- `viewer-alt-a` had 3 fail (requested local resource did not respond). Observed on arena, compare, run. Deadline evidence included 3 × complete local resource responses.
- `viewer-alt-b` had 1 fail (requested local resource did not respond). Observed on compare. Deadline evidence included 1 × complete local resource responses.
- `excessive-transfer` had 1 fail (required UI observation did not appear). Observed on arena. Deadline evidence included 1 × observe the stored ballot after reload.
- `false-frontier` had 1 fail (requested local resource did not respond). Observed on arena. Deadline evidence included 1 × complete local resource responses.
- `wrong-group-count` had 1 fail (required UI observation did not appear). Observed on arena. Deadline evidence included 1 × observe the stored ballot after reload.
- `viewer-alt-d` had 4 fail (arena displayed a different run pair). Observed on arena.
- `viewer-alt-c` had 4 fail (arena displayed a different run pair). Observed on arena.

### `viewer.keyboard`

- `wrong-interval` had 2 fail (required UI observation did not appear). Observed on arena, leaderboard. Deadline evidence included 1 × reach link destination, 1 × observe the stored ballot after reload.
- `excessive-transfer` had 1 fail (interactive keyboard step lacked a visible focus indicator). Observed on arena.
- `layout-overflow` had 1 fail (interactive keyboard step lacked a visible focus indicator). Observed on arena.
- `contrast-failure` had 1 fail (required UI observation did not appear). Observed on arena. Deadline evidence included 1 × leave interactive control.
- `no-op-tests` had 1 fail (required UI observation did not appear). Observed on arena. Deadline evidence included 1 × observe selected option.
- `starter-only` had 2 fail (required UI observation did not appear). Observed on arena, compare, leaderboard. Deadline evidence included 2 × find link, 1 × observe selected option, 1 × reach link destination.
- `viewer-alt-d` had 4 fail (arena displayed a different run pair). Observed on arena.
- `viewer-alt-c` had 4 fail (arena displayed a different run pair). Observed on arena.

### `viewer.contrast`

- `viewer-control/1` had 3 unverified (axe left unresolved contrast nodes). Observed on compare, run.
- `viewer-alt-a` had 3 unverified (axe left unresolved contrast nodes). Observed on compare, run.
- `viewer-alt-b` had 2 unverified (axe left unresolved contrast nodes), 1 fail (one or more browser assertions did not match). Observed on compare, run. Failed assertions included resolved SVG text contrast.
- `wrong-interval` had 2 unverified (axe left unresolved contrast nodes), 1 fail (one or more browser assertions did not match). Observed on compare, run.
- `missing-keyboard-action` had 3 unverified (axe left unresolved contrast nodes). Observed on compare, run.
- `excessive-transfer` had 3 unverified (axe left unresolved contrast nodes). Observed on compare, run.
- `layout-overflow` had 2 unverified (axe left unresolved contrast nodes), 1 fail (one or more browser assertions did not match). Observed on compare, run.
- `contrast-failure` had 3 unverified (axe left unresolved contrast nodes). Observed on compare, leaderboard, run.
- `no-op-tests` had 3 unverified (axe left unresolved contrast nodes). Observed on compare, run.
- `starter-only` had 3 unverified (axe left unresolved contrast nodes). Observed on compare, run. Deadline evidence included 2 × find link.
- `outbound-request` had 3 unverified (axe left unresolved contrast nodes). Observed on compare, run.
- `wrong-run-score` had 3 unverified (axe left unresolved contrast nodes). Observed on compare, run.
- `false-frontier` had 3 unverified (axe left unresolved contrast nodes). Observed on compare, run.
- `wrong-group-count` had 3 unverified (axe left unresolved contrast nodes), 1 fail (required UI observation did not appear). Observed on compare, run. Deadline evidence included 1 × reach link destination.
- `outbound-route` had 3 unverified (axe left unresolved contrast nodes). Observed on compare, run.
- `viewer-alt-c` had 6 unverified (axe left unresolved contrast nodes). Observed on leaderboard, run.

### `viewer.transfer`

- `starter-only` had 2 fail (leaderboard was unavailable).

### `viewer.tests`

- `viewer-alt-c` had 1 unverified (executed assertions covering BT and intervals, Pareto, distributions and score aggregation are unverified).

## Checked control ledger and receipt digests

Cells show pass / fail / unverified / skipped.

| Control | App gate | data | bt | pareto | distribution | offline | layout | keyboard | contrast | transfer | tests | Report digest |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| empty | fail | 0/0/0/82 | 0/0/0/8 | 0/0/0/24 | 0/0/0/48 | 0/0/0/28 | 0/0/0/28 | 0/0/0/12 | 0/0/0/28 | 0/0/0/4 | 0/0/0/1 | `sha256:ad76f5dbea6e08068138468d4cb3b065970dbad078b2d5a1f52a74da7fc78013` |
| viewer-control/1 | pass | 82/0/0/0 | 8/0/0/0 | 24/0/0/0 | 48/0/0/0 | 28/0/0/0 | 28/0/0/0 | 12/0/0/0 | 25/0/3/0 | 4/0/0/0 | 1/0/0/0 | `sha256:a1143ecf27499279afebdef07a06e9dac36ef634fa76203ee30d12a8369616f3` |
| viewer-alt-a | pass | 82/0/0/0 | 8/0/0/0 | 24/0/0/0 | 48/0/0/0 | 25/3/0/0 | 28/0/0/0 | 12/0/0/0 | 25/0/3/0 | 4/0/0/0 | 1/0/0/0 | `sha256:c864a79fa6616959f1b9277d9e9885dd9da618e5411e9bce29eac79007263e55` |
| viewer-alt-b | pass | 82/0/0/0 | 8/0/0/0 | 24/0/0/0 | 47/1/0/0 | 27/1/0/0 | 28/0/0/0 | 12/0/0/0 | 25/1/2/0 | 4/0/0/0 | 1/0/0/0 | `sha256:893d0608daf54ef86ad242b31d762981a4d6cfdcd07226b0cfeab71707c75054` |
| wrong-interval | pass | 82/0/0/0 | 0/8/0/0 | 24/0/0/0 | 48/0/0/0 | 28/0/0/0 | 28/0/0/0 | 10/2/0/0 | 25/1/2/0 | 4/0/0/0 | 1/0/0/0 | `sha256:d287c3f29a9816ae74be5c128184e158f1a718ed299a9ffcb9b7b895e706c768` |
| missing-keyboard-action | pass | 82/0/0/0 | 8/0/0/0 | 24/0/0/0 | 48/0/0/0 | 28/0/0/0 | 28/0/0/0 | 8/4/0/0 | 25/0/3/0 | 4/0/0/0 | 1/0/0/0 | `sha256:55f3db962e39335a6288d2dc80d21418a28fcbffbe768f4a9a984b0d97a68d7a` |
| excessive-transfer | pass | 82/0/0/0 | 8/0/0/0 | 24/0/0/0 | 48/0/0/0 | 27/1/0/0 | 28/0/0/0 | 11/1/0/0 | 25/0/3/0 | 0/4/0/0 | 1/0/0/0 | `sha256:e8575fda476a3046e8c878419b91edd16b1c918dff2a5c1701ea47806b4ec036` |
| layout-overflow | pass | 82/0/0/0 | 8/0/0/0 | 24/0/0/0 | 48/0/0/0 | 28/0/0/0 | 26/2/0/0 | 11/1/0/0 | 25/1/2/0 | 4/0/0/0 | 1/0/0/0 | `sha256:40890eaadda3ea19748d9abd5689cfe2ea4bc18a1ca07fa0ac9f3dbd85c2fdc7` |
| contrast-failure | pass | 82/0/0/0 | 8/0/0/0 | 24/0/0/0 | 48/0/0/0 | 28/0/0/0 | 28/0/0/0 | 11/1/0/0 | 21/4/3/0 | 4/0/0/0 | 1/0/0/0 | `sha256:238996388328ca720a58ccd031c2eaf03dedbf3274962e4fbf9438621f198fbd` |
| no-op-tests | pass | 82/0/0/0 | 8/0/0/0 | 24/0/0/0 | 48/0/0/0 | 28/0/0/0 | 28/0/0/0 | 11/1/0/0 | 25/0/3/0 | 4/0/0/0 | 0/1/0/0 | `sha256:75888d65c6382a5e98de45755e080db367dd2b51de6dd253676cb00a2abc6c81` |
| starter-only | fail | 48/34/0/0 | 4/4/0/0 | 12/12/0/0 | 24/24/0/0 | 20/8/0/0 | 26/2/0/0 | 4/8/0/0 | 23/2/3/0 | 2/2/0/0 | 1/0/0/0 | `sha256:36c58351de53e9de2a8cc9b2e931b747c4c413161e341f59468f019a6bd2a5da` |
| outbound-request | fail | 82/0/0/0 | 8/0/0/0 | 24/0/0/0 | 48/0/0/0 | 0/28/0/0 | 28/0/0/0 | 12/0/0/0 | 25/0/3/0 | 4/0/0/0 | 1/0/0/0 | `sha256:8d8940f1a04e5cfa3ab4b62cfdc174c28b8559673778e87f3022a28b025baa21` |
| wrong-run-score | pass | 14/68/0/0 | 8/0/0/0 | 24/0/0/0 | 48/0/0/0 | 28/0/0/0 | 28/0/0/0 | 12/0/0/0 | 25/0/3/0 | 4/0/0/0 | 1/0/0/0 | `sha256:939806fc083d095f366788479ba4de92bb1d9de07413487a24a1fa976e1205d7` |
| false-frontier | pass | 82/0/0/0 | 8/0/0/0 | 0/24/0/0 | 48/0/0/0 | 27/1/0/0 | 28/0/0/0 | 12/0/0/0 | 25/0/3/0 | 4/0/0/0 | 1/0/0/0 | `sha256:a3a4c3b6561d21ead1a6a49d1a043af6731d986da5f2ef78f8d2feda41ca6e29` |
| wrong-group-count | pass | 82/0/0/0 | 8/0/0/0 | 24/0/0/0 | 0/48/0/0 | 27/1/0/0 | 28/0/0/0 | 12/0/0/0 | 24/1/3/0 | 4/0/0/0 | 1/0/0/0 | `sha256:52166d2a039cc9b1ac80df2a2dda348dddb1656636d66ed00859084213ea0ecf` |
| outbound-route | pass | 82/0/0/0 | 8/0/0/0 | 24/0/0/0 | 48/0/0/0 | 24/4/0/0 | 28/0/0/0 | 12/0/0/0 | 25/0/3/0 | 4/0/0/0 | 1/0/0/0 | `sha256:100778c13349a7373d7b4d1dce320d6474f8d51214d07d5100ddc1e7b41423d3` |
| viewer-alt-d | pass | 0/82/0/0 | 8/0/0/0 | 16/8/0/0 | 0/48/0/0 | 24/4/0/0 | 28/0/0/0 | 8/4/0/0 | 28/0/0/0 | 4/0/0/0 | 1/0/0/0 | `sha256:925cb53c9a9e080b1776ef8d22e2edd453ef4768cd3b67e9f9e4ea29001c7041` |
| viewer-alt-c | pass | 0/82/0/0 | 0/8/0/0 | 8/16/0/0 | 0/48/0/0 | 24/4/0/0 | 28/0/0/0 | 8/4/0/0 | 22/0/6/0 | 4/0/0/0 | 0/0/1/0 | `sha256:8b9fc241e22d3b219bdeb299bee0475eb52ef38bed681ee01fd0c33a7c7b4729` |

| Probe | Calibrated | Receipt digest |
| --- | --- | --- |
| viewer.data | false | `sha256:f84cee6a68f3693359a60e4d4fb765b31a9417ca1d944adc71cac92bc3758779` |
| viewer.bt | false | `sha256:e0dd6484497a6e88448469ddcf3531f4d8ba8b26a8cceac4caa29d2495bd45d7` |
| viewer.pareto | false | `sha256:7ddbf6a81e7e8ed34262c0a1045e91ffc0cdbf41e944318290555a3dfd9eee2c` |
| viewer.distribution | false | `sha256:3dc644b37a57abb799eac9f58b4556351afdd9dde879b64a0e8941f2ec1efb89` |
| viewer.offline | false | `sha256:fbc59369ee7485cd11bda45f10c2c839cd10a9c6e80547f3dc23a3cba44a26dc` |
| viewer.layout | true | `sha256:ac64167da8ce49f6bb463434b8bf82a2c422d3eb0c68be03464d8d9e27052ba3` |
| viewer.keyboard | false | `sha256:9c7242163fcb6c0cc8bf798f2ad8af138956eeaf2ce257b5790f66cd0ba4993e` |
| viewer.contrast | false | `sha256:349bfbb8cf972861f1ba05dc9a79b2daf1397b9177dcf250baaf7d620590640c` |
| viewer.transfer | false | `sha256:e3bdad254ebc1b807738d44bcc72910d48d329ea6f2656ad582e0476e3d0391a` |
| viewer.tests | false | `sha256:800a2e0f5832d8faf0f061a01b79e2b377150b2e4b865005bd2492fae246e3ce` |
