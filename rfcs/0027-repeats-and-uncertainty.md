# RFC-0027: Repeats and uncertainty

- **Status:** Accepted (2026-11-29)
- **Version:** lmark/0.9 "Repeats, roster, composite"
- **Prerequisites:** RFC-0014
- **Decisions:** [2, 5, 6 and 8](README.md#decisions-2026-11-28)

## Summary

Rank a pinned system on task 1 using its first five eligible builds. Show their mean, a 95% interval over builds, the gate pass count and the range of ranks supported by the cohort. This applies equally to local and paid systems.

## Motivation

“N>=5, bootstrap intervals over runs, pass^N, rank range; the best run is a showcase only.” The council settled on “N>=5 for any published ranking.” On one fixed prompt, a second measurement of the same output tells us little about what the next build will produce. Even with six runs per task, METR reported intervals roughly twofold in either direction and warned against reading much into 10–20% gaps. Five builds give a common publication floor, with no promise of a narrow interval. [Council, 0.9 and conflict resolution 5](../docs/council/2026-11-28-v0-council.md) · [Prior art §§4–6](../docs/research/2026-11-28-prior-art.md) · [Design, scoring](../DESIGN.md)

## Specification

### Which five runs count

Before any build, register the cohort ID, roster, task and starter hashes, score and layer revisions, anchor, isolation, harness, effort, serving configuration, paid budget and the ordered five slots per system. Assign attempts to slots before their outcomes are known. A ranked slot needs a fresh RFC-0003 launch in the official RFC-0005 disposable container. Replays, scoring passes and calibration runs cannot fill a slot. Decision 6 fixes the US$40 paid pilot cap and tariff-derived token ceiling. RFC-0028 sets the ranked budget before the cohort starts.

Keep every attempt. An infra failure keeps its number and evidence. Fill its slot only with the linked RFC-0003 rerun, which gets the next run number and names its predecessor in `rerun_of`. Follow the chain until a system-charged attempt fills the slot. An agent error, blocked or stalled agent, broken submission or system-charged cap stop uses its slot, even if the gate fails. Apply the actual gate and integrity verdict to its artifact. Keep end state, charged party, cap hits and score as separate fields. A missing verifier observation on a finished build calls for checking that same artifact. It cannot authorize a sixth build to replace a low or missing score.

Show the five slot histories, run and score snapshot IDs, gate passes, measured failures, hard findings, unverified counts and RFC-0008 failure rates with their denominators. **pass^5** means all five counted runs passed the app gate. A measured gate failure rules it out. If none failed but a slot or verdict is missing, the badge is pending. Integrity findings affect eligibility for scoring under RFC-0014 and do not rewrite a gate verdict. Link the highest verified score as a labelled showcase only (earliest slot breaks a tie).

### What is averaged

| Published measure | Value from each build and treatment of failures |
|---|---|
| `score/0.3` | Average the five RFC-0014 probe scores at their stored precision. A measured gate failure or confirmed hard finding contributes 0. Any unresolved score makes the mean, interval and rank pending. |
| Probes, judge and self-use as separate layers | On the same five slots report the mean among builds admissible for that layer. Use the verified probe measure, the per-run RFC-0020 scheduled-opponent mean or RFC-0026 correct out of five, respectively. Keep measured zeros. Show eligible count out of five, modality or judge schedule, and each exclusion. A required but missing observation leaves the estimate pending. |
| App efficiency and performance | Compare the same RFC-0025 metric, flow and cell in its own unit. Use one qualifying median per admissible build. Its repeated browser measurements belong to that build. A missing or unstable required median leaves that comparison pending. |
| Arena | Keep the dated RFC-0023 system fit, vote counts, sandwich interval and interval-overlap rank range. For build variation, summarize the eligible per-run **raw** ratings on the same cut and run anchor, with a separate run interval and rank range. An unestimable required run rating is pending. RFC-0032 adds a controlled system fit alongside the raw fit. |
| Process | RFC-0030 owns this separate board. Its published comparisons use the same five slots, its declared units and eligibility (including the RFC-0008 time rule). Record failures and cap hits beside summaries. Process values have no weight in the score. |

Decision 5 opens the perception board at the first validated vote. Counts, pending fits and ballot uncertainty remain available from that cut. A published comparison claiming to rank **systems across builds** requires five counted slots each. Register the five builds per system before collecting votes for a ranked batch. The first-vote display, per-run ratings and build uncertainty answer different questions. RFC-0031 alone sets composite mappings and seeks the owner's weights.

### Exact intervals and ranks

Give every ordered draw of five slot indices with replacement equal weight. There are **5⁵ = 3,125** draws per system. Resample the whole slot so all layers retain the same build identity. For a complete score, take the five-score mean in each draw. This is the distribution produced by the task reference's `mean_distribution`: it enumerates multisets and weights each by its number of orderings. Sort the means and interpolate linearly at zero-based position `(count − 1) × p` for p = 0.025 and 0.975 (`weighted_quantile7`). Round for display only. Record method `exact`, count 3,125 and seed 0 in the snapshot. The seed is a fixed metadata value. Enumeration consumes no random numbers.

For conditional layer means, keep only admissible slots within each draw. Disclose how many draws have no admissible slot and condition the interval on the other draws. With no admissible builds the result is unavailable. Label the number of distinct measured builds even if the resulting interval has zero width. For example, scores 0, 1000, 1000, 1000, 1000 give mean 800 and exact interval [400, 1000]. With the zero due to a failed gate, the badge reads 4/5 and the unmeasured layers for that build stay null.

For each comparable metric, take the independent product of the systems’ weighted resample distributions from above. For every joint draw rank the unrounded means in the declared direction. For a tied system keep best rank = 1 + number strictly better and worst rank = cohort size − number strictly worse. Report the 2.5th percentile of best ranks rounded down and the 97.5th of worst ranks rounded up, labelled **95% run-bootstrap rank range**. A verifier can count better, tied and worse opponents conditional on each candidate mean and multiply their counts, without materializing the product. Use the same percentile rule and disclose conditioning on defined draws. A pending system prevents a full-cohort range. Keep ballot-based ranges separately labelled.

RFC-0010 qualifies a serving configuration on a predeclared consecutive block (minimum three), its event log, wall-time CV and worst/best limits, and a two-hour near-256k soak. Replacing an infra attempt for the ranking cannot repair a broken stability block. Five ranked builds alone cannot certify the soak.

## What ships it

Reconstruct a five-slot ledger with a linked infra rerun and a system failure. Reproduce the example and a flat and tied cohort, an unverified score, an empty conditional draw and a pending arena fit. Match both score endpoints to `lmark_reference.py` and recover the rank bounds from the same weighted draws. Archive the registration, all inputs, method and snapshot digests. Demonstrate on a comparable cohort of official disposable-container builds before release. Jailed rehearsals and every derivative stay private and unofficial. Publication also requires RFC-0018 clearance and the applicable owner release gate.

## Comparability note

Compare only the same cohort definition, five-slot rule, metric, eligible population, anchor, task, isolation, budget and layer revisions. Rank ranges depend on the roster. Retain the dated snapshots and list unavailable historical evidence. Earlier cherry-picked or unordered runs cannot be reconstructed as a registered five. The run score stays `score/0.3` until RFC-0031.

## Dissent

- **dissent** wants repeats much earlier and split by system type: "0.3 repeats: N≥3 local and ≥5 API runs,
  bootstrap intervals, pass^N, published failure rate (RFC-0007, requires 0005)." It also warns: "An
  Automagik-branded board that ranks named commercial models from one run each, judged by contestants, is a
  reputational risk."
- **delivery** placed it at 0.8: "RFC-022 Repeats and intervals: N≥5, a bootstrap interval over runs, pass^N, rank
  range."

## Open questions

How wide are the intervals in the first complete cohort, and how often does a layer have few admissible builds? Report both before proposing a different N for a later cohort.

## References

- Synthesis: Conditions, 0.9 RFC-0027; Conflict resolution 5.
- Lenses: architecture (RFC-0021), delivery (RFC-022), product (RFC-0081), dissent (RFC-0007).
- Prior art: §4 METR, Terminal-Bench; §5 row 3; §6 pitfall 2.
- [Run attribution](0003-clean-room-run-protocol.md) · [App gate](0008-app-gate-v1.md) · [Stability bar](0010-stability-bar.md) · [Score contract](0014-score-contract-v1.md)
- [Arena rating](0023-arena-rating.md) · [App measures](0025-app-efficiency-and-performance-layer.md) · [Self-use](0026-self-use-protocol.md) · [Reference methodology](../tasks/01-viewer/tools/src/methodology.md)


## Clarifications at acceptance (2026-11-29)

Accepted by the lmark Lead under the owner's delegation (owner veto stands).

- **Five, exactly.** A ranked cohort counts exactly five slots per system; a larger N is an RFC change. Series and
  tuning runs under RFC-0009/0010 are not ranked slots and never fill one.
- **Paid slots** wait for the owner's keys and spend approval and for the quota limits in force; local slots follow
  the timed-run engine rules.
