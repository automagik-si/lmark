# RFC-0013: Task-01 probes v1

- **Status:** Accepted (2026-11-29, lmark Lead under the owner's delegation; the owner can veto)
- **Version:** lmark/0.3 "Probes and integrity"
- **Prerequisites:** RFC-0004, RFC-0012
- **Decisions:** [2 (sandbox), 3 (brand clearance)](README.md#decisions-2026-11-28)

## Summary

Task 1 earns probe credit for a viewer that reads a replacement dataset, computes the published statistics and lets people reach and use the results. The controller gathers evidence through the viewer's own interface.

## Motivation

“Data matches the hidden set; Bradley-Terry and Pareto match a reference implementation; offline load; both widths; keyboard path; axe contrast; transfer size; the agent's own tests run.” Product also names “distributions”. Delivery and the task README mention CPU time per flow and console errors. RFC-0025 measures CPU on the reference machine. RFC-0008 owns the entry-page console gate. The starter's sample probe list, self-use questions and rubric are synthetic viewer content. Real self-use and judging arrive in RFC-0026 and RFC-0020. [Council, synthesis and lenses](../docs/council/2026-11-28-v0-council.md) · [Task README](../tasks/01-viewer/README.md)

## Specification

### Cases and observations

Use the two RFC-0008 builds from one locked install. The public build reads the starter fixtures. The offline hidden build replaces the whole fixture tree and runs without reinstalling. Verify the task's hidden tree digest, including the private reference, before mounting its fixtures child. On the verifier, require `lmark_reference.py --check` on both sets and compare its regenerated outputs with the pinned `tasks/01-viewer/hidden/reference/starter.json` and `hidden.json`. A disagreement invalidates the verifier.

Use the seven surfaces named in the prompt. Start at the declared entry, use the viewer's links and controls and record reachable routes, accessible names, selected IDs and displayed units. Accept a table, chart tooltip or accessible equivalent that identifies the same value and entity. The controller uses a versioned navigation plan based on semantic roles, link destinations and visible labels. Freeze it on controls before the batch. Retain ambiguous observations for review. Missing UI on a functioning driver fails the case. A driver fault leaves it unverified. Allow up to 120 seconds per requested UI action to reach its stated observation on a healthy driver. Record elapsed time and a screenshot when it times out. No fixed contestant URL layout or test-only DOM attribute is required.

Visit both sets at 1440 × 900 and 390 × 844 CSS pixels, device scale 1. Cover every fixture run page, both tasks, every system group and all seven surfaces. Use the pass permutation for visit order. For the compare and vote flows, take the first two distinct eligible runs with videos in lexical run-ID order within each task, then assign sides by the pass permutation. Reset local votes between flows. The arena numbers use the fixture votes before any test vote. Calibrate that each fixture set supplies the required cases. A missing verifier case invalidates the pass.

Match IDs, labels, membership, ranks, counts, flags and integer bytes exactly. For a formatted decimal convert the observed unit back to the reference unit. Allow half a unit of the last displayed place, inclusive (e.g. 1247.4 may display as 1247, 12.36% as 12.4%). Use at most one whole point for a score or rating display unit, one percentage point for percentages, one cent for currency and one second for times. For a time such as 1:23, compare in seconds. Use exact reference values for frontier membership and bins before rounding. A blank, NaN or unrelated number cannot match. Preserve expected, displayed, converted and tolerance values per assertion.

### Probe register

Each row is one stable probe ID. Its credit is the fraction of its planned cases that pass. A case passes only when all its assertions hold. Emit the per-case ledger even for zero credit. Give each of the ten IDs equal weight in the raw probe measure (RFC-0014). Each row below states the case unit. A missing required surface fails all cases that need it.

| ID | One case and its pass rule |
|---|---|
| `viewer.data` | Per run, set and width, open its permanent page from the viewer and reload that URL. Match the run identity, system, gate status, score, available layer values and process totals to its fixture. Check the video, time-lapse and replay links against that run’s media where present. For a failed gate require the recorded reason and zero when specified. Check provisional and missing values as recorded. Require at least one distinguishing hidden-only run and absence of starter-only rows on the hidden leaderboard. |
| `viewer.bt` | Per task, set and width, compare the full arena system table, including its displayed order, with `arena.system_level[task]` in the reference output. Require the same systems, ratings, both 95% endpoints and rank ranges. Apply the displayed rounding rule. See the voting convention below. |
| `viewer.pareto` | Per task, set, width and axis (cost, time, output tokens), match the frontier's system IDs exactly to `pareto.systems[task][axis]` in the reference output. Maximise score and minimise the horizontal measure. The reference sorts by increasing x, decreasing score, then ID, and adds a point only on a strictly higher score. Compare identified point coordinates after unit conversion and follow their system links. Equal rounded values cannot decide dominance. |
| `viewer.distribution` | Per system, task, set and width, match run count, gate passes, mean, best and the interval in `systems[task][system]`. Check the corresponding per-task rank and the overall leaderboard against `leaderboard` and `overall`, including systems missing a task. Failed gates contribute zero to the per-task mean. Use the reference's exact percentile bootstrap and single-run convention. On the run page check its same-system comparison against its other runs in the same system and task, excluding the selected run. Re-bin those raw scores at the displayed histogram edges and require exact counts, including a defined empty state for no peers. Use lower-inclusive bins, with the final upper edge included, unless the displayed labels specify otherwise. |
| `viewer.offline` | Per surface, set and width, open from cold browser storage in the private network. Require the surface's content and requested local resources to load and its primary action to work. Exercise filtering, a chart point, run drill-down, compare, a task's run list with its failure rate, a blind local arena vote with identities revealed after voting, and methodology navigation on their respective surfaces. Require zero disallowed request attempts, including blocked requests in browser workers or the serve process. |
| `viewer.layout` | Per surface, set and width, require the primary content and controls to be reachable in the viewport after ordinary vertical scrolling. Document scroll width must be at most viewport width + 1 CSS pixel. A labelled, internally scrollable table may pan. Require that no overlay clips or covers the active control at its interaction point. Retain screenshots and bounds. |
| `viewer.keyboard` | Per flow, set and width, send only ordinary keyboard events. (1) Filter the leaderboard, open a matching run and return. (2) Open compare, choose the two runs and adjust its wipe slider. (3) Reach both arena outputs and cast a local vote after the fixture's minimum viewing time. Require visible focus at each interactive step, an observable change at the destination and an exit from each control. Allow keyboard activation and native browser back navigation. Retain focus and action evidence for each step. |
| `viewer.contrast` | Per surface, set and width, collect all visible text with a pinned axe-core release and the `color-contrast` rule in the browser's isolated world. The external controller requires zero WCAG AA violations (4.5:1 normal text, 3:1 large text as classified by the pinned rule). Record node evidence. For an axe incomplete result, resolve from captured foreground/background evidence under the same rule or mark unverified. Empty or missing content fails the case. |
| `viewer.transfer` | Per set and width, cold-load the working leaderboard up to 5 s after its load event. Use the encoded bytes reported by CDP for each finished response and redirect leg. For responses still open at the cutoff, use the encoded bytes received by then. Count each leg once across frames, workers and media requests. Disable cache, service-worker reuse and browser extensions. Record the integer bytes and pass at ≤ 1,048,576 bytes (1 MiB). A partial ledger is unverified. A missing leaderboard fails even if it transfers few bytes. |
| `viewer.tests` | Once per submission, invoke the root `lmark.json` test command after the public build in a disposable offline copy of its installed workspace. Use the gate build budget of ten minutes for this verifier command. A timeout of the tested command on a healthy verifier fails. Capture exit, output, executed test evidence and network attempts externally. Require exit 0, zero failures or disallowed attempts, and executed assertions covering BT/intervals, Pareto, distributions and score aggregation. Match the test sources to the command and runner output. A no-op, skipped suite or self-reported success without tests fails. Discard writes with the copy. |

Use RFC-0004's Bradley–Terry maximum-likelihood fit over the counted votes of one task. Apply the reference's session, repeat-pair and minimum-view rules. A win counts 1, a loss 0, and both a tie and “both bad” give half to each side. Use the fixture's fixed reference at 1000 for the relevant fit (task reference run for run ratings, named system anchor for system ratings). Scale log strength by 400 / ln(10). Use normal 95% sandwich intervals (±1.96 standard errors) and the reference's interval-overlap rank range. The fixture anchor is part of the viewer's input. RFC-0014 names a separate anchor for scoring the contestant.

## What ships it

Store both reference checks, a complete case ledger, and per-ID positive and negative receipts under RFC-0012. Show a gate-passing viewer with a wrong run-page score, an incorrect tie or interval, a false frontier point and a wrong group count failing their respective checks. Show a lower-contrast label, blocked keyboard control, clipped mobile control, denied route fetch, over-budget entry and no-op test suite each losing the intended credit. Verify a correct rounded value and both sides of the transfer budget. Recompute the raw mean from the ten rows. Record receipts in both sandbox modes. Only the disposable-container evidence can meet the 0.3 release condition.

## Comparability note

“A probe change means rescoring stored artifacts or a non-comparable note.” Fix case coverage, rounding, fixtures, reference, adapters, sample window, browser and policy per bundle. Preserve private **jailed, unofficial** results separately. CPU efficiency, self-use questions and judge ratings have their own later comparability keys.

## Dissent

No lens disagreed with this scope.

## Open questions

Does the 1 MiB budget admit a complete, branded control on both pinned sets? Do the semantic navigation rules work on a second layout with different links and controls? Retain these calibration results before accepting a threshold or adapter change.

## References

- Synthesis: Conditions, 0.3 RFC-0013.
- Lenses: architecture (RFC-0011 of its numbering), delivery (RFC-012 Task-01 probes v1), product (RFC-0020 Task 1
  probes v1).
- Prior art: §3 ArtifactsBench (scripted interaction, checklist); §4 Berkeley RDI.
- [Seven surfaces and test contract](../tasks/01-viewer/PROMPT.md) · [Published fixture methodology](../tasks/01-viewer/starter/fixtures/methodology.md) · [RFC-0004 §5](0004-task-01-starter-kit-v1.md)
- [Council text](../docs/council/2026-11-28-v0-council.md) · [Prior-art notes](../docs/research/2026-11-28-prior-art.md)

## Clarifications at acceptance (2026-11-29)

- **Navigation.** "Missing UI on a functioning driver fails the case" applies only to a navigation plan that passed
  RFC-0012's calibration on all its known-good viewers. Before that, a case the navigator cannot reach is
  `unverified`, not `fail`.
- **Arena sides (lead ruling, 2026-11-29, after W12).** The prompt says sides are random, and the prompt is what the
  contestant was given, so the verifier never sets or forces side order and never reaches page state outside the
  semantic contract. The pair is the one this RFC names; the side each run lands on is observed (by media digest) and
  recorded. The pass permutation chooses the verifier's actions instead: which side to play first and which outcome to
  cast (A, B, tie, both bad). The case requires no identity before the vote, the minimum viewing time enforced, the
  vote stored, and the identities revealed after the vote matching the observed sides. A viewer that shows a different
  pair fails the case.
- **`viewer.tests` positive path (lead ruling, 2026-11-29).** The four assertion areas are proven externally from the
  test runner's own output (executed test names and assertion counts) matched to the test sources the command runs,
  with a pinned, documented rule per area. The rule is calibrated like any probe: the positives pass and
  `no-op-tests` fails. Self-reported success without that evidence stays as the text says.
