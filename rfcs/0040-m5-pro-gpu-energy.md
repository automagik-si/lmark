# RFC-0040: GPU energy on the M5 Pro without root

- **Status:** Accepted (2026-11-29)
- **Version:** lmark/2.0 "Game task"
- **Prerequisites:** RFC-0024. Game measurements use RFC-0039.
- **Owner decisions:** Every use of the owner's Mac needs his typed word. A root-level sampler needs his separate word. [Decision register](README.md#other-owner-words-the-rfcs-need-not-among-the-eight)

## Summary

Measure how many game frames the reference GPU presents per joule during each scene of *Dusk Regatta*. Use a read-only sampler from the dedicated standard account if it can resolve GPU energy repeatably. A missing measurement leaves the energy row pending.

## Motivation

The council called for “GPU energy on the M5 Pro without root, shipping only with demonstrated repeatability or the owner's word on a root sampler.” Its timing decision was “GPU power on the M5 Pro stays off the critical path until the game task (2.0).” DESIGN.md names frames per joule as the game efficiency measure. GPU stage time alone gives no energy reading. Delivery observed that `powermetrics` needs sudo and identified sudo-free IOReport readers as unverified candidates. Security left open whether a low-privilege account could read GPU power at all. [Council synthesis, delivery and security](../docs/council/2026-11-28-v0-council.md) · [Design](../DESIGN.md)

## Specification

### Qualify the sampler

1. Before **any** use of the Mac, including discovery, transfer, installation or a repeat visit, obtain the owner's typed word for that use and window. Follow RFC-0024 for the account, approved transfer path, static bundle, browser isolation, mains, idle thermals and anchor drift check. Only the verified static game and trusted tools enter the window. Agents and contestant commands stay off the Mac. A build host may rehearse the protocol under the label **build-host rehearsal, not reference-machine**.
2. Pin the reader, OS build, counter name, physical domain, units, precision, clock and sampling semantics. Prefer a cumulative GPU-domain energy counter. An identified GPU power channel is also eligible with documented sampling semantics. Reject package, CPU, battery and whole-machine estimates. Start with a rootless read. If it cannot qualify, record why. A proposed root collector needs a second, specific authorization naming the binary, data and window. Keep elevated collection separate from the standard-user browser. Apply the same unit, coverage and repeatability checks to its output.
3. In an approved calibration batch, replay a frozen gated game control on the public RFC-0039 seed and route. Predeclare five consecutive passes from reset under identical RFC-0024 pins and a fixed capture policy. Collect a same-duration idle GPU trace before the block. Compare mean power over the active route with idle, accounting for the counter's stated precision. A flat or indistinguishable signal cannot qualify. Keep gross scene energy, including idle draw within each scene.
4. For each of the eight scenes, calculate energy and frames per joule separately on every pass. Both series must be complete and positive. For each series require sample CV (standard deviation with divisor N − 1, divided by the mean) **≤ 0.10** and **max/min ≤ 1.25**, inclusive before rounding. Repeat the control block in a second independently calibrated batch. Each scene's median energy and median frames per joule must be within **10%** of their respective first-block medians. Preserve failed blocks. These pilot limits borrow the repeat and drift tests of RFC-0024/0025 and test variation both within and between batches. A repeatable counter still needs evidence that it measures the GPU domain.

### Measure a scene

Use an eligible game from an RFC-0005 disposable container with its seal, static manifest and game-gate receipt. Before candidate passes repeat the reference-machine anchor check and the game control block against its frozen medians. Take the registered consecutive repeats (at least five) on each candidate. Map the sampler clock and browser presentations to the monotonic clock at benchmark reset. Sample across both ends of the 96-second route. Record requested cadence and actual times. The pilot requires new readings at least once per second across each window, giving at least twelve intervals per full scene at the nominal cadence. A slower physical update rate cannot qualify by reading the same sample more often.

| Quantity | Derivation for each 12-second level |
|---|---|
| Gross GPU energy, J | Clip to the level's exact start and end. For cumulative joules interpolate between bracketing readings at each boundary and subtract start from end. For instantaneous watts integrate linearly between samples (trapezoids). For interval-average watts integrate watts × overlapping seconds, prorating a boundary interval at its reported average. Retain the raw readings, units and method. |
| Presented frames, count | Count distinct game frames the independent RFC-0039 browser observer sees presented in the same half-open window. Attribute a frame on a level boundary to the new level. Exclude setup, repeated display refreshes of an old frame and frames at or after 96 seconds. |
| Frames per joule | Divide that pass's scene count by its positive GPU joules. Report all paired values and the median of the per-pass ratios. Keep scene IDs, energy and frame counts so a reader can see what changed. |
| Electricity display | Show GPU kWh per scene = J / 3,600,000, and reference expense = kWh × **US$0.15/kWh**. Sum the eight scene energies for a pass total. Keep sufficient precision to display small nonzero values. |

A counter reset, missing bracket, gap over one second, uncertain unit or clock alignment, lost frame evidence or competing GPU work invalidates the affected measurement. Keep the reason and raw trace. RFC-0024 interruptions close the batch. Mark variable complete candidate rows unstable under the within-block spread rule. Show every attempt. An unavailable or unstable block supplies no qualifying median.

Put **reference GPU rendering, kWh/scene** beside RFC-0030's **inference cards, kWh/build**. Each has its own window, hardware role and priced amount. Neither kWh nor electricity expense enters a score. Frames per joule is a reported output metric here. Admission to a game layer requires an explicit versioned score mapping. Link any RFC-0047 measured media only to the pass that produced it. Jailed builds and all derivatives stay private and unofficial.

## What ships it

In an owner-authorized window, retain the two passing control blocks, idle and active traces, counter documentation, privileges and calibration receipts. Retain one eligible game's scene table with pass IDs, clocks, raw sampling and presentation ledgers and capture policy. A second reader must reproduce a boundary split, the sum over all eight scenes, a median ratio and its kWh price. Show a dropped sample and an unstable control losing their qualifying result. Record explicit permission if the sampler used root. Only cleared disposable-container evidence can support a release.

## Comparability note

Compare the same game version, scene, seed, route, resolution, refresh mode, GPU domain, reader, cadence, browser/OS and capture policy. A change in any pin starts a new series and requires recalibration and replay of eligible archives. A different display tariff changes the priced column alone. Task-1 app measurements remain under RFC-0025.

## Dissent

No lens disagreed with this scope.

## Open questions

Can a standard account read a documented GPU domain with enough time resolution, and can both calibration blocks pass? If it cannot, the owner decides whether to authorize a named root sampler. Until qualifying evidence exists, the reference row stays pending.

## References

- [Council, architecture RFC-0028, delivery RFC-032, product RFC-0101 and security unknowns](../docs/council/2026-11-28-v0-council.md) · [3DMark prior art §2](../docs/research/2026-11-28-prior-art.md)
- [Reference protocol](0024-m5-pro-protocol.md) · [App measurements](0025-app-efficiency-and-performance-layer.md) · [Process energy and price](0030-process-efficiency-ranking.md) · [Game pass](0039-task-02-game.md) · [Measured media](0047-demo-explorer-and-first-working-build.md)


## Clarifications at acceptance (2026-11-29)

Accepted by the lmark Lead under the owner's delegation (owner veto stands).

- **Owner gates.** Every use of the owner's Mac waits for his typed word; a root sampler needs his separate word.
  The repeatability limits are pilot values. Energy carries no score weight.
