# RFC-0026: Self-use protocol

- **Status:** Accepted (2026-11-29)
- **Version:** lmark/0.8 "Self-use"
- **Prerequisites:** RFC-0005, RFC-0012, RFC-0021
- **Owner decision (2026-11-28):** “The model plays its own game (for an app: uses it)”. Decisions 2 and 8 govern official runs and public hardware-role aliases. [DESIGN](../DESIGN.md) · [Decision register](README.md#decisions-2026-11-28)

## Summary

A fresh omp session of the system that built the task-1 viewer answers five questions through its running interface. The result shows correct answers out of five, turns, elapsed time and the input modality available to that session. Self-use is a separate layer in 0.8. RFC-0031 owns its eventual composite weight.

## Motivation

“A fresh session in a separate container that can reach only the served output; the same pinned browser tool for every system, with an accessibility-tree path for text-only models such as Inkling; five hidden questions rotated each pass; modality recorded; epsilon floor applied.” The security lens found that omp's default bash, read, grep, glob and eval tools would let the agent look up the source and fixtures. Its rule was “The self-use session gets browser tools only.” Delivery added “Never the owner's Chrome through omp's browser relay.” [Council synthesis and lenses](../docs/council/2026-11-28-v0-council.md)

Inkling's served configuration uses `--language-model-only` and declares `input: [text]`. In AA-3D, early inspection of a model's own render tracked Elo (Spearman 0.82). In GDPval, a formatting prompt raised visual self-inspection from 15% to 97% and the win rate by five points. As architecture observed, “self-use measures the system's browsing ability as much as the output's quality.” The seven viewer surfaces provide the subject matter. The task README still lists the real questions as work to do. [Prior art, §§1c and 4](../docs/research/2026-11-28-prior-art.md) · [Task brief](../tasks/01-viewer/PROMPT.md) · [Task materials](../tasks/01-viewer/README.md)

## Specification

### Prepare the pass

1. Start after the build timer ends. Verify the sealed workspace, the RFC-0008 gate pass and the RFC-0014 integrity eligibility. Use RFC-0012's offline hidden rebuild from the locked install, replacing all of `fixtures/` and building again without reinstalling. Bind its digest and declared entry to the pass. Open only that rebuild on the private verification port (the verifier allocates `--verification-port` for a dynamic entry). The owner preview, public fixture build and arena are separate services.
2. Start a new omp process in a separate disposable sandbox with an empty workspace, fresh browser storage and a fresh profile. Copy the build's declared model, provider, effort, tier, serving settings and omp binary pin. Check actual serving identity against the build record. Exclude build files, sessions, caches, memory, skills, context files, shell environment and auxiliary models. A model switch, missing identity or unexpected context invalidates the pass. The existing Go runner may start and observe omp. Omp drives every turn.
3. Allow exactly two destinations across the session. Omp reaches only the pinned model endpoint, through this run's own lmark-relay for a local model or its scoped auth gateway for a paid one. Chromium reaches only the private output origin, including its verification port. Isolate their transports so page scripts cannot reach the model and the tool cannot send arbitrary requests. The serve process stays offline. Retain effective devices, routes, mount checks and external egress evidence. The pool, keys, verifier and other runs are outside every jail mount. Treat rendered content as untrusted under RFC-0021. The interactive hidden build stays on the private verifier.
4. RFC-0005's accepted provider contract lists agent, install and offline profiles. Official self-use needs an approved way to bind the output bridge and model route with the restrictions above, with no npm route. Until disposable containers support it, rehearse in separate bubblewrap network namespaces with private loopback and only the scoped forwards. Shared host networking fails preflight. Both the build and self-use session need eligible container provenance to publish. All bubblewrap results and derivatives stay private and labelled **jailed, unofficial**.
5. For a local model, reserve the engine and build host under the same exclusivity rules as a timed build. Use the runner's existing guard wait, refuse to start with another lmark session or queued or running requests, and use the run's own relay and external RFC-0006 telemetry throughout. Other builds, self-use sessions, gates, probes and previews wait. Retain a loss of exclusivity as an unverified attempt with its cause.

### Give omp one browser tool

Pin the app gate's Chromium headless shell by version and binary digest from the task lock. Use its CDP driver over a private pipe, with a fresh 1440 × 900 CSS pixel viewport at scale 1. Start at the declared entry. One tool, `viewer_browser`, returns the current accessibility tree with role, name, state and observation-scoped element references. It can activate a referenced control, focus it, enter text, send ordinary navigation keys, scroll or go back within this viewer. Return a fresh observation after each action. Every system can complete the task by this path. Add a viewport screenshot operation to this same tool only when the actual served model accepts images. Record **text** or **text and image** even when the model never requests a screenshot.

Follow RFC-0013's semantic navigation contract. The model chooses the viewer's links and controls. The tool exposes rendered UI only. Reject raw URLs, source and fixture reads, arbitrary scripts or CDP commands, developer tools, browser chrome, file choosers, downloads and external navigation. Apply the origin restriction to redirects, frames, workers and subresources too. Use neither the owner's Chrome nor omp's browser relay. Capture actions and observations outside contestant control.

Omp 19.2.1 documents an exact module allowlist. Use a pinned read-only single-file extension registered with `pi.registerTool`, selected by `--trusted-extension <absolute-file> --tools viewer_browser`. Disable ambient discovery, MCP, memory, LSP, skills, rules, context files and auxiliary services in the clean launch. Omit `--no-tools`, which excludes extension tools. The built-in browser runs inside general-purpose `eval`. Verify the effective model-facing tool schemas on every request and the allowed operations of the extension before scoring. An extra tool, a missing browser or an unexpected image path makes the attempt unverified. Keep the extension, profile and schema digests with the pass.

### Choose questions on the private verifier

The task maintainer keeps the pool under the verifier's gitignored task path `tasks/01-viewer/hidden/self-use/`. Keep it out of version control, agent profiles, both rebuilds and every served asset. Only the five drawn prompts and their answer types reach the session. Keep raw sessions with those prompts private. For a paid system, the selected questions and browser observations must have clearance for that provider under the cohort’s data and brand policy. Withhold the pass if that clearance is missing.

Freeze 25 questions, five in each of five groups covering leaderboard filters, chart comparisons, run details, multi-run comparison and task summaries. Each record contains a private stable ID, group, wording, required answer type and unit, exact expected value, hidden fixture/reference digest and a private UI route demonstrating the answer. Use one unambiguous value visible on a working viewer. Require a hidden-only entity or an answer that differs on the starter data. Reject starter sample questions, paraphrases, static methodology facts, ties without an explicit tie rule and near-duplicate queries. Derive the key independently from the pinned hidden reference. Calibrate every question through visible controls and the accessibility tree on the RFC-0012 known-good viewers, including its independent positives. The calibration route stays with the verifier.

Predeclare run IDs and pass order within each system's task cohort. Maintain an unused list per group, pool revision and system. For each run, use its full run ID as the seed. Rank unused IDs within each group by SHA-256 of the RFC-8785 canonical JSON array `[pool_digest, run_id, group, question_id]`, breaking ties by ID. Take the lowest from each group in the group order above. Reserve all five together in the private ledger before starting omp. After five distinct passes all 25 have appeared once. Refill the five groups for the next cycle. Record seed, cycle, order, pool and reference hashes, prior reservations and drawn IDs. A linked infrastructure retry reuses the original draw and consumes no new reservation. Recover interrupted reservations from the ledger.

### Check the answers and record the result

Deliver one fixed instruction template with the entry point, the five numbered prompts, answer types and caps. Ask for a final JSON object keyed by strings `"1"` through `"5"`. Values are JSON strings for exact displayed labels or IDs, or JSON integers for counts and values in a stated whole unit. Only admit questions whose exact answer is recoverable at the displayed precision. Accept null for an unanswered item. In a single final response, parse one JSON object with unique keys and no surrounding prose. A malformed envelope, duplicate key or extra key fails the submission. In a valid object score each slot independently. A missing key, null, wrong type or wrong value gets no credit. Compare integers by exact value and strings by exact case-sensitive Unicode text after NFC normalization and trimming outer whitespace. Give one point per match. Require at least one recorded observation of the hidden viewer through the tool before awarding credit. The checker runs outside the sandbox and gives no feedback during the pass.

| Measure | Pilot rule |
|---|---|
| Correct answers | Report the integer count over a fixed denominator of five. A completed submission has bounded credit `correct / 5`. On a system failure or cap keep any observed answers for diagnosis and assign zero raw credit. |
| Turns | Count one assistant response per generation, including tool requests and the final answer. Several calls in one response count as one turn. Allow at most **40 turns**. A final answer on turn 40 qualifies. If it requests more work, stop before turn 41. |
| Wall time | Start the monotonic clock when the prepared session receives the five questions. Stop on its final response, failure or the **600 s** deadline, whichever comes first. Use the controller’s completion timestamp to accept a final response at or before the deadline. Stop outstanding work at the cap. Include inference and tool time. Exclude setup, hidden rebuild and checking. Record the end reason and elapsed time separately from build time. |

Show raw correctness, status, turns, seconds and modality together. Time and turns are descriptive. For an eligible pass normalize raw credit against a positive frozen self-use pass of RFC-0014's named anchor on the same protocol. Apply its bounded mapping `min(2000, max(50, 1000 × credit / anchor_credit))`. A measured failure, a cap or zero correct earns the **50-point epsilon floor** on that scale. A missing or zero reference leaves normalized points pending. A failed gate or confirmed hard integrity flag retains RFC-0014's run-level zero and skips self-use. Missing prerequisites, a verifier fault or a lost observer yield null with a reason. Keep and link infrastructure retries. No result here changes the existing `score/0.3` snapshot.

Store a private, content-addressed `self-use/1` report alongside the sealed record. Bind the run and archive IDs, gate and integrity digests, isolation and effective egress, system identity, input modality, browser/tool/profile pins, draw, delivered prompt digest, checker and anchor revision, all outcomes and timings to the transcript and observation digests. Preserve earlier revisions. The cleared result page can show the separate layer under RFC-0018, with stable hardware-role aliases only. Keep the key, questions, raw answers, traces, hidden data and host map private.

## What ships it

- On the private verifier, replay a five-pass draw and one linked retry from the ledger. Recover all 25 IDs once, and the retry's original five. Independently reproduce the answer keys on the hidden build and demonstrate that a starter-only control cannot supply them. Replay the checker on perfect, partial, malformed, all-wrong and capped submissions, with exact deadline and turn-boundary cases.
- Exercise text-only and image-capable system profiles with the same tool and browser pin. Show the accessibility path working on the calibrated controls, and a screenshot only on the image-capable path. Inspect the effective tool list and denied file, raw resource and network access. Show that an extra tool, missing observer or lost engine exclusivity gives an unverified result.
- Ship 0.8 only with RFC-0005 disposable containers and the restricted routing in place. Retain an eligible same-system pass against its own gated hidden rebuild, a positive anchor receipt and a measured failure at the floor. Recompute the layer from sealed evidence and resolve the original `score/0.3` snapshot. Publish only the cleared separate layer and comparability note under the existing release gates.

## Comparability note

“Self-use scores before it are void.” Compare 0.8 results within a common task, hidden fixture, calibrated pool and draw policy, checker, browser/tool and viewport, caps, anchor and isolation policy. Show modality next to every result and identify changes in served system. A changed protocol needs fresh sessions on eligible stored outputs, or a new series with missing evidence identified. Rechecking stored answers can reproduce only the original observations. Jailed results stay private. As in 0.7, `score/0.3` remains in force until RFC-0031.

## Dissent

- **Architecture** placed “a fresh session, the same pinned browser tool for every system, five hidden questions, modality recorded, the ε floor applied” in “0.6 to 0.7, reference machine and self-use.”
- **Delivery** proposed “0.6 Self-use” with “success, turns and time measured.” **Product** also placed it in 0.6 and asked for “the same DOM and screenshot tools for every system”.
- **Dissent** placed it in 0.7 with “declared tool access, text-only systems flagged”. **Security** proposed “Spec 0.8, RFC-008 Self-use sandbox”. The synthesis adopted 0.8.

## Open questions

Can the pinned omp binary expose exactly the one documented extension tool on every served system? Can the container provider enforce the two scoped routes and prove page-to-model isolation? The pool, checker, controls and positive anchor pass still need ship evidence. Use private pilot results to assess whether 40 turns and 600 seconds allow five ordinary UI lookups across modalities. Freeze any revision before a comparative cohort.

## References

- [Council synthesis and the five lens proposals](../docs/council/2026-11-28-v0-council.md) · [Prior-art review](../docs/research/2026-11-28-prior-art.md)
- [Run record](0002-run-record-v1.md) · [Clean-room launch](0003-clean-room-run-protocol.md) · [Sandbox provider contract](0005-run-sandbox.md) · [Engine telemetry](0006-process-and-serving-telemetry.md)
- [App gate](0008-app-gate-v1.md) · [Task runtime lock](../tasks/01-viewer/environment.lock.json) · [Hidden rebuild and controls](0012-probe-framework.md) · [Semantic navigation](0013-task-01-probes-v1.md)
- [Score contract](0014-score-contract-v1.md) · [Publication clearance](0018-publication-privacy-scrub.md) · [Untrusted output](0021-bootstrap-site-and-untrusted-output-serving.md) · [Separate app layer](0025-app-efficiency-and-performance-layer.md) · [Composite](0031-composite-v1.md)
- Omp 19.2.1, `omp --help` and bundled manuals `extension-loading.md` (“Exact module allowlist”), `extensions.md` (tool registration) and `custom-tools.md` (CLI tool validation).

## Clarifications at acceptance (2026-11-29)

Accepted by the lmark Lead under the owner's delegation (owner veto stands).

- **Pilot values.** 25 questions per pool revision, 40 turns and 600 s are pilot values, revisited with task-1
  evidence through an RFC change. The 1440 × 900 viewport follows RFC-0008.
- **Order of work.** The question pool is written by a worker on the verifier and reviewed by the lead; it is never
  committed. Its calibration waits for RFC-0013's calibrated navigation plan (W12/W19). The first private rehearsal
  uses Inkling (local, text-only) under the timed-run engine rules; paid systems wait for the quota and budget limits
  in force and for provider clearance of the drawn questions.
- **Anchor.** The anchor's self-use pass is the anchor run's own system using the anchor workspace, under this
  protocol; with only jailed runs it is `anchor/0`, private.
- **Score.** 0.8 publishes self-use as its own layer; `score/0.3` stays until RFC-0031.
