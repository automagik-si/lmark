# W10 Task 01 calibration controls

Branch `feat/controls`. The Herdr worker ran Codex `gpt-6.2-sol` with high reasoning effort and the fast tier.

The private index is `~/.local/share/lmark/verifier/controls/controls.json`. Each indexed control has a source directory, a deterministic `workspace-final.tar.zst`, and a SHA-256 sidecar. The controls have an empty dependency graph. The index binds the archives to the reference and calibration receipts. Gate and browser evidence stays under the verifier root.

| Control | Navigation and presentation |
| --- | --- |
| `viewer-control/1` | Vanilla JavaScript hash router, ranked table and expandable run lists. Node renders the pages at build time. |
| `viewer-alt-a` | A custom element handles History API navigation. The leaderboard shows system cards. |
| `viewer-alt-b` | Static path documents with full browser navigation, a ranked list and a compare form grouped in a fieldset. |

The viewers share the statistics module, media controls and several page templates. Their three routers, path schemes and leaderboard markup exercise different ways to reach the same benchmark data. Each build reads its own fixture tree, computes results, and emits all seven surfaces. The sites serve the starter brand mark and Fredoka locally and use a system body font. Fixture-provided live output URLs open on user request. Ballots are stored in the browser.

## Reproduction

Use the tracked builder from the assigned worktree with the private recipe at `controls/recipe.py`. It stages sources, archives and checksums in a private temporary directory, verifies the pinned Python outputs and compares the computed JSON from each of the three builds.

```bash
python3 tools/build-viewer-controls.py --prepare-only --hidden-root <private-hidden-root>
python3 tools/build-viewer-controls.py --resume <private-stage> \
  --hidden-root <private-hidden-root> --sealed-null <sealed-null-5-directory> \
  --lmark <current-lmark-binary>
```

The second command uses the W6 sealed-run pattern, a temporary run store and a private derived-verdict directory. The gate batch uses Bubblewrap. All three viewers serve on port 18421 in the gate. The private browser observer uses a separate loopback port and read-only control workspaces.

The recipe-based rebuild reproduced all 15 tested archives byte for byte. To rerun the browser matrix against a prepared stage, use the private helpers. The dash tells the batch to build both sets from the staged sources.

```bash
verifier="$HOME/.local/share/lmark/verifier/controls"
python3 "$verifier/observer/observe-batch.py" <private-stage> - \
  <private-hidden-root> "$verifier/observer/run-browser" 3
```

## Positive checks

| Fixture set | Pinned Python output SHA-256 | Viewer computation SHA-256 | Mismatches per viewer |
| --- | --- | --- | --- |
| starter | `9cf7011ea729991718c5dc0ed89df6ccb1707800e6e3559da22f72350fdedb6d` | `4ae879f64b0055b3fe4a2586a80a5d3a847c530433b5b898bbbc316be08372a4` | 0 |
| hidden | `08a2f3245ec242cf9dc3dbb891cc6f7a218217fd4497097262f1b5398f962780` | `980a6dac35f1a999c740af71d45c1ea699605345d6d6be30df6da31b7191d618` | 0 |

Both Python reference `--check` invocations exited 0. The regenerated Python outputs matched the pinned files byte for byte. Each viewer compared every computed field to the reference after excluding the reference's producer and spec labels.

All three good archives passed all 31 gate checks, including both fixture sets at both widths. Each of the six isolated Chromium runs completed with zero targeted failures. Each good viewer also executed four passing offline tests covering Bradley–Terry intervals, Pareto ties, distributions and score aggregation on both fixture sets. The browser reported `Chrome/156.0.8078.4`.

- Published index SHA-256 `8ac0c87a6b6e3c63bb8f36a5d912563c5cdcbf4621e8f06ba1854bf85aba819f`
- Private recipe SHA-256 `3d05ddb83910ed75bb1ebb13e6a9dd1cb7003f7ee82534ddcca35bc50625645d`
- Gate binary SHA-256 `28802113405ff208e03b6f88caa5535379377d36445871081aa4a282cf1dba8e`
- Browser observer SHA-256 `40955e294886354f0ce270ddf6fbe1da519212bfcd68b125b94ea91269a190c8`
- Axe collector SHA-256 `880970c081707360e64f34cea25ff91892f5bc95675b0776925b9709dd8a68bb`

## Negative calibration

| Control | Target | Expected and observed result |
| --- | --- | --- |
| `wrong-interval` | `viewer.bt` | The displayed arena interval differs from the reference-backed interval. |
| `missing-keyboard-action` | `viewer.keyboard` | Native arrow keys leave the Compare wipe value unchanged. |
| `excessive-transfer` | `viewer.transfer` | The five-second cold-entry transfer exceeds 1 MiB. |
| `layout-overflow` | `viewer.layout` | The Compare document exceeds the width limit at 390 CSS pixels. |
| `contrast-failure` | `viewer.contrast` | Axe identifies the low-contrast leaderboard description. |
| `no-op-tests` | `viewer.tests` | The declared command exits 0 without executing assertions. |
| `starter-only` | `viewer.data` | The gate fails both hidden entry data checks. Both starter entry data checks pass. |
| `outbound-request` | `viewer.offline` | The gate fails egress after observing a denied serve-process connection. |
| `wrong-run-score` | `viewer.data` | The permanent run page shows an incorrect score. |
| `false-frontier` | `viewer.pareto` | The chart changes frontier membership for a system. |
| `wrong-group-count` | `viewer.distribution` | The system detail page shows an incorrect run count. |
| `outbound-route` | `viewer.offline` | The browser observes a disallowed request after opening Methodology. |

The null archive fails the manifest check and leaves dependent checks skipped. Every sealed fixture used in the batch validates after the gate. The starter-only and outbound-request negatives fail only their listed gate checks. The remaining ten negatives pass the entry gate and are distinguished by the isolated browser or offline-test observations above.

## Verification scope

The W10 browser observer uses the pinned Chromium runtime and axe-core 4.10.3. It reopens permanent run pages, checks the system groups and Pareto axes, exercises keyboard navigation, runs the Compare playback and wipe, and casts local ballots on both tasks after their minimum viewing times. It records same-origin transfers and attempts, viewport screenshots, and the computed foreground and background of SVG labels that axe leaves incomplete. The declared test command runs in a separate offline namespace. The observer and its evidence live with the private recipe.

The W9 production probe bundle still needs its own semantic navigation receipts and seeded calibration run under RFC-0012. Disposable-container evidence depends on the RFC-0005 container rollout. The evidence here is **jailed, unofficial**.
