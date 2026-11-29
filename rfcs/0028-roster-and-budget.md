# RFC-0028: Roster and budget

- **Status:** Accepted (2026-11-29)
- **Version:** lmark/0.9 "Repeats, roster, composite"
- **Prerequisites:** RFC-0002, RFC-0027
- **Owner decisions:** [2, 3, 6 and 8](README.md#decisions-2026-11-28). The owner retains the roster and effort decision.

## Summary

Register six system keys and exactly five ranked build slots per key. Fix effort before the first slot. From the first paid pilot build, enforce both a US$40 allowance and a token ceiling. The build has no wall-clock deadline.

## Motivation

“Six systems; reasoning effort fixed per model; --max-cost plus a token cap, recorded, with the cap-hit rate published (owner decision 6; a cost cap is not a time limit).” Delivery sought one API build as early as 0.1. Decision 6 applies then too. AA-3D spent $0.20 to $32.08 per scene under a three-hour limit. The cost of six systems × five task-1 builds plus judging remains unmeasured. [Council, 0.9 and evidence gaps](../docs/council/2026-11-28-v0-council.md) · [Prior art §§1c, 3 and 6](../docs/research/2026-11-28-prior-art.md)

## Specification

### Register the cohort

The following roster and omp effort settings answer DESIGN open question 5; they were decided on 2026-11-29 under the owner's delegation (see Clarifications at acceptance). Exact provider releases or checkpoint and their effort mappings are pinned at registration.

| Proposed system | Access proposed | Fixed omp thinking |
|---|---|---|
| Opus | Paid, Anthropic | high |
| Fable | Paid, Anthropic | high |
| Sol | Paid, OpenAI | high |
| Astra | Paid, OpenAI | high |
| DeepSeek | Paid, DeepSeek | high |
| Inkling-2-Mini | Local, NVFP4 | medium |

High is a common requested setting for the paid rows. Medium follows the existing Inkling profile. Verify what the served release actually receives. An unsupported setting or unpinned alias leaves that row unregistered. Return any proposed substitution to the owner.

Freeze one private `cohorts/<cohort-id>/roster.json` and record its SHA-256 before launch. Give each row its registry slug, RFC-0002 `system_key`, provider/release or checkpoint digest, omp binary and profile digests, role map, effective effort mapping, serving configuration, access/billing mode, price and limits revision, and five ordered slots. Compute each key from RFC-0002's canonical model, harness and output-changing serving fields. Verify requested and answering identities on every attempt. A changed effort, answering model or output-changing configuration cannot inherit that row's results.

Bind the common task and cleared starter hashes, isolation, gate, score and layer pins, anchor, slot order and budget to the registration. Use RFC-0029's timed network policy and offline rebuild evidence. Use RFC-0005 disposable containers for ranked builds. Local timed work follows the engine-exclusivity rules. Paid work waits for the owner's provider access and spend authorization within the quota in force.

### Admit each model request

For each paid pilot set omp `--max-cost 40`, including subscription-backed access at API-equivalent prices. Omp 19.2.1 warns that “requests already in flight can finish past it”. Its help lists no token cap. Enforce both limits outside omp on the only permitted model route. The local route is lmark-relay. A paid build has a run-scoped gateway with its own ledger covering the main session, retries, all roles and subagents.

Before launch, pin the RFC-0030 tariff, tokenizer or proven input upper bound, maximum serialized input, maximum generated tokens including reasoning, context limit and provider billing rules. Define a reproducible **token ceiling** for each paid row:

1. Choose the largest allowed input/output pair for the registered request shape. Pin both limits so the pair fits the context. Let Q be the sum of those maxima, counting each token once. Let C be the maximum price in USD of one such request across allowed cache classes, price tiers and fees. Require positive finite Q and C.
2. For a build allowance B, set T = floor(B × Q / C) tokens. This prices the full-window mix. Actual requests can have a different mix, so enforce B independently. For example, with 10,000 input and 2,000 output tokens at illustrative maxima of $2 and $10 per million respectively and no fees, Q = 12,000 and C = $0.04. A $40 pilot then has T = 12,000,000. These are arithmetic examples. Record the actual inputs and T for each route. For ranked paid builds, set omp’s cost flag to the registered B.
3. For the local ranked row, use the largest T in the registered paid roster as an explicit token limit. This keeps a terminating token check without inventing a local API tariff. Register local request limits as well. A local-only rehearsal can use a declared test limit and has no ranked slot.

Before forwarding, reserve in one durable transaction the request's maximum possible billed USD and tokens, against a ledger shared by all callers for this run. Use a safe upper bound for the serialized input, the enforced output limit and the most expensive possible billing class for each charge. Admit only if **settled + outstanding + new maximum ≤ limit** on both applicable counters and within the campaign allowance. Equality is allowed. If other calls hold the remaining allowance, wait for their receipts and retry admission before declaring a cap stop. Missing bounds, unknown billing or an unreconciled prior call suspend admission. A restart recovers outstanding reservations. Reconcile once by call ID, release only verified unused amounts and reserve afresh for each billable retry. A subscription uses the same priced usage and limits even when its invoice has no per-call line. Track invoiced spend separately. Apply any higher applicable billable price in the spend guard. Keep keys outside the build.

### Count the stop and set the ranked budget

When either build limit prevents further requests, retain the receipt, stop the session and mark the budget outcome **`capped`**. Keep the underlying RFC-0003 end state, reason and charged party in the sealed record. Link an outside budget receipt with both limits, price revision, actual usage by type, spend, reservations and limiting counter. A system-charged cap stop fills its RFC-0027 slot even if useful files exist. Score the actual workspace through gate and integrity. A genuine infra failure retains the evidence and linked rerun allowed by RFC-0003. A gateway outage alone cannot establish a cap hit.

Publish cap hits as distinct capped slots / five for each completed row, with both counts and the limiting counters. For pilots or an incomplete row show hits / system-charged builds observed, labelled provisional, and list all attempts and linked infra charges separately. A pilot never fills a ranked slot. Missing billing stays flagged. The first paid pilot needs validated cost telemetry, the scoped gateway and the owner's word before it spends.

After the pilots, compare bills, token mix, cap-hit traces and provider quotas. The lead proposes one paid per-build ranked allowance, recalculated per-row ceilings and a campaign spending limit to the owner. Record the approved amounts **before** the first ranked slot. With five paid rows, five slots each and allowance B, reserve up to 25 × B for the counted builds. Itemize pilot spend, infra retries and RFC-0020 judging separately. Pause if campaign headroom cannot fund the registered allowance for the next slot. A mid-cohort change to B or T starts a new cohort. A judge budget needs separate owner approval for its providers, calls and tokens.

## What ships it

Archive the confirmed roster, versioned tariff and limits, an authorized reconciled pilot bill, and the ranked registration derived from the pilots. Show boundary admissions at equality, a concurrent request held then admitted after settlement, a refusal at each cap, recovery with an outstanding call, subscription accounting and a linked infra rerun. Recompute the totals from receipts, including a capped slot with a passing or failing gate. Release requires official container evidence. Jailed runs and derivatives stay private. Share only cleared records with hardware-role aliases.

## Comparability note

Compare five-slot rows under the same task, roster policy, effort pins, budget, price revision, eligible route and isolation. Display budget changes and cap-hit rates beside results. Retain separate cohorts across a change of timed network policy. A retrospective price estimate cannot reproduce the stopping decisions of a differently budgeted build. The score stays `score/0.3` until RFC-0031 ships.

## Dissent

Delivery wrote, “Before the first paid run: validate cost telemetry on one system and set a published cost cap as a safety stop, with the cap-hit rate reported.” Security said it “needs the owner's word because it ends runs, though it is not a time limit.” Both supported a cap.

## Open questions

Which exact releases, access routes and effort mappings pin the decided roster, and when will the owner provide paid access? What ranked allowance can the pilot bills support, and how many builds stop on tokens before dollars? Record the answers with the registration.

## References

- [Design, owner decisions and question 5](../DESIGN.md) · [Council, architecture, delivery and security](../docs/council/2026-11-28-v0-council.md) · [Decision 6](README.md#decisions-2026-11-28)
- [Run record](0002-run-record-v1.md) · [End states](0003-clean-room-run-protocol.md) · [Five slots](0027-repeats-and-uncertainty.md) · [Supply chain](0029-supply-chain.md) · [Process prices](0030-process-efficiency-ranking.md) · [Judge budget](0020-judge-panel-v1.md)
- Local omp 19.2.1, `omp --help` (cost stop, thinking levels and supported flags).


## Clarifications at acceptance (2026-11-29)

Accepted by the lmark Lead under the owner's delegation (owner veto stands).

- **Roster and effort, decided 2026-11-29** by the orchestrator seat under the owner's delegation ("whatever you decide is
  approved, as long as everything we planned is RFC'd"; "conduct all its roadmap ... i already have decided
  everything"), owner veto standing. The roster is the one the owner named: Opus, Fable, Sol, Astra, DeepSeek and
  Inkling-2-Mini. Effort is high for the five paid models (what he picked by hand for Sol and Gemini in his manual
  trio) and medium for Inkling-2-Mini (the first-light profile). Exact releases and effort mappings are pinned and
  verified at registration as specified above.
- **Other harnesses.** The owner's manual trio also ran the Codex and Antigravity harnesses. They are candidate
  systems for when the harness list opens beyond omp (RFC-0037), not roster entries now.
- **Still the owner's.** Provider keys, quota and spending: no paid run until he provides keys and says so. The
  ranked per-build and campaign allowances are set after the pilot bills, with his approval. Runs on Claude
  subscription models also wait for the weekly quota reset.
- **Capped is a budget outcome**, not a seventh end state; `measurements/1` keeps its six end states.

## Clarification (2026-11-29): Inkling effort is high

Decided by the orchestrator seat seat-8f5c69 under the owner's delegation (owner veto stands), correcting the 0.9 answer: medium
was a mistake. Inkling's chat template defaults to 0.9 (high) when no effort is sent, and omp's medium sends 0.7. New
Inkling-2-Mini runs use **high**, under a new system id (`omp-19.2.1_inkling-2-mini_nvfp4_think-high`), with a new
baseline of N >= 3. Run `01-viewer/omp-19.2.1_inkling-2-mini_nvfp4_think-medium/1` stays as it is. The roster
table's "medium" for Inkling-2-Mini reads "high" from this date.
