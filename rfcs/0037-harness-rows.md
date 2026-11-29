# RFC-0037: Harness rows

- **Status:** Accepted (2026-11-29)
- **Version:** lmark/1.x (additive)
- **Prerequisites:** RFC-0002
- **Owner decision (2026-11-28):** Only terminal agents run in herdr. The CLI drives the agent. lmark writes no agent harness. Every 0.x run uses omp, and every run records its harness. Only the owner can open the list. [Design](../DESIGN.md) · [Decision register](README.md#other-owner-words-the-rfcs-need-not-among-the-eight)

## Summary

“Harness rows, only once the owner lifts omp-only.” Compare one pinned model across terminal CLIs, with one system row per CLI configuration. The owner's manual trio included Codex and Antigravity. They are the first candidates for admission. The six registered omp systems keep their places. [Council synthesis](../docs/council/2026-11-28-v0-council.md) · [Roster clarification](0028-roster-and-budget.md#clarifications-at-acceptance-2026-11-29)

## Motivation

Artificial Analysis ran one model through 13 harnesses. Its comparison shows why the CLI belongs on the row, yet it omits CLI versions. Architecture proposed “harness comparison (only once the owner admits a second harness)”. Delivery placed it in 1.1 and product listed it among later 2.x and 3.x work. DESIGN already defines two CLIs with the same model as two systems. Readers need to see which parts of the system differed. [Prior art §1b and §5 row 1](../docs/research/2026-11-28-prior-art.md) · [Council lenses](../docs/council/2026-11-28-v0-council.md) · [What a row is](../DESIGN.md#what-a-row-is)

## Specification

### Register a terminal CLI

After the owner's decision, freeze a launch recipe for each candidate version. Herdr launches its native terminal entry point. The Go runner prepares, times and observes it. The CLI chooses tools and drives every turn. For each clean-room control, the recipe must give the literal flags or config keys for that binary, the readback method and the expected result. Use the candidate’s documented switches and verify them at admission. A candidate requiring a desktop session or a replacement agent loop cannot qualify.

| Record on each run | Evidence |
|---|---|
| Executable and model | Hash the resolved binary and pin any separately loaded CLI package by digest. Read the version from the binary. Record the provider, exact requested release or checkpoint, configured roles, effective reasoning effort, tier and fallback policy. Check every answering model, including child sessions, against the outside model-route receipts. |
| Launch and isolation | Keep the template revision, exact native argv, delivery method, herdr version and wrapper state. Start with a fresh workspace, home, profile and session directory. Separate warm-up usage, then inventory and hash the profile files and resolved settings. Keep prior histories, credentials, host instructions and caches outside the mounts. |
| Effective config and tools | For each native flag or config key, record the requested value, effective readback and evidence source. Verify approval mode, loaded instructions, skills, extensions, tool schemas, helper models, web access, automatic updates and telemetry exports. Pin built-in instructions and tools where the CLI exposes them. Deny ambient discovery and extra network routes. Record an absent native feature explicitly and verify its effect through the tool list or egress evidence. |
| Telemetry | Map native session events to turns, tool calls, compactions, child sessions and end states. Use outside runner clocks, relay or gateway receipts, engine readings where available and sandbox logs to corroborate timing, serving identity, usage and cost. Keep source digests in the private manifest. An unmeasured quantity is null with its reason. Missing proof of identity, prompt match, isolation or a required tool restriction blocks admission. |

Keep RFC-0002's model, harness and output-changing serving fields in the canonical `system_key`. Include the effective native policy and pins in that harness identity. Retain `config_key` for the full configuration and `time_key` for a timing series. The existing `measurements/1` block specifies omp's twelve roles and profile hash inputs. Use a separately versioned record schema for native roles and config files whose meanings differ. Validate sealed omp records and recompute their original keys under their recorded schema. Never fill an omp field with a fictitious role or switch.

### Admit the pinned launch

1. Run RFC-0005's `sandbox-check` and image-and-launch red-team checks in a disposable container. Retain mount, tool and egress readbacks. Repeat for each candidate image and launch policy.
2. Exercise the same preparation and prompt path with RFC-0003's null program. It receives the exact prompt, leaves the workspace empty, exits and produces a valid record with a failing gate. Then smoke-test the actual CLI on a small known task in a fresh profile. Verify the first user message byte for byte, observe a native tool call and its result, and check the final artifact. Measure from delivery through the first idle turn end with no background work. Preserve the six RFC-0003 end states and charge rules.
3. Validate both records against their schema, verify every artifact digest and recompute all three keys. Compare the smoke transcript with the external receipts. Repeat preparation with a fresh profile and check that it carries no first-run state into the next run. A changed binary, tool policy or output-changing config needs a new registration and admission evidence.
4. For 1.x self-use, start the **same admitted CLI and model** in a fresh separate container on its own gated hidden rebuild. Apply RFC-0026's exact pinned `viewer_browser`, modality, question draw, checker and caps. Check the model-facing schema on every request. Only the browser reaches the output and only the CLI reaches the model. Demonstrate that shell, file reads, arbitrary scripts, extra tools and other destinations are unavailable. An extra tool or missing observation leaves the pass unverified and the candidate outside the cohort. The 1.0 protocol continues to use omp.

### Compare rows in a new cohort

Register an admitted candidate and a matched omp row before launching either arm. Pin one model release, provider, effective effort, tier, fallback policy, serving settings and tool permissions across arms. Freeze the task, starter and brand subset, budget policy and limits, hardware, isolation, gate, scoring revisions, anchor and dated arena cut. Native tool implementation and built-in prompt differences belong to the CLI and must be visible. The same-model view requires the registered model to answer every model request in both arms. An unexpected answering model or unmatched effort breaks that comparison. Retain the attempt and reason in its ledger.

Register five fresh ordered slots per system under RFC-0027/0028. Admission and pilot runs earn no slot. A system-charged failure or cap consumes its slot. Only a linked infrastructure rerun can replace an infra attempt. Paid pilots and campaigns require the existing owner-approved access, quota and spending limits. Account for every attempt under RFC-0033.

Group the view by model and cohort. Label each row with its CLI, version, profile and system key. Show all five slots, gate passes and pass^5, cap hits, score mean, exact 95% whole-build interval and cohort rank range where defined. Link each attempt, failure and pending reason. Show process time, tokens and cost separately under their own keys. Keep native replays private where RFC-0018 provides no cleared export path. The public attempt record can link to a cleared text-only projection. A missing required layer leaves the composite pending. Readers can inspect two harnesses side by side without pooling their runs into a model score.

## What ships it

1. **Record the owner's own words lifting omp-only.** Until then, no candidate run starts, including null, smoke, self-use or paid pilots.
2. Archive a complete admission for at least one candidate, including a rejected mismatched prompt and an extra-tool self-use control. Show that old omp records still validate with their stored keys and that the same model on the admitted CLI gets a distinct key.
3. Complete a registered five-slot comparison for omp and the admitted CLI using RFC-0005 disposable containers. Reproduce both rows from their ledgers. Require RFC-0018 clearance and owner authorization for publication. Jailed runs and their derivatives remain private and unofficial.

## Comparability note

No 1.0 number changes. The 1.x view compares separately registered systems on matching task and scoring contracts. It preserves the frozen 1.0 roster, anchor, snapshots and ranks. Changing the CLI starts a separate timing series under RFC-0001/0003. A time shown next to another harness's time cannot establish a within-system speedup.

## Dissent

No lens disagreed with this scope.

## Open questions

Which CLI will the owner authorize first? Can its pinned terminal release expose the active tool schemas, answering model and effective effort, and provide the restricted browser required for self-use? Resolve these in admission before assigning any slots.

## References

- [RFC-0002 run record](0002-run-record-v1.md) · [RFC-0003 clean-room launch](0003-clean-room-run-protocol.md) · [RFC-0005 sandbox](0005-run-sandbox.md) · [RFC-0006 telemetry](0006-process-and-serving-telemetry.md)
- [RFC-0026 self-use](0026-self-use-protocol.md) · [RFC-0027 repeats](0027-repeats-and-uncertainty.md) · [RFC-0028 roster](0028-roster-and-budget.md) · [RFC-0033 publication](0033-publication-rules.md)
- [Council synthesis 1.x, architecture RFC-0025, delivery RFC-026 and product roadmap](../docs/council/2026-11-28-v0-council.md) · [Prior art §1b and §5](../docs/research/2026-11-28-prior-art.md)


## Clarifications at acceptance (2026-11-29)

Accepted by the lmark Lead under the owner's delegation (owner veto stands).

- **Owner gate.** No candidate harness runs until the owner lifts omp-only in his own words; the orchestrator seat's
  2026-11-29 note names Codex and Antigravity as the first candidates, not roster entries. Paid access follows
  RFC-0028.
