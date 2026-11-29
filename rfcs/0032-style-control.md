# RFC-0032: Style control

- **Status:** Accepted (2026-11-29)
- **Version:** lmark/0.9 "Repeats, roster, composite"
- **Prerequisites:** RFC-0023
- **Decisions:** [2, 5 and 8](README.md#decisions-2026-11-28)

## Summary

Show two system ratings for the same arena ballots. The raw rating describes observed preference. The controlled rating estimates preference at equal authored lines of code and equal UI control count. Show both with uncertainty. Keep the raw rating as the arena layer's input until RFC-0031.

## Motivation

“Covariates in the Bradley-Terry fit.” DESIGN.md stage 7 proposes lines of code, feature count and UI controls. In LMArena, length was the dominant measured style factor and the adjusted order shifted. AA-3D found that detail won votes and UI control count correlated with rank (Pearson 0.90). These observations motivate measuring how much the order changes on lmark. They do not establish why a voter preferred one output. [Council, architecture and synthesis](../docs/council/2026-11-28-v0-council.md) · [Design, stage 7](../DESIGN.md) · [Prior art §§1c and 3](../docs/research/2026-11-28-prior-art.md)

## Specification

### Two counts per build

Before collecting votes, pin the extractor, source inclusion rules, public fixture digest, browser, viewport, navigation plan and observation point. Count on the verifier. Use the same inputs for both ballot orientations and every run in the batch. Keep the counts out of the voter presentation.

| Covariate | Measurement on the frozen build |
|---|---|
| Authored lines of code | Use the RFC-0019 blind authored-source inventory and the same transformed starter baseline. Count nonblank physical lines of UTF-8 source, including comments, after normalizing CRLF/CR to LF. Count a final unterminated line once. Pin the extension list for scripts, templates and styles (v1: js, jsx, mjs, cjs, ts, tsx, mts, cts, html, css, scss, sass, less, vue, svelte, astro). For changed starter files count added or replacement lines in a pinned minimal line diff against the baseline. Ignore deletions. Exclude dependencies including vendored libraries, lockfiles, generated output, maps, build caches, fixtures and copied starter assets. Record included paths and exclusion reasons privately. Unresolved provenance or a withheld required source file makes this count unavailable. |
| UI control count | On the public-fixture leaderboard, use the calibrated RFC-0013 navigator to reach its default, settled state at 1440 × 900, with fresh storage and the same pinned locale and fixture selection. Freeze the snapshot point at the plan's successful leaderboard observation, before filtering or drilling down. Capture Chromium's accessibility tree from outside the page. Count each exposed, non-ignored node once by tree/node ID if its computed role is button, link, checkbox, radio, switch, slider, spinbutton, textbox, searchbox, combobox, listbox, tab, menuitem, menuitemcheckbox or menuitemradio. Include disabled controls exposed in that state. Exclude the browser or arena wrapper. A successful empty count is zero. A failed navigation or incomplete tree is missing. |

Store the private per-run counts, blind inventory and tree digests, diff tool and extractor versions, exclusions and navigation receipt. If an input cannot be measured, show coverage and the reason. Do not drop its ballots to make a controlled fit succeed. The pilot uses only the two specified counts. A feature count needs a calibrated definition of a feature. Session tokens, turns and build time would expose the producing process and are outside the input view.

### Adjust the RFC-0023 system fit

Freeze one RFC-0023 dated cut and its named system anchor. Carry over its eligible ordinary ballots, voter tier, run pairs, display view, orientation and tie policy. Fit the raw model as specified there. On those **same ballots**, fit a second maximum-likelihood model. For a ballot between runs r and s from systems i and j, use

```text
logit P(r preferred to s) = b[i] − b[j]
                          + beta_loc × (log1p(LOC[r]) − log1p(LOC[s]))
                          + beta_ui  × (log1p(UI[r])  − log1p(UI[s]))
```

Each vote contributes its RFC-0023 outcome of 1, 0 or ½. Keep tie and both-bad counts distinct. Fix the same anchor's b to zero. A count of zero is valid under log1p, and doubling a large codebase has less leverage than adding the same lines to a small one. Equal counts cancel both covariate differences. Report each system's controlled rating as `1000 + (400 / ln 10) × b[i]`. Retain both fitted coefficients and their uncertainty so a reader can see the direction of each association.

Use **system** strengths and the actual counts of the two builds shown in each ballot. At run level, a constant covariate per run is exactly collinear with free run strengths. RFC-0023's raw run fit therefore supplies the run-level layer. For the system fit require full column rank after removing the anchor, a connected and estimable comparison graph, finite converged coefficients and usable covariance. Little variation among a system's builds can leave the adjustment unidentifiable. On rank deficiency, separation, missing covariates or a failed fit, retain the raw result, counts and a specific controlled-pending reason. Keep the registered predictors fixed for the cut.

Use RFC-0023's per-ballot sandwich calculation with the **augmented** design vector (free system indicators plus the two signed covariate differences). Compute rating ± 1.96 robust standard errors after scaling strength errors into points. Give the anchor [1000, 1000]. Compute the controlled interval-overlap rank ranges from these unrounded controlled endpoints by RFC-0023's rule. Label these as ballot uncertainty conditional on the sampled builds. RFC-0027 governs build repeats and run-bootstrap ranges.

### Display and snapshots

At the same dated cut show raw and controlled points, 95% intervals, rank ranges, counted ballots and measured-build coverage side by side. Label the adjustment “equal authored LOC and UI control count”. Show the anchor, task, voter tier, extractor and estimator versions, and whether the raw cut meets decision 5. Keep private the join from a ballot's side to a run. Bind the counts, retained run-pair outcome totals, conventions, fit receipts and raw snapshot ID into a versioned controlled snapshot. Retain superseded cuts and link corrections. In public derivatives use only cleared aggregates and role aliases.

The first validated vote opens the standalone board under RFC-0023, even if the fits remain pending. RFC-0027 supplies the five-build publication rule for a ranked system cohort. Decision 5 still applies to the **raw** arena cut. Only RFC-0031 can select another input, set a bounded mapping or incorporate owner-confirmed weights. The adjustment is observational. It cannot distinguish feature stuffing from useful controls.

## What ships it

First rehearse privately with simulated ballots and control viewers. Verify both counts by hand on known files and tree nodes, including excluded dependencies, unchanged starter lines and a missing tree. Repeat extraction from the same blind inputs. Fit a connected example with within-system variation and a planted control preference. Reverse every side and outcome and recover the same ratings and intervals. Reproduce a pending fit with one build per system, a disconnected cut and a missing count. Rebuild both columns from the stored cut and compare the raw column with RFC-0023.

Shipping requires a dated, estimable fit from **real** counted RFC-0022 validated ballots on eligible disposable-container outputs with qualified, cleared views. Retain the paired ratings, coverage, uncertainty and evidence needed to reproduce them. Live recruitment, collection and publication follow RFC-0022/0023's owner gates. Simulated ballots prove the mechanics only. All rehearsals and jailed derivatives stay private and unofficial.

## Comparability note

Compare the two columns within a single cut. Across cuts pin the roster, task, scene, source rules, extractor, view, voter pool, anchor and fit. A changed covariate, navigation plan or fit requires a new controlled revision. Re-extract and refit historical cuts with retained evidence, label missing cuts and preserve the original snapshots. The arena layer continues to use the raw input, and `score/0.3` stays in force until RFC-0031.

## Dissent

- **delivery** places it after 1.0: "1.2 RFC-027 a style-controlled rating beside the raw one".
- **dissent** puts it in the first arena: "Bradley-Terry with style covariates" at 0.6.

## Open questions

Does the real batch contain enough within-system variation to estimate both coefficients? How far do ranks move on its ballots, and how wide are the intervals? Report these results even if the ordering stays the same.

## References

- Synthesis: Conditions, 0.9 RFC-0032.
- Lenses: architecture (RFC-0018 Style control), delivery (RFC-027), dissent (0.6 arena).
- Prior art: §3 LMArena style control; §5 row 9; §6 pitfall 5.
- [Calibrated navigation](0013-task-01-probes-v1.md) · [Blind source view](0019-blinding.md) · [Eligible ballots](0022-arena-protocol-and-backend.md) · [Raw rating and decision 5](0023-arena-rating.md) · [Repeats](0027-repeats-and-uncertainty.md)


## Clarifications at acceptance (2026-11-29)

Accepted by the lmark Lead under the owner's delegation (owner veto stands).

- **Pilot covariates.** Two covariates (authored lines, UI controls) are the pilot set; adding one is a new
  controlled revision. The raw rating stays the arena layer's input until RFC-0031.
- **Votes.** Real ballots wait for the owner's word on inviting voters (RFC-0022); until then only simulated ballots,
  private.
