# RFC-0048: Cross-play matrix

- **Status:** Accepted (2026-11-29)
- **Version:** lmark/2.x, first pilot after 2.0
- **Prerequisites:** RFC-0026, RFC-0027, RFC-0039 and at least two systems with playable games.

## Summary

Measure how readily different systems can play a game and how well each system plays across games. Show verified wins and attempts for every player on every eligible build. Report game clarity and player skill as two separate rankings. Both carry zero score weight.

## Motivation

A same-system loss has two plausible explanations. The game may give poor feedback, or the player may steer poorly. RFC-0039 checks whether the builder can play its own game. Applying the same race to other players lets a reader inspect both explanations. The council noted that self-use also measures a system’s ability to use the browser. The later coverage review identified the missing cross-play comparison. [Council, architecture lens](../docs/council/2026-11-28-v0-council.md) · [Decision brief and coverage review](../docs/decisions/2026-11-28-astra-brainstorm.md#proposed-rfc-scope)

## Scope (Arca decision)

Run every pinned player on every eligible generated game, including its own. Use matched goals, seeds, input modality and action allowances. Publish the player-by-game matrix with its denominators, intervals and missing cells. Estimate game clarity across players and player skill across games as two rankings. Keep the diagonal identifiable as self-play. Start once at least two systems have playable games.

## Specification

### Freeze the field before play

Register the player and builder system keys, game task version, the five RFC-0027 build slots per builder, sealed archive IDs, player tool, checker, seed plan, order and budgets before seeing play outcomes. Include each builder’s pinned system in the player roster. Apply RFC-0039’s rendered-scene gate, integrity eligibility and step checks to each build. For each selected seed, verify reset, stable text observations, ordered targets, reproducible steering and terminal checks. Demonstrate that a verifier-held legal action trace can finish that build’s course. Keep the trace private. This admits games with a reachable goal independently of whether their builder won in self-play.

Keep every registered column, including a failed gate, an unreachable course, an unverified check or a missing build. Mark a measured ineligible build with its reason. Failure to find a winning trace leaves reachability unverified unless independent evidence establishes that the goal is unreachable. An unresolved eligibility check leaves the relevant ranking pending. Never substitute a showcase build for a failed slot. Start comparative play when two distinct builders each supply at least one eligible game.

### Give each player the same race

Every game asks the player to pass buoys 1–6 in order and enter the harbour before expiry. Freeze the exact goal text and **five distinct hidden uint32 seeds**, drawn uniformly without replacement before the pilot. Give every eligible build and every player the same five seeds. Each game supplies its own seeded course geometry and wind. Record those differences so the clarity estimate can be read as success on the game as built, including its difficulty.

Run one fresh RFC-0026 restricted session per player, build and seed. The controller resets once. The player gets RFC-0039 observe and step, the same initial observation for that build and seed, rudder and sheet ranges, and 1–600 ticks per step. Allow one tool call per assistant turn and one race per session. Use **40 turns and 600 wall seconds** from goal delivery. All players get text observations only for the common pilot, including systems capable of receiving images. A later image-enabled comparison needs its own matched panel. Keep the seed order fixed across players, isolate each session from earlier attempts and record actual tool, model, effort, tier and serving pins. The model and output routes, fresh browser storage and local engine exclusivity follow RFC-0026.

Count a win only when independent tick replay verifies ordered target entries and a terminal win before expiry. A measured loss, player error, early stop or exhausted allowance counts as a played race with zero wins. Keep turns, seconds, buoys reached and end reason. Lost observations or a checker fault leave the race missing. Recheck the sealed ledger where possible. A necessary infrastructure retry links to the same player, build and seed. A missing paid authorization leaves a visible unplayed cell. Paid sessions require the owner’s keys, quota and spend approval, with provider clearance for the goal and observations.

### Read the matrix in both directions

Rows are pinned players. Columns are individual game builds grouped by builder and ordered by slot. Label all cells where the player matches the build system **self-play**. These form the diagonal blocks. Display wins / verified races, verified / five planned, missing reasons and the five seed outcomes. Show ineligible columns with their build verdict and no planned races. A partial 2/3 with two missing is distinct from 2/5. A matrix diagonal uses this pilot’s five races. RFC-0056 takes its own single registered same-system race.

For each complete build cell, give the 95% bootstrap interval across its five seed outcomes using RFC-0027’s exact five-draw quantiles below. Label this interval **seed variation on one fixed build**. Keep intervals pending for partial cells. Also show a player-by-builder summary with the eligible build count out of five and a whole-build interval. Shared seeds and players belong to the same build when estimating build variation.

| Comparison | Estimate, higher first |
|---|---|
| Game clarity | For each eligible game build, average its win fractions equally across all registered players, its builder included. Rank the individual games by that fraction. For a repeatable builder-level clarity ranking, average those game fractions over that builder’s eligible slots. Show both the player and build denominators. |
| Player skill | For each player, average its five-seed win fractions across eligible slots within each builder. Then average those builder means equally. Every player faces the same games, including its own. One builder with more gate passes cannot gain extra influence. |

For example, suppose the two players win 5/5 and 1/5 on one game and 2/5 and 4/5 on another. Both games have clarity 6/10. On this pair the player means are 70% and 50%. This illustrates how to read the matrix. A ranked system comparison still requires the registered five build slots per builder.

A missing race on an eligible game leaves that cell’s estimate and any ranking estimate that needs it pending. Keep the counts. Do not silently reduce the opponent set. A builder with no eligible game has no clarity estimate and the planned all-builder skill ranking stays pending. Distinguish a measured zero from unavailable play and from a game outside the eligible set. Report full-cohort ranks only when every required estimate is defined.

### Intervals for the rankings

For a fixed game’s clarity, resample its five seed indices with replacement, keeping all players on each chosen seed together. Use the exact 3,125 equally weighted ordered draws. Compare games on the same seed draws for their seed-based rank ranges.

For the player-by-builder summary, builder clarity and player skill, use RFC-0027 whole-slot intervals conditional on the registered players and seed panel. Draw five build slots with replacement per builder. Carry the whole build column, including all players and seeds. Within each draw keep eligible slots and recompute the same means. Disclose and condition out draws with no eligible slot for a required builder. Combine the independent builder distributions by their product weights. Use the **same** selected columns across players in each joint draw, preserving the matched comparison. Different players are never treated as independent draws of games.

Report the 2.5th and 97.5th percentiles, linearly interpolated at zero-based position (count − 1) × p in the sorted, multiplicity-expanded draws. Record method exact, seed metadata 0, draw counts, defined counts and conditioning. Rank unrounded estimates within each joint draw. For ties keep the best and worst occupied ranks. Round the lower percentile of best ranks down and the upper percentile of worst ranks up. Label the interval unit, distinct build and seed counts, and cohort on both boards. The build interval describes new builds under this plan. It gives no estimate of variation across a new player roster.

## What ships it

- From a preregistered official pilot with at least two builders of eligible games, independently reconstruct every player-by-build cell, the self-play diagonal, seed plan, allowance receipts and both rankings. Link counts to session and replay digests. Verify the tied-clarity example and a shared-column resample.
- Demonstrate a loss, a capped player, a measured ineligible game and an interrupted race. Reproduce the corresponding denominators, pending states, exact interval endpoints and tied rank bounds. Check that reversing player or column order preserves both estimates.
- Require RFC-0005 disposable containers for the builds and separate player sessions. All jailed evidence and derivatives stay private and unofficial. Release only cleared summaries under RFC-0018 and the owner’s publication gates. Both ranking tables stay outside every composite.

## Comparability note

Compare only a common task, roster, eligible build set and slot policy, seed panel, modality, action and time caps, player pins and checker. Preserve a dated matrix with every exclusion and retry. A new panel or a changed allowance starts a new matrix. The pilot adds no points to task 2 or RFC-0042.

## Dissent

This scope was added after the council synthesis.

## Open questions

How often can the verifier establish a winning trace for an independently designed course? How much do the five seeds and five build slots separate players and games? Keep coverage and interval widths beside the pilot before revising either count.

## References

- [Decision brief and coverage review](../docs/decisions/2026-11-28-astra-brainstorm.md#proposed-rfc-scope) · [Restricted self-use](0026-self-use-protocol.md) · [Run-bootstrap intervals](0027-repeats-and-uncertainty.md)
- [Game, step mode and race checker](0039-task-02-game.md) · [Task-02 score contract](0056-task-02-score-contract.md) · [Multi-task aggregation](0042-multi-task-aggregation.md)


## Clarifications at acceptance (2026-11-29)

Accepted by the lmark Lead under the owner's delegation (owner veto stands).

- **Unscored.** Game clarity and player skill are separate rankings, never in the score. Five seeds per cell is a
  pilot value. Paid players wait for the owner's keys and spend; non-omp players for RFC-0037.
