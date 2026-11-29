# RFC-0023: Arena rating

- **Status:** Accepted (2026-11-29)
- **Version:** lmark/0.6 "Arena alpha"
- **Prerequisites:** RFC-0022
- **Decision:** [5 · Standalone rating and composite eligibility](README.md#decisions-2026-11-28)

## Summary

The first counted validated vote opens the standalone human-perception board for its task. Show the counts immediately, even when a rating or rank is still indeterminate. A permanent result page cites a dated cut. Only a cut that passes the rule published before collection can supply an arena layer to RFC-0031.

## Motivation

"The same Bradley-Terry convention as RFC-0004, intervals, a rank range, dated snapshot ids. It is published as a
separate human-perception ranking from the first vote and enters any composite only past a vote minimum (Design
Arena hides systems under 50 comparisons and marks them preliminary under about 200) and owner decision 5."
(Synthesis, 0.6.)

Council defect (g) was a permanent run page whose score moved as people voted. A reader needs the eligible pool, comparison coverage and uncertainty at the time of the claim. Design Arena's roughly 200-comparison preliminary threshold is useful precedent for a pilot. It cannot establish precision on this task. [Council, synthesis and lenses](../docs/council/2026-11-28-v0-council.md) · [Prior art §§1c–d and 3](../docs/research/2026-11-28-prior-art.md)

## Specification

### What counts

Fit one task version, batch, view, voter tier and rules version at a time. Use RFC-0022's finalized, deduplicated ordinary votes only. Exclude controls, pending and purged sessions, repeats, failed timing checks, withdrawals and ineligible runs. Count each accepted comparison once in the fit and once for **each** participating system in per-system counts. Keep separate A/B/tie/both-bad totals and disclose failures, omissions and reasons. The public-passkey board has its own inputs, anchor and snapshot metadata. Only the validated tier is eligible for the human layer. Rehearsal votes belong to neither live board.

Before a scoring batch, publish its eligibility rule, pool description, fixed roster of systems and runs, task and starter versions, common view, planned opponent pairs, anchor IDs, opening and closing instants and the sufficiency table below. Use a connected planned comparison graph. Preserve a system with zero votes as a pending row. Use one fixed preannounced closing cut for the sufficiency decision, so checking nightly standings cannot select a favorable stopping date.

### Fit and display

Use the RFC-0004 Bradley–Terry maximum-likelihood fit and the RFC-0013 convention for the viewer. Normalize outcomes to a canonical orientation. For a pair i,j, set y to 1 if i wins, 0 if j wins and ½ for either tie or both bad. These last two choices remain distinct in the ledger. With natural-log strengths b, p(i over j) = 1 / (1 + exp(−(bᵢ − bⱼ))). Maximize the sum of y log p + (1−y) log(1−p) over counted comparisons. A system fit pools ballots for its runs by system ID. A run fit uses run IDs and its own connectivity check. Name the appropriate task reference run or system before collection, set its strength to zero and report 1000 + (400 / ln 10) × b. A missing reference leaves that fit pending. Keep the arena anchors distinct from the RFC-0014 probe anchor.

For each identifiable fit use normal 95% sandwich intervals. In coordinates with the anchor removed, let x be the comparison's signed i-minus-j indicator. Accumulate H = Σ p(1−p)xxᵀ and M = Σ (y−p)²xxᵀ over individual votes. Use H⁻¹ M H⁻¹ for the free strengths. Scale standard errors into points and display rating ± 1.96 SE. The fixed anchor has endpoints [1000,1000] by definition. Compute on unrounded values. Report comparison-sampling uncertainty conditional on this roster and pool. Repeated judgments by the same person and shared builds can narrow these intervals. Run-to-run uncertainty belongs to RFC-0027.

Use RFC-0013's **interval-overlap rank range**. Among K systems in a complete fit, best possible rank is 1 plus the number with a lower endpoint strictly above this system's upper endpoint. Worst is K minus the number with an upper endpoint strictly below its lower endpoint. Touching intervals overlap. Show the range beside the rating, interval and count. Order point estimates descending and use stable IDs to order display ties. For example, if A is clear of B and C but the latter two intervals touch, A has range 1 and B and C each have range 2–3.

Disconnected systems have no common scale. A connected graph of matchups can still lack a finite maximum if one side always wins. Require paths in both directions in the outcome graph for a full fit (a tie gives both directions), finite converged estimates and a usable covariance. When those checks fail, publish observed counts, outcomes and the specific pending reason. Withhold the affected fit and full-board ranks. Never introduce invented wins, a silent prior or a fabricated interval to fill an early board.

### Decision 5 sufficiency for the alpha scoring batch

| Test at the predeclared cutoff | Required evidence |
|---|---|
| Eligible pool | Consenting, invited, validated people under the published RFC-0022 rules. At least 20 distinct counted voters for each system. Keep person keys private. |
| Coverage | Every predeclared system is present in the observed comparison graph. It connects to the named anchor through counted comparisons. The entire fit passes the finite-estimate and covariance checks. |
| Minimum counts | At least 200 counted comparisons incident to **every** system. One match contributes one to each side. |
| Precision | Every free system has a finite, positive 95% sandwich half-width of at most 100 arena points. The named anchor is fixed. Apply the test before rounding. |

These are proposed alpha thresholds. Two hundred comparisons give a per-system floor grounded in prior art. Twenty distinct people limit how few preferences can support a row. A 100-point difference corresponds to about a 64% preference against an equal baseline, so a wider interval still covers a substantial shift. Counts, connectivity and width must all pass together. A run-level layer additionally needs an estimable rating relative to its own run anchor. A system rating cannot fill a missing run value. Publish the actual minima, largest half-width, excluded counts and each failed condition. The standalone board remains available at any count. Insufficient evidence leaves the six-layer composite pending.

### Dated cuts and corrections

Issue the first snapshot when the first surviving validated vote counts. For each tier thereafter, cut at UTC day end if the ledger changed, at batch close and on correction. Assign `arena/<YYYY-MM-DD>/<n>` from an append-only, site-wide sequence within that UTC date so two tiers or corrections cannot collide. Freeze the ledger cutoff, counts, anchor, graph, pool and rule versions, estimator revision, evidence-view digest, results, uncertainty and eligibility decision. Keep public data free of voter identifiers. A permanent page resolves its recorded snapshot ID. A separately labelled latest link may advance.

Archive the non-identifying sufficient input for a refit: per unordered run pair, oriented win/loss/tie/both-bad counts, run-to-system map, versioned conventions and cutoff. These counts reproduce both the fit and the per-vote sandwich sums. Keep the dated aggregate validation, distinct-voter and exclusion receipts from the private ledger before its RFC-0022 retention deadline. Retain detailed aggregates privately if public disclosure could identify a voter. Record each snapshot's digest. Link a new cut to the preceding one with its reason. On a purge or withdrawal, label the old cut superseded and link the corrected one. If disclosure must be withdrawn, leave a dated withdrawal notice at the old ID. A historical score never silently resolves to a new set of votes.

## What ships it

1. Rehearse locally on synthetic votes, and keep any owner votes on jailed builds private and unofficial. Compare a fixed connected control's estimates, both interval endpoints and rank ranges with the RFC-0004/0013 reference convention. Reverse the side order and invert A/B outcomes. The result must agree. Refit from aggregate counts, including both half-win categories.
2. Inspect the board after one validated test vote, an absent anchor, an undefeated system, disconnected systems, a purged session and a correction. Show counts and a reason wherever a fit is unavailable. Check touching intervals, both sides of each inclusive sufficiency threshold and a public-tier batch above all quantitative limits. Only the eligible validated cut passes. Reopen the original permalink after the next cut.
3. **Publish the batch rule**, **release the first validated board**, **release a public-tier board** and **release subsequent snapshots or corrections** each require the owner's typed word covering the action, scope and eligible cuts. Official publication needs RFC-0021 and RFC-0022 ship evidence, container-official cleared inputs and approved non-identifying derivatives. Keep staged pages and dates local until authorized. A real sufficiency pass is required to admit a cut to a future composite, never to open the standalone board.

## Comparability note

0.6 keeps `score/0.3`, its probes and its frozen anchor. The arena has a separate human-perception ranking from the first validated vote. Even a sufficient cut changes no 0.6 score. RFC-0031 owns the later bounded mapping, owner-approved weights and composite. RFC-0032 owns style control. Compare arena ratings within the same task, roster, anchor, eligible pool, rules and evidence view, citing both snapshot IDs. As security put it, "a change in the voter pool or vote rules starts a new arena rating." Keep earlier cuts and disclose changes.

## Dissent

- **product** reads the owner's words as a ranking, possibly never a layer: "The memory note records the owner's
  words that arena results determine 'which one is better in human perception', which describes a ranking." The
  synthesis keeps "product's ranking-only reading".
- **dissent**: "Arena Elo is frozen per version."
- **delivery**: "Bradley-Terry with sandwich intervals; rank range by simulation; a bounded mapping; the layer enters
  the composite only after a minimum vote count; dated as-of score snapshots."

## Open questions

Can the first real panel cover the registered graph and meet both the count and precision requirements by its cutoff? Which run and system will serve as anchors on that roster? Name them before collecting votes. Use observed alpha coverage to propose changes for a future batch.

## References

- [Decision 5 and the 0.6 roadmap](README.md#decisions-2026-11-28) · [Council synthesis, product, delivery, architecture, security and dissent](../docs/council/2026-11-28-v0-council.md) · [Prior art §§1c–d and 3](../docs/research/2026-11-28-prior-art.md)
- [Snapshot IDs](0001-versioning-and-comparability.md) · [Rating convention](0004-task-01-starter-kit-v1.md) · [Task-1 probe convention](0013-task-01-probes-v1.md) · [Score contract](0014-score-contract-v1.md) · [Fixture methodology](../tasks/01-viewer/starter/fixtures/methodology.md)
- [Voting protocol](0022-arena-protocol-and-backend.md) · [Composite](0031-composite-v1.md) · [Style control](0032-style-control.md)

## Clarifications at acceptance (2026-11-29)

Accepted by the lmark Lead under the owner's delegation (owner veto stands).

- **Score.** The arena is a separate ranking; `score/0.3` stays until RFC-0031. The sufficiency floors (200
  comparisons, 20 voters per system, half-width 100) are pilot values, revised only by an RFC change.
