# RFC-0012: Probe framework

- **Status:** Accepted (2026-11-29, lmark Lead under the owner's delegation; the owner can veto)
- **Version:** lmark/0.3 "Probes and integrity" (first scores, internal)
- **Prerequisites:** RFC-0005, RFC-0008
- **Decisions:** [1 (internal scores), 2 (sandbox), 8 (public aliases)](README.md#decisions-2026-11-28)

## Summary

A trusted controller drives the submitted viewer through Chromium and compares what a user can see with private expected results. A scoring pass can be replayed from a sealed submission, a versioned probe bundle and a recorded seed.

## Motivation

“Probes run outside the page's process, with randomised names and seeds, are validated against a null build and a known-good build, and are versioned so stored artifacts can be rescored.” Delivery gives the reason for testing the verifier itself. “Each probe is validated against a null build and a known-good build (agentbench's own T04 check was itself wrong).” A null build alone cannot expose a check that rejects every submission. [Council, synthesis and delivery](../docs/council/2026-11-28-v0-council.md)

## Specification

### Boundary and inputs

After RFC-0003's timer stops, validate the run record, manifest and final workspace archive. Require a verified `app-gate/1` pass to score probes. Use RFC-0008's sandboxed install, post-install copies, offline serve bridge and Chromium CDP driver. A sealed run may use a separately derived gate verdict bound to its archive. Keep the score and all replay evidence outside the sealed record. The owner preview has a different network policy and lifetime. [RFC-0007](0007-owner-preview.md) · [RFC-0008, acceptance clarifications](0008-app-gate-v1.md)

The controller takes the run ID, workspace digest, gate evidence, task version, sandbox mode, pinned runtime, public and hidden fixture pins, probe bundle and pass seed. It reads the reference answers outside contestant processes. Only the hidden build and serve receive the read-only hidden `fixtures/` tree at the documented swap point. The reference outputs, controls, probes, seed and audit logs stay outside **every agent mount**, including the agent's copied profile. Store the probe bundle and authoritative reference on a verifier separate from the build host. RFC-0004 permits the hidden fixture store on the build host during first light until the Arca container milestone. [RFC-0004 §7 and clarifications](0004-task-01-starter-kit-v1.md)

For either sandbox mode the controller issues user actions, reads browser observations and decides the verdict outside the page process. The only tools in the browser are measurement adapters such as Chromium's accessibility tree or an isolated, pinned axe collector. Keep private selectors, case plans, expected values and scoring logic outside the renderer. Treat page scripts, console text and test output as contestant evidence. Retain screenshots, accessibility observations, request counts and command exit status from the verifier.

### Pass plan and result

1. Give each probe a stable logical ID. `probes/1` resolves to a manifest containing the scorer commit and SHA-256 digests of the ordered probe definitions, private case generator, reference outputs, measurement adapters and calibration expectations. Issue a new bundle ID for any change and keep the old manifest resolvable. Each definition gives the task, prerequisites, action, required observation, units, comparison, tolerance and score contribution.
2. Draw 128 random bits from the verifier's system random source once per new scoring pass, before viewing any result. Record the seed privately. For each case compute SHA-256 over the RFC-8785 JSON array of the seed (lowercase hex), probe ID and stable case key. Sort by digest then case key to obtain the permutation, and use the digest as the opaque case name. Use fixed coverage strata and fresh browser storage between independent flows. Randomisation changes order and case names without changing which obligations earn credit. Record resolved inputs and actions. A retry for a verifier error reuses that plan and links the first attempt.
3. Return one row per planned case with probe ID, case name, fixture digest, viewport, expected and observed value, unit, tolerance, outcome, reason, earned credit and evidence digests. `pass` and `fail` are observed. An absent required feature on a working verifier fails. `unverified` names a verifier fault and leaves credit null. `skipped` names its prerequisite, e.g. a failed gate. A missing result cannot quietly shrink the denominator. RFC-0014 owns the run total.
4. Seal a private derived report with schema `probe-report/1`, run ID, measurement and archive hashes, gate digest, tool and bundle pins, isolation, seed, plan, calibration receipt and rows. Save checksummed evidence with it. Write by content digest, then attach its reference to the score snapshot. Replaying a pass uses the recorded plan and inputs. Link later passes to their predecessors. Keep private names, values and selectors out of publication.

### Calibrate each probe before it scores

The lmark task maintainer builds and freezes **`viewer-control/1`**, a small working implementation of the seven task surfaces. It reads the supplied fixtures, computes the statistics, includes meaningful offline tests and meets every v1 flow. The maintainer checks its output independently against RFC-0004's Python reference on both sets. Store its source, built archive and lock digest on the private verifier, outside any repo tree an agent jail mounts. The gate smoke viewer and an Inkling score anchor serve other purposes.

Run each probe in calibration mode, even when normal scoring would short-circuit. The RFC-0003 empty submission must earn no credit anywhere. For checks that require a live document, also supply a runnable null control with the targeted feature broken, e.g. a wrong interval, a missing keyboard action or excessive transfer. Require the null submission to be caught by the gate and each dependent row to record its unavailable prerequisite. Require an observed failure for the broken case and a pass on the working control for **each** probe. Bind receipts to the exact probe, controls, reference, runtime and isolation. A failed or missing receipt disables scoring until the repaired bundle passes calibration.

## What ships it

Retain the calibration matrix and both control digests. A second operator must reconstruct one pass from the sealed archive and private report and obtain the same planned cases and credits. A new seed must change case names while retaining coverage. Demonstrate that the agent cannot read verifier assets and that a lost observer yields an unverified row. Exercise both bubblewrap and disposable containers. Bubblewrap reports, numbers and rates stay private and labelled **jailed, unofficial**. The 0.3 release requires RFC-0005's Arca-provisioned containers and RFC-0015's two controls.

## Comparability note

“These are the first scores; a probe change means rescoring stored artifacts or a non-comparable note.” Pin the bundle, fixture/reference hashes, runtime, mode and coverage. Keep the previous snapshot. If a stored workspace or required observation is unavailable, record the layer as `not_rescorable` with the reason under RFC-0001. Runs built in a jail retain their original eligibility after replay.

## Dissent

No lens disagreed with this scope.

## Open questions

Can the pinned browser adapters observe every required control from a separate driver? The maintainer must demonstrate complete observations on the working control in each mode and document any unsupported cases before freezing the bundle.

## References

- Synthesis: Conditions, 0.3 RFC-0012.
- Lenses: architecture (RFC-0010 Probe framework of its numbering), delivery (RFC-012), product (RFC-0020).
- Prior art: §4 Berkeley RDI checklist (null submission; measure from outside the process); §5 row 11; §6
  pitfall 10.
- [DESIGN, stages 2–3](../DESIGN.md) · [W6 gate and CDP evidence](../docs/reports/2026-11-29-w6-app-gate-report.md)
- [Council text](../docs/council/2026-11-28-v0-council.md) · [Prior-art notes](../docs/research/2026-11-28-prior-art.md)

## Clarifications at acceptance (2026-11-29)

- **Where verifier material lives before containers.** Until RFC-0005's container milestone, the probe bundle,
  reference outputs, `viewer-control/1`, seeds and probe evidence may sit on the build host, outside the repo tree
  and outside every path an agent jail mounts, as RFC-0004's clarification allows for the hidden set. A verifier
  separate from the build host is required before any published score. Results produced this way are **jailed,
  unofficial**.
- **Navigation calibration.** The versioned navigation plan is calibrated on `viewer-control/1` and on at least two
  more known-good viewers built independently with a different structure (another framework, routing scheme and
  markup). A probe stays disabled while its navigation fails on any of them. Reason: one control would fit the
  navigator to one design, so a working viewer built another way would score "missing UI" failures. The extra
  viewers are kept with the other verifier material.
- **Independent positives (lead ruling, 2026-11-29, after W12).** A known-good viewer counts toward the navigation
  calibration only if it shares no page templates, markup generators or statistics code with the other positives
  (byte-identical or derived files disqualify it) and was built without reading their sources. W10's `viewer-alt-a`
  and `viewer-alt-b` share `pages.mjs` and `stats.mjs` with `viewer-control/1`, so they stay as extra positives (they
  must still pass) but do not satisfy this rule. Two more positives are built clean-room by separate workers on
  different models.
- **Expected failures of broken controls (lead ruling, 2026-11-29).** Each broken control declares its expected failing
  set: its target probe plus the collateral probes its mutation necessarily breaks, derived from the mutation and
  written beside the sealed archive before the matrix runs. It must fail its target, may fail only its declared
  collateral, and must pass everything else. `starter-only` declares the hidden-fixture cases of `viewer.bt`,
  `viewer.pareto` and `viewer.distribution` as collateral; its public-set cases and the fixture-independent probes must
  pass.
- **Collateral is derived, not observed (lead ruling, 2026-11-29, after W12).** Probes always use the fixture plan,
  never the data a viewer happens to serve. A broken control's collateral is every case whose required entity (run,
  pair, system, value) comes from the data its mutation removes or replaces, computed from the fixtures alone. For
  `starter-only` that is every hidden-set case of `viewer.data`, `viewer.bt`, `viewer.pareto` and
  `viewer.distribution`, the hidden-set arena cases of `viewer.offline` and `viewer.keyboard`, and the hidden-set run
  drill-down cases, because the starter and hidden sets share no eligible pair, run ID or media digest. An expectation
  file amended after a matrix started records its fixture derivation and its amendment time, and that control's
  matrix is run again under it; observed results are never the reason for an amendment.
