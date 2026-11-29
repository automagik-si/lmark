# RFC-0030: Process-efficiency ranking

- **Status:** Accepted (2026-11-29)
- **Version:** lmark/0.9 "Repeats, roster, composite"
- **Prerequisites:** RFC-0006, RFC-0028
- **Owner decisions:** Process efficiency has a separate ranking. [Decisions 2, 6 and 8](README.md#decisions-2026-11-28) govern the runs, paid budget and hardware labels.

## Summary

Show what it took each registered system to build task 1. Readers can compare completion time, tokens, paid API-equivalent cost and local inference-card electricity. Every column has units, a denominator and a link to the five build slots. Process measures have zero weight in every lmark score.

## Motivation

“Kept separate from the score: wall time, tokens by type, API-equivalent cost, and energy in kWh for local models (never $0), with Pareto charts.” Artificial Analysis prices tokens by billing class and plots score against cost and time. Product wrote, “Local models get energy in kWh (from nvidia-smi on [inference host]) at a stated price, or 'n/a, local'; they are never shown as $0 on the Pareto chart.” Inference-card telemetry lets a reader see the measured part of the local bill. [Council, synthesis and product](../docs/council/2026-11-28-v0-council.md) · [Prior art §§1b, 1e and 5](../docs/research/2026-11-28-prior-art.md)

## Specification

### Read the same five slots

Use the ordered RFC-0027 registration and the RFC-0028 ledger for each system. List the five counted attempts, predecessors, charged party, end state, gate, integrity, cap hits and missing evidence. Report all measured consumption, including failed or capped builds. Show infra usage and retries separately so a reader can reconcile the campaign bill.

| Column | Per-build value | System summary |
|---|---|---|
| Completion time (s) | RFC-0003 wall time from the first delivered user message to the qualifying idle end. Exclude preparation, warm-up, verification and scoring. | Mean only for system-charged `done` builds with a passing RFC-0008 gate. Exclude cap stops. Show eligible count / five. Show other attempts' elapsed times in the ledger. |
| Tokens by type | Main session and subagents. Show input, cache read, cache write, reasoning and answer output with their units. Preserve the original RFC-0006 counters and source. | Mean of each measured type over the five counted slots. Show prefill computed/cached separately when available. The tokenizer belongs to the row. |
| Paid API-equivalent cost (USD/build) | Sum the class charges below for the actual requests in the build. Record provider or omp spend and billing mode alongside. | Mean over all five counted slots, including subscription builds and paid failures. Show the class breakdown and cap-hit rate. |
| Local inference-card energy (kWh/build) | Gross electricity across all allocated inference cards during the build window. Show the rate and corresponding card electricity expense. | Mean over all five counted local builds. Paid systems without card measurements show energy unavailable. |

For each mean and rank range use RFC-0027's whole-slot exact bootstrap and its conditional-draw rule for completion time. Retain measured zeros. A missing required reading leaves that metric pending. Show counts and reasons, including draws with no qualifying time. Keep per-attempt gate-failure rates and pass^5 visible. A cheap failed submission spends tokens even though it supplies no completion time. Do not combine these columns into a single efficiency score.

### Price the requests once

Freeze a cohort price table before its first build. Its identifier includes the effective UTC date and content digest. Each row names the provider, exact release, currency (USD), effective dates, service tier, context bands, billing unit, price per million tokens for each billed class, fees, rounding rules and source revision. Archive the source and its retrieval date. Pin the same table and admissible tiers for the RFC-0028 budget. A later tariff produces a separate dated estimate. Keep the original bill and cap decision.

Price each request at its own applicable tier and context band. Split inclusive counters into disjoint billed quantities. For example, subtract cache reads and writes from gross input only when the provider includes them there. Split reasoning from inclusive output only when the counts are known. A single output rate with an inseparable reasoning portion may be priced once as combined output. Mark the split unavailable. Preserve provider inclusion rules, cross-check the totals, and use RFC-0006 source precedence. A missing quantity needed to price a request, or a missing rate, makes its price unknown.

For a simple per-million tariff, charge = Σ(tokens in class × class rate / 1,000,000), plus applicable fees. Follow the pinned billing convention before summing over requests. Apply API-equivalent prices to subscription traffic. Store the invoice separately. Exclude judge calls, app replay and self-use from build charges.

### Measure local electricity

Use RFC-0006's read-only GPU sampler in the GPU container, outside the agent sandbox. With the engine exclusive, sample each card's `power.draw` at one-second cadence and retain timestamps, per-card readings, device and boundary coverage. Clip the trapezoid integral to `t0` through `t_end`, using bracketing samples at the edges. Sum watts × seconds over cards and divide by 3,600,000 for kWh. The 60-second pre-prepare idle sample provides context. Include idle draw during the build. Missing card coverage, a lost sample interval or shared engine leaves the energy estimate unverified.

Label the metric **inference cards only**. Host CPU, memory, fans outside the cards, cooling, build machine and depreciation are outside its scope. For this proposal use a declared reference electricity price of **US$0.15/kWh**, a display assumption for comparing card consumption. A measured 0.50 kWh displays as US$0.075 of card electricity. Preserve adequate precision for small charges. Keep RFC-0006 `cost_usd: null` and `cost_source: "local"`. Display “n/a, local” for API price. Preserve energy for repricing.

### Draw the two Pareto charts

Use one point per registered system. The vertical axis is the unrounded RFC-0027 five-slot mean of the named score snapshot, higher is better. Label the score version. Use the probe score while `score/0.3` is in force. Once RFC-0031 ships, a composite chart requires a complete composite row. Keep different score series in separate charts.

On the cost chart the horizontal axis is mean API-equivalent USD/build. Plot paid rows with both axes available. Show local kWh and priced card electricity alongside the chart with a different unit label. Card-only expense cannot enter the API-cost frontier. On the time chart the horizontal axis is mean qualifying completion seconds. Show eligibility beside each point, for example “4/5 times, 5/5 scores”. An absent time or score gets a listed reason outside the plot.

Lower is better on both horizontal axes. A point dominates another when it costs no more (or takes no longer), scores at least as high and improves strictly on at least one axis. Plot the nondominated points, in increasing horizontal order. Equal coordinates share a frontier position and retain both system IDs. For example, at equal scores $2 dominates $3. Display uncertainty separately. The line uses point estimates and makes no significance claim.

## What ships it

Reconstruct both charts and table from one registered official container cohort. Reconcile a paid bill, a subscription example and a local card trace. Test inclusive reasoning counts, a missing tariff, failed and capped slots, an infra replacement, a time-ineligible fast exit, equal points and a dominated point. Verify the example electricity conversion and the absent local API point. Show a missing sample as unavailable. Keep jailed rehearsals and derivatives private and unofficial. Cleared releases use hardware-role aliases and RFC-0018 review.

## Comparability note

Within each system, pool only matching RFC-0001 time keys, including task, harness, serving, hardware, toolchain and isolation. The cross-system board describes registered configurations under common task, slot, budget and measurement rules. Show each row's time key. A change across time keys cannot establish a within-system speedup. Tokenizers, tariffs, completion-time eligibility and card coverage affect interpretation. Compare paid prices only on a common tariff revision and energy only on like inference hardware and coverage. A different electricity price changes the expense column alone. Preserve the original chart and snapshot.

## Dissent

- **delivery** placed a first process board in the speed loop: “RFC-009 Process ranking v1 board (needs 005 and 008), separate from the score” at 0.2.

## Open questions

Which provider tariff revisions and usage breakdowns can be verified for the confirmed roster? What share of slots supplies completion times and complete card coverage? Report coverage with the first cohort.

## References

- [Owner decisions and scoring](../DESIGN.md) · [Council, product, delivery and architecture](../docs/council/2026-11-28-v0-council.md) · [AA cost and Pareto methods](../docs/research/2026-11-28-prior-art.md)
- [Comparability keys](0001-versioning-and-comparability.md) · [Timing and attribution](0003-clean-room-run-protocol.md) · [Telemetry](0006-process-and-serving-telemetry.md) · [Time eligibility](0008-app-gate-v1.md)
- [Five slots](0027-repeats-and-uncertainty.md) · [Roster and budget](0028-roster-and-budget.md) · [Composite](0031-composite-v1.md)


## Clarifications at acceptance (2026-11-29)

Accepted by the lmark Lead under the owner's delegation (owner veto stands).

- **Energy price, decided 2026-11-29** by the orchestrator seat under the owner's delegation, owner veto standing: the
  published reference price is US$0.15/kWh, so local and remote boards stay comparable. The owner's own tariff may
  become a display option later, never the published reference. Card energy only, labelled as such.
- **Engine reads.** GPU power sampling stays read-only inside the GPU container under the existing host rules.
