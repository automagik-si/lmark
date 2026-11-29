# W16c clean-room viewer

Implemented `viewer-alt-c` on `feat/viewer-alt-c2`. The [control folder](/home/user/.local/share/lmark/verifier/controls/viewer-alt-c) contains the editable source, `workspace-final.tar.zst`, its checksum, and `entry.json`. The local viewer serves on port 18831. The lead owns index registration and formal navigation calibration.

## Viewer

Lit custom elements render the leaderboard, charts, run records, comparison, tasks, arena, and methodology. The History API router assigns permanent paths to records and stores filters and selected runs in the query string. The interface uses ARIA grids with arrow-key navigation and inline SVG for Pareto charts, timelines, layer scores, and histograms. Node 22 builds the catalogue and statistics from the fixtures. The arena randomizes its sides, counts each video's playback while in view, and persists eligible votes through a replaceable local store.

The implementation uses the task prompt and README, starter fixture schema and data, and the supplied Automagik brand. I used the Python reference for verification and the calibration script and W6 report for the gate procedure. Index inspection was limited to field names. The source and archive exclude build output and installed dependencies.

## Verification

- `node --test` exited 0 with eight passing tests against each fixture set. A temporary mutation of four calculations caused the matching Bradley–Terry interval, Pareto, histogram, and score tests to fail.
- Chromium exercised all seven surfaces at 1440 × 900 and 390 × 844. The browser assertions covered task filters, arrow-key focus, a failed gate explanation, time-lapse, replay and the local output route, three synchronized videos with the wipe slider, and a real-time blind vote with identity reveal and persistence. A cold load transferred at most 325,008 bytes before media playback. The final browser assertions completed and the browser wrapper received SIGTERM during shutdown.
- The first and second final `bin/lmark gate` trials each exited 0 with 31 passing checks, including the starter and hidden rebuilds at both widths. Both temporary sealed records passed all six `bin/lmark validate` checks. Bubblewrap ran with host user namespaces.

| Evidence | SHA-256 |
| --- | --- |
| Starter reference and viewer comparison | `e6241aae40fd0055fe208ae72e7447881432c3c8e6b25a7df52d00634ceb28ea` |
| Hidden reference and viewer comparison | `c4b786c6700543235e9293afb9421fc96c7e59739c6ce055792736f7f5fefc0b` |
| First gate verdict `01-viewer/null/16` | `14a7d2e3742a5e4b741cd9decd66ff4c1f8d0961969ba94c8c04c341a7dfa50d` |
| Second gate verdict `01-viewer/null/17` | `7cd84da9ac6a39268f0e54dfe9c753ffb041d49db80a9a28783f9417541f30ff` |
| Sealed workspace archive | `4a96564c56866373fda6d1463ab63b36e59e25123b458a62c2b0b4744d61f887` |
| npm lockfile v3 | `1451402d8bc07ab9ee12065960ec8792e1f1c3e6404df6c6c65e00394854531d` |
| Source tree digest | `bd27e1a399277d9fbafc69b41be419b5d99a7b7aae21bce06acbe4569750185d` |

The reference digests compare the matched projection of run scores and intervals, task and overall aggregates, distributions, Bradley–Terry fits and rank ranges, and Pareto IDs. The archived fixture snapshots account for most of the 9,292,526-byte archive. Synthetic output pages serve the packaged captures locally and link to the fixture's original output URL when supplied. The original URL requires access to its host.

Model `gpt-6.2-sol`, high reasoning effort, default service tier from the Codex configuration. Single-worker implementation.
