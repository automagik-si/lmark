# RFC-0046: Viewer pages and result links

- **Status:** Accepted (2026-11-29)
- **Version:** lmark/0.1 task contract, 1.0 public acceptance
- **Prerequisites:** RFC-0004. Public acceptance also requires RFC-0013, RFC-0027 and RFC-0033.
- **Owner decisions:** Task 1 is the viewer. Process efficiency has its own ranking. Public records use hardware-role aliases. [Design](../DESIGN.md) · [Decision 8](README.md#decisions-2026-11-28)

## Summary

The seven surfaces in the pinned task-1 prompt define what a viewer must show. At first light, exercise them on fictional fixtures. Before the owner reviews a winner for public use, repeat the checks on the published cohort and its exact score revisions.

## Motivation

The 3DMark result browser gives each run a permanent link and compares it with runs on the same hardware. For lmark the corresponding comparison is with other builds of the same pinned system on the same task. The coverage review found that neither the run link nor the population behind the histogram had a public acceptance test. [Prior art §2](../docs/research/2026-11-28-prior-art.md) · [Arca coverage review, items 1 and 15](../docs/decisions/2026-11-28-astra-brainstorm.md)

## Specification

### Seven surfaces

| Surface | Observation |
|---|---|
| Leaderboard | Show overall and per-task system ranks, layers, uncertainty, provisional or pending status, cost, time, run counts and gate passes. Filter by task, harness and family. At launch the overall board covers task 1. Link every row to its runs. |
| Charts | Draw score against cost, elapsed time and output tokens, with a Pareto frontier on each. Maximise score and minimise the horizontal measure. Label each point with its system and link. Use RFC-0013's reference for fixtures. On real data use RFC-0030's denominators for paid cost, eligible completion time and mean answer-output tokens. List unavailable points and reasons. Show local card energy in kWh separately. Real systems with identical nondominated coordinates share the point and both links. |
| Run | Lead with the scored-pass video or its withholding or missing reason. Show the score and layers, gate and reasons, probes, frame and stage timings, output efficiency, self-use and judges' evidence. Give process time, tokens by type, cost and turns, the system and hardware aliases. Link cleared time-lapse, session replay and the isolated output. Each missing observation has a reason. Show the peer distribution below. |
| Compare | Select two to four distinct runs. Label each with its exact score revision. Show synchronised scored videos, a keyboard-operable wipe between two selected sides, the layers on one radar, frame-time traces on the same elapsed-time axis and process values side by side. Label missing layers, different versions and absent media. |
| Task | Give the pinned prompt, scoring rules, every attempt including infra failures and replacements, and the gate failure rates with their denominators. |
| Arena | In the task build, show random blind sides, require the fixture's minimum view of both, accept A, B, tie or both bad locally and reveal identities after the vote. Show the Bradley–Terry table, intervals and rank ranges. On the site, route the entire live flow to lmark's RFC-0021/0022 shell and use RFC-0023 dated results. |
| Methodology | In plain language explain how one build earns its score, how five builds become a ranked row, and how a reader can check its uncertainty and cost. Link the applicable methodology, version note and cut. Identify synthetic data throughout private fixture rehearsals. |

### Run links and the comparison population

At 1.0 lmark owns a route keyed only by the immutable RFC-0002 run ID, for example `/runs/<task>/<system-id>/<n>`. Opening it directly after a regrade or viewer replacement returns the same attempt, its current published revision, and its revision history. Link each revision at `/runs/<task>/<system-id>/<n>/scores/<snapshot-id>` using the RFC-0014 score digest. An exact score link pins score, units, anchor, cut and the first released cohort manifest showing that snapshot. If another cohort revision reuses the same score, pin its distribution with an explicit cohort-manifest digest in the link. Keep both views addressable. An unknown ID gives a missing-result page. A withdrawn disclosure gives the dated notice under RFC-0023. Neither resolves to a different score. Fixture viewers may use their own route layout if direct load and reload preserve identity.

For a run in a registered cohort, start with the counted slots in that cohort at the chosen release revision. Match the full RFC-0002 system key, task version and RFC-0031 comparison keys, including budget, weights, anchor, layer revisions, judge schedule and arena cut. Remove the selected run by ID. Each remaining counted run contributes at most one score from that revision. Infra predecessors have pages but cannot contribute a second observation. Report exclusions and pending peers. Show the arithmetic mean, maximum, histogram and count of the verified peer scores, including measured zeros. Label the measured count out of the possible peers. This descriptive subset cannot supply a pending five-slot leaderboard mean.

In the fixtures use the other runs of the same system and task in the pinned set. Compute with unrounded scores. Display histogram edges and use lower-inclusive bins with the final upper edge included. Preserve ties and link each run at a tied maximum. The following examples use synthetic data.

| Selected run and peers | Expected peer summary |
|---|---|
| Select fictional Finch run 3 at 900. Its other scores are 0 (failed gate), 800, 1000 and 1000. | Count 4, average 700, best 1000 shared by both runs. Bins [0,800), [800,1000), [1000,1200] contain 1, 1, 2. The RFC-0027 showcase link may pick the earliest tied slot. |
| Select the only fictional Wren run on this task version. Another Wren run belongs to an older version. | “No comparable peers for this system and task version.” Count 0, average and best unavailable, empty histogram. Changing the filter or reloading the URL cannot admit the older run. |

### Media clock

Use elapsed time from the start of each RFC-0017 scored pass. Play, pause and seek move all available sides together. Compare the presentation timestamps of the frames actually shown. Across active sides the largest difference must be **at most one frame at 24 fps** (1/24 second, inclusive). This permits frame quantisation while keeping the wipe on the same action. Pause the group during buffering or a seek and resume together when ready. At the shortest available clip's end, stop joint playback and label the end. A missing or withheld clip shows its reason and leaves the other columns usable. A demo or a frozen last frame cannot stand in for a measured pass.

## What ships it

1. **Get the owner's typed word for each outward step.** A repository push, domain or DNS change, hosting or public deployment, voter invitation and public post each need his word for that action. Rehearse on private local routes first.
2. For 0.1 walk the seven surfaces against the pinned prompt and RFC-0004 fixtures. At the RFC-0013 milestone use its calibrated navigation plan, second-set rebuild and both widths (1440 and 390 CSS pixels). Check the tie and empty examples privately. Use distinguishable timestamped clips in two-, three- and four-way views. Compare frame receipts during playback, on pause, after seek and while wiping. A one-frame offset passes and a two-frame offset fails. Check unequal lengths and a missing clip.
3. Before RFC-0034 owner review, stage the winner locally over the actual published RFC-0033 records. Record viewer, schema, cohort manifest and snapshot digests. Repeat the seven-surface checks at both widths, using RFC-0013 keyboard paths and rounding rules. Open every attempt and revision directly and on reload. Recompute peer membership, bins, counts, ranks and chart links against the released ledger. Check infra links, unavailable media and ties wherever present. Keep synthetic edge controls separate from the real release. Exercise the live arena route on the private shell without casting a public vote.
4. Reopen a saved run link and its old score link after a staged regrade and a viewer swap. Compare the old page with its original manifest, open the newer snapshot and verify the updated current page. Retain expected and observed IDs, figures, frame timestamps, widths and pass or failure per check for the owner.

## Comparability note

This is a viewer acceptance contract. The 0.1 fixtures carry synthetic scores only. At 1.0 the scoring contract freezes with the anchor at 1000. All 0.x composites are non-comparable. Require the owner-confirmed weights, roster, efforts and budgets and RFC-0033 clearance before publication. A change in presentation leaves the sealed score and the historical peer population available by revision.

## Dissent

This scope was added after the council synthesis. The later Arca coverage review requested the explicit viewer and result-link checks.

## Open questions

Which released runs supply cleared clips of different lengths for the first public comparison? Record actual media coverage and repeat the clock check on those clips before adoption.

## References

- [Task 1 prompt](../tasks/01-viewer/PROMPT.md) · [Arca decision brief](../docs/decisions/2026-11-28-astra-brainstorm.md#proposed-rfc-scope) · [Starter](0004-task-01-starter-kit-v1.md) · [Task probes](0013-task-01-probes-v1.md)
- [Score snapshots](0014-score-contract-v1.md) · [Capture](0017-capture-v1.md) · [Arena ratings](0023-arena-rating.md) · [Repeats](0027-repeats-and-uncertainty.md)
- [Process charts](0030-process-efficiency-ranking.md) · [Composite](0031-composite-v1.md) · [Publication](0033-publication-rules.md) · [Adoption](0034-public-site-adoption.md)


## Clarifications at acceptance (2026-11-29)

Accepted by the lmark Lead under the owner's delegation (owner veto stands).

- **Owner values.** The roster, effort per model and composite weights were decided on 2026-11-29 under the owner's
  delegation (RFC-0028 and RFC-0031 clarifications). Provider keys, quota, spend and ranked budgets stay his.
- **Outward acts.** Pushing a repository, the domain and DNS, hosting, a public deploy, inviting voters and posting
  each wait for the owner's typed word; everything here is rehearsed locally and privately first.
- **Pilot value.** The one-frame (24 fps) compare-view skew follows RFC-0017's cadence; a change in capture
  cadence revisits it through an RFC change.
