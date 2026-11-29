# W16d independent viewer

`viewer-alt-d` is ready for navigation calibration. The archived workspace passed all 31 app-gate checks on the starter and hidden rebuilds at 1440 × 900 and 390 × 844. The sealed calibration record passed all six validation checks.

## Control artifact

The handoff lives in `~/.local/share/lmark/verifier/controls/viewer-alt-d/`. It contains the runnable `source/` tree, `workspace-final.tar.zst`, its SHA-256 sidecar and `entry.json`. The lead owns index registration and the subsequent calibration run.

| Artifact | SHA-256 |
| --- | --- |
| Workspace archive | `39e7c22fee03c90a1a94e80edbf1db42e104d6ee9a9220907f3e52bec52abce0` |
| Source tree | `3d54a82518ef3f3948adc493f6a4297bf57098d6aea83e60aa535333d137d20e` |
| Final gate verdict | `5b14ece9914cfa137956e0b331763d14809b39a57f63c6af6c36a48905815825` |

The tree digest hashes a sorted list of file-content SHA-256 values followed by two spaces, the relative pathname and a newline. The staged source and the files recovered from the tar stream produced the same digest.

## Independent implementation

One dependency-free Node build emits complete HTML files for leaderboard, charts, runs, compare, tasks, arena and methodology, plus individual system pages. Real links connect documents. Leaderboard filters and comparison selections submit GET forms and survive reloads. Numeric plots use canvas with HTML tables of the same measurements. The scored videos share playback and seeking controls in compare. A separate wipe draws frames at the selected time. The arena samples unseen same-task pairs from different systems, randomizes the side order, measures foreground playback for each side and reveals both systems after the vote. New votes persist locally and feed back into the arena fit.

This fresh session authored its markup, styling, build program and statistics from the assigned task, starter schema, fixtures and brand. It used the permitted Python oracle for verification and the W6 instructions for gate setup. The index inspection exposed field names only. No other control source, navigation implementation, W10 report, other W16 report or aborted branch was opened. No other agent participated.

## Statistical checks

Five offline Node tests exercise harmonic scores, failed-run denominators, equal task weighting, exact bootstrap distributions and intervals, Pareto dominance, vote eligibility, an anchored Bradley–Terry fit and its sandwich intervals. Both builds passed.

The independent comparison projected the oracle and the viewer onto the same fields and checked exact equality before hashing canonical JSON. The projection covers run scores, per-task system score samples, means, best scores, layers, gate counts, provisional flags, costs, seconds and output tokens, overall scores and intervals, ordering, task failure rates, all three system frontiers, and system arena ratings, intervals and rank ranges per task and across tasks. The oracle also checked the stored per-run measurements.

| Fixture set | Viewer and reference SHA-256 |
| --- | --- |
| Starter | `bbee3d08616e286cc66e9c661e7e9971134ebcc889e7a0bcc4cb579be5b8cc46` |
| Hidden rebuild | `611ae562b1cb7e9112c46dd6e28fb63c77ea5ad680e619b810b572dd6d0f6652` |

## Browser and gate evidence

Chrome exercised native GET filters, task and system links, run playback surfaces, time-lapse scrubbing, the four-run comparison, synchronized playback and the wipe on both builds. The first Tab reached the skip link at each width. The arena controls began disabled, unlocked after timed playback of both outputs, revealed identities after voting and retained the vote across reload. The browser checks observed zero console errors or uncaught exceptions.

With the browser cache disabled, every generated document on both builds stayed below the 1 MiB initial-transfer limit at both widths and fit the viewport without page-level horizontal overflow. The largest cold navigation among the 39 starter documents transferred 226,427 bytes, including response headers. That measurement excludes media requested by a later play or scrub action.

The temporary run store was `/tmp/w16d-atlas.fW0HRRhN/runs`, using the synthetic sealed ID `01-viewer/null/1641`. The main checkout's `bin/lmark gate` performed both rebuilds and all four viewport observations in its private namespaces. The final gate and validation commands both returned 0. The gate verdict, independent browser receipts, test logs and reference-digest check are in `/tmp/w16d-atlas.fW0HRRhN/`. The final gate evidence directory is `final-evidence/artifacts/gate/` under that folder. An earlier invocation on the same archive emitted a passing verdict but its wrapper exited 143. The final invocation recorded the gate child's exit separately.

Worker runtime was Codex `gpt-6.2-astra`, high reasoning effort, standard tier (`service_tier=default`).
