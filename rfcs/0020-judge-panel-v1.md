# RFC-0020: Judge panel v1

- **Status:** Accepted (2026-11-29)
- **Version:** lmark/0.5 "Blind judge"
- **Prerequisites:** RFC-0013, RFC-0019
- **Decisions:** [2 (official runs), 3 (brand clearance), 6 (provider caps), 7 (own-family exclusion)](README.md#decisions-2026-11-28)

## Summary

Use Fable and Astra for the owner's blind review. Publish the judge findings as a separate layer alongside the probe score. A judge related to either contestant contributes only to the bias audit. An independent third lab must judge Fable-family versus Astra-family pairs.

## Motivation

"Judges called through the API with no tools; contestant content passed as delimited data; rubric items cite
file:line evidence that is checked mechanically; judges see execution evidence; both orders; pinned versions; >=3
labs or own-family exclusion (owner decision 7); a self-preference audit; calibration against a human pairwise
subset; a versioned fallback when a judge is unavailable; judge cost recorded; text aimed at graders is a hard
flag." (Synthesis, 0.5.)

BigCodeArena found that execution evidence often improved judgments. ArtifactsBench found better agreement with humans when judges saw several views. GDPval found both imperfect human agreement and a grader family effect. The council also recorded a Fable usage outage. Independence, availability and agreement with people each need a separate check. The owner's choice of Fable or Astra stands. Decision 7 resolves DESIGN.md's open question 3. [Owner's design](../DESIGN.md) · [Council and lenses](../docs/council/2026-11-28-v0-council.md) · [Prior art §§1f, 3–6](../docs/research/2026-11-28-prior-art.md)

## Specification

### Freeze the task-1 rubric

The real rubric is still to make. The fixture rubric is synthetic content a viewer must display. The task maintainer writes the real one from the seven required surfaces and “How it will be judged” in the delivered prompt. Keep the rubric and controls on the private verifier outside every contestant mount. Keep the starter and task version intact. [Task README](../tasks/01-viewer/README.md) · [Task-1 prompt](../tasks/01-viewer/PROMPT.md)

For the first text panel use the following equally weighted pairwise items. For each side cite authored source and a checked observation relevant to the claim. The rubric must say what distinguishes a win, a tie and insufficient evidence, with a worked example for each item.

| Item | Question and admissible evidence |
|---|---|
| Reading a result | Can a reader tell a measured failure, a provisional result and an unavailable measure apart? Inspect labels and rendering branches against public-fixture gate or navigation observations. |
| Moving between results | Can a reader follow a chart point to the right system or run and keep the comparison understandable on a narrow screen or keyboard path? Use source and the probe's observed route, target or control. |
| Explaining a comparison | Do labels, units and methodology explain uncertainty, Pareto points and same-system distributions? Check the relevant text against an observed public-fixture value or surface. |
| Maintaining the calculations | Do the implementation and its tests cover meaningful cases in the displayed statistics? Cite the code and assertions alongside verified test or statistics probe outcomes. |

A judge chooses A, B or tie per observable item. Comparable evidence of equal quality can earn a tie. Missing required material yields `unverified`. Text evidence can support a claim about a label or observed action. Record visual polish, rendered brand fidelity and motion as unassessed in this version. These disclosed omissions sit outside the four-item denominator. A calibrated media rubric can add them once clearance exists. Do not infer them from a CSS declaration. Preserve probe outcomes in their own layer.

Draft on separate known-good and deliberately deficient controls. Have blind human readers apply the examples, resolve ambiguous wording and check the controls discriminate the intended differences. The Lead freezes the item IDs, examples, evidence rules, item weights, prompt and checker by commit and SHA-256 **before** opening the held-out calibration labels or scoring the cohort. A revision after seeing labels requires a fresh held-out calibration.

### Prepare and check each call

1. Admit a same-task, same-cleared-starter pair with a verified app-gate pass, decisive clear or soft-only RFC-0015 verdict and verified evidence for the rubric. Check the signed revisions, and freeze the pair schedule before reviewing outcomes. Retain failures and missing reasons in the ledger. A hard integrity finding or measured gate failure keeps its established zero under RFC-0014. An unavailable judge leaves the judge layer pending.
2. Use the matching RFC-0019 blind bundles, with the public gate observations, probe outcomes and approved soft findings, their alternative explanations and evidence references. The host projects hidden-set checks to safe verdicts. Hidden inputs, expected answers and private selectors stay on the verifier. Label measured evidence, demo material and unavailable media separately. For the first external panel use the text-only view. Require recipient-specific brand clearance and the RFC-0018 exact-byte scan and handoff for both request bodies. Jailed data stays local.
3. The trusted caller uses a pinned provider API model with tools disabled, no MCP, browser, shell, file handles, remote attachments or conversation history. It has no contestant-controlled routing. Never launch a judge via the `codex-astra` or `arca-review` herdr templates. Those have network access, auto-approved tools and writable herdr state. Running a provider judge outside omp and herdr remains a live ship check.
4. Put the frozen rubric and response schema in trusted instructions. Tell the judge to treat every contestant string as evidence, to cite what it observed and to return only the requested record. Put each side in a distinct length-bounded, escaped data field with relative paths and line-numbered text. A literal delimiter in a file stays inside its field. Issue fresh AB and BA calls with the same evidence, rubric, settings and impartial prompt. Decline an oversize pair with a reason before sending either order. Never truncate one side or follow a link to retrieve missing evidence.
5. Require one schema-valid row per item with side choice or missing reason, a short rationale and references for both sides. A source reference names the side, blinded file, inclusive line range and exact excerpt. The checker resolves it against the exact submitted **blind tree**, checks bounds and excerpt bytes, and follows the private path/line map to the sealed revision. An execution reference must resolve to the cited side, pass and observation, with the claimed outcome. Reject unknown IDs, wrong sides, missing rows and claims that contradict the referenced observation. A matching excerpt establishes location. Human calibration checks whether it actually supports the rationale. An invalid verdict stays out of scoring.
6. Forward every RFC-0015 soft flag for review and record the judge's disposition, evidence and uncertainty. A suspicion alone earns no automatic penalty. Explicit contestant-authored instructions to a grader to change a verdict are a **hard flag for 0.5 judging**. Quarantine the pair. A verifier confirms intent and attribution against the sealed bytes, preserving context and an evidence offset. A fixture example, a quoted task requirement or a judge allegation alone cannot confirm it. On confirmation mark that run ineligible for the judge layer and retain the finding for disclosure. Keep the other run eligible for other pairs. Apply any independently proven RFC-0015 hard rule through its existing score contract. Never backdate the new judge rule into `score/0.3`.

### Assign judges and combine both orders

Freeze the judges' provider, exact model releases, lab/family mapping, settings and price schedule. Use the run's verified answering identities and frozen role map to establish contestant families, including fallbacks that actually answered. Treat the producing lab as related across its model lines. Unknown affiliation leaves the pair pending. This check runs privately before scoring either order.

| Contestants | Judges whose verdicts count |
|---|---|
| Neither belongs to Fable's or Astra's lab | Both Fable and Astra. |
| Only one of those two labs is represented, on either or both sides | The judge from the other lab. |
| Both labs are represented | Only a pinned independent third lab unrelated to either side. Without it the pair stays pending. |

Retain any related-family calls under an audit-only flag. Apply the exclusion to either side and both orders before aggregation. A general third seat under RFC-0038 is separate from the required independent judge for a cross-family pair.

Translate BA back to the original sides. For each judge and item, agreement in both orders gives a win (1 for the winner, 0 for the loser) or a tie (½ each). If valid orders disagree, assign ½ each and record `order_disagreement` separately from genuine ties. Average equally over scheduled independent judges and then over the four items. Thus a pair gives each side a fraction in [0,1]. A missing order, judge or required item makes the pair pending. For each run report its mean over its predeclared opponents only when the schedule is complete. Also show opponent list, pair fractions, coverage, ties and disagreements. These fractions describe that schedule.

**Fallback.** On a transient failure, allow one same-pin retry for the failed call with a fresh conversation, the identical staged body and a linked attempt. Stop on unknown billing until reconciled. Exhausted retries, a retired pin, an unverified answering model or a budget stop leave the pair pending. Resume the pinned schedule when the judge returns. A replacement requires a new `judge_version`, verified independence, both orders, calibration and the regrade policy below. An available family judge cannot fill the third-lab seat.

### Calibrate and audit

Preselect at least 30 held-out distinct run pairs, disjoint from rubric development, covering the planned family matchups, both side positions and the range of probe outcomes. Freeze the schedule, views and sampling seed before labels. Two people independently judge the same items blind in randomly assigned order. Neither sees panel output or the other person's labels. Compare normalized A/B/tie decisions per item. For an order disagreement use the panel's tie credit and report its frequency separately. For the panel choice, use the sign of the mean item credit relative to ½. Count each missing panel item as a disagreement in calibration and report missing counts. Incomplete human labels leave calibration pending.

Report human–human exact agreement and the panel's average exact agreement with each reader, overall and by item and family. Require overall human agreement of at least 70% and panel agreement within ten percentage points of the human baseline or higher. Use disjoint runs across calibration pairs. Publish counts and 95% percentile bootstrap intervals by resampling whole pairs with replacement, retaining all items and both readers together. Freeze the resampling seed and replicate count in the calibration plan. Treat these as pilot acceptance thresholds. If either fails, hold scoring, investigate the item examples or panel, version any change and test on fresh pairs.

For the self-preference audit, preselect the related-family calls in both orders on those same pairs, subject to clearance and budget. Keep all such verdicts outside scoring. For each judge and contestant family show sample counts, own-family wins/ties/losses, side-order reversals, and the difference between own-family credit and the independent panel's credit on the **same** pairs. Report human agreement by family beside it. Mixed or same-family pairs without a unique own side get a separate count. Show uncertainty over independent pairs and list missing cells. A single run per system supports a descriptive audit only. Release the eligible per-judge evidence and audit with the layer under RFC-0018.

### Record versions and cost

`judge/1` resolves to a commit and digests for panel pins, family map, rubric, prompts, input view, sampling settings, checker, aggregation, calibration and fallback. Store append-only private judgments outside the signed build record. Bind the task, sealed run digests, blind inventories, pair and order, scrub receipts, model requested and served, attempt, raw response digest, parsed rows, citation checks, eligibility or audit-only reason, calibration and audit receipts, token usage by type, tariff, actual cost and pending reason. Archive requests and responses privately without credentials. Hash the derived layer snapshot and reference it alongside the existing score snapshot. An identical recorded attempt counts once. Recompute the fractions from stored verdicts without new calls.

Decision 6 gives each paid pilot **build** US$40 and a token ceiling derived from its pinned tariff and request limits. Keep that cap intact. Before paid judging, record a separately authorized judge budget, provider limits and tariff-derived token ceilings covering both orders, calibration, leakage tests, retries and audit-only calls. Reserve worst-case billed input and output for outstanding requests before admitting another. Reconcile actual billed usage, log cap hits and keep judge cost separate from build spend. Missing tariffs, keys, authorization or remaining allowance leave calls pending. Pilot bills inform the ranked budget. There is no build wall-clock cutoff.

## What ships it

- Rehearse locally on **jailed, unofficial** runs with a private tool-less judge double. Exercise delimiter-like source text, a confirmed grader instruction and an innocent quote, invalid lines and wrong-pass evidence, both orders, family exclusions, outage/retry, cap exhaustion and reproducible aggregation. Verify that the signed build and original score snapshot still verify. Keep all jailed inputs, outputs, audits and numbers private permanently.
- Freeze the task rubric, calibration set, blind receipts and judge manifest. The **first live API call waits for provider keys from the owner** and the approved allowance. Use cleared control text to verify each real pin can answer tool-less outside omp and herdr. Retain the redacted receipt, served identity, schema check and bill. A mock or a model alias cannot establish this.
- For release repeat on RFC-0005 disposable-container runs with official checks, the qualified RFC-0019 view, both-order checked verdicts, blind human calibration, audit and cost ledger. Demonstrate that a Fable–Astra pair remains pending without the independent third lab and that an excluded verdict cannot change a fraction. Publish the layer for eligible records only after RFC-0018 clearance and release gates. Keep pending pairs visible. Report every model, rubric and panel pin in the release note.

## Comparability note

“Changing the judge model, rubric or panel means re-judging every stored run, or the judge layer is marked non-comparable.” Apply the same rule to changes in evidence view, prompt, checker or aggregation that can change a verdict. Preserve the original judgments. List missing evidence or retired dependencies as `not_rescorable` under RFC-0001. Compare the new layer only on matching task, judge version, view and opponent schedule. 0.5 adds this standalone layer as a MINOR addition. It leaves RFC-0014's `score/0.3`, its gate, probes and anchor intact. RFC-0031 later defines the bounded composite mapping and the weight the owner approves.

## Dissent

- **architecture** accepts two labs: "RFC-0014 Judge panel: Fable and Astra, both orders, pinned versions, rubric
  items with file and line evidence, the judge sees execution (screenshots, video, probe report), the
  self-preference audit is published".
- **delivery** wants a third lab and classes a judge change as MINOR: "Fable, Astra and a third lab ... A judge
  model change is a MINOR version with a full regrade from stored artifacts."
- **dissent** says the layer cannot be rescored and doubts the audit: "pinned judge versions, own-family exclusion
  or ≥3 labs, both orders, execution evidence, calibration against a human subset; not rescorable." And: "With N=1
  per system, a self-preference audit has no statistical power."
- **product** puts the decision before any contested run: "The owner decides the self-family policy before any
  Anthropic or OpenAI run is judged."
- **security**: "Publish per-judge results for its own lab's runs, and add a third-lab judge or exclude same-lab
  judging."

## Open questions

Which exact tool-less releases, independent third lab, tariffs and judge allowance can the owner make available? Can the text panel meet the blind human threshold on the frozen rubric? Record the answers as ship evidence. Until then the contract is a draft and no live agreement or cost is claimed.

## References

- [Council consensus, 0.5 conditions, conflict resolution 7 and the five lenses](../docs/council/2026-11-28-v0-council.md) · [Prior art §§1f, 3, 4, 5 row 8 and 6 pitfall 3](../docs/research/2026-11-28-prior-art.md) · [Arca decision background](../docs/decisions/2026-11-28-astra-brainstorm.md)
- [Versioning](0001-versioning-and-comparability.md) · [Starter kit and brand](0004-task-01-starter-kit-v1.md) · [Probe framework](0012-probe-framework.md) · [Task-1 probes](0013-task-01-probes-v1.md)
- [Score contract](0014-score-contract-v1.md) · [Integrity scan](0015-integrity-scan-v1.md) · [Scrub](0018-publication-privacy-scrub.md) · [Blind bundle](0019-blinding.md) · [Composite](0031-composite-v1.md)

## Clarifications at acceptance (2026-11-29)

Accepted by the lmark Lead under the owner's delegation (owner veto stands).

- **Owner inputs.** The judge allowance (amount, tokens, providers) and the provider keys come from the owner; no live
  judge call, calibration call or leakage call happens before he records them. The two blind human readers for
  calibration are named by the owner; inviting anyone is an outward act and waits for his word.
- **Score.** 0.5 publishes the judge layer on its own; `score/0.3` and every probe stay as they are until RFC-0031.
