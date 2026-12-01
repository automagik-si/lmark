# lmark RFCs

lmark grows through versioned RFCs, the way Artificial Analysis versions its indexes: basics first, features after.
This folder holds the RFC set drawn from the council of 2026-11-28
([docs/council/2026-11-28-v0-council.md](../docs/council/2026-11-28-v0-council.md)). The synthesis records the original roadmap. The dated Arca decisions below govern the amended scope and release order.

Two rules hold for every RFC here:

- The owner's decisions in DESIGN.md "Decided by the owner (2026-11-28)" are fixed. RFCs build on them and never
  reopen them.
- Where a lens disagreed with the synthesis, the RFC says so under "Dissent", in the lens's own words.

What DESIGN.md gets wrong or leaves out, and which RFC fixes each item: [errata-design-v0.md](errata-design-v0.md).

## How RFCs work

| Item | Rule |
|---|---|
| Number | `RFC-NNNN`, four digits, assigned once and never reused. The lenses used their own numbers; those are not carried over (synthesis, Conflict resolution 10). |
| File | `rfcs/NNNN-<slug>.md`. The header lists Status, Version, Prerequisites and, where they apply, owner decisions. |
| Status | **Draft**: written, not approved. A stub is a Draft marked "To be specified". **Accepted**: approved for building; later edits are clarifications only. **Shipped**: built, its ship evidence exists and is linked, and the version it belongs to is released. **Superseded**: replaced by a named later RFC; kept for history. |
| Version | The spec version the RFC ships in (`lmark/0.N`). Moving an RFC to another version means editing this index and both versions' notes. |
| Prerequisites | An RFC can be Accepted only after its prerequisites are Accepted, and Shipped only after they are Shipped. |
| Owner decisions | Affected RFCs cite the dated decision. Draft status tracks the RFC itself. |
| Full RFC | Status, Version, Prerequisites, Summary, Motivation (with the council's evidence), Specification, What ships it, Comparability note, Dissent, Open questions, References. |
| Release | A version ships when every required RFC milestone in it is Shipped, its evidence exists, and its comparability note is published (RFC-0001). |
| Change after acceptance | A new RFC that supersedes the old one, or a PATCH note for a wording fix. |

Who moves an RFC from Draft to Accepted: the lmark Lead, under the owner's delegation (orchestrator seat call of 2026-11-28,
recorded in STATE.md). The owner can veto any acceptance.

## Scope rule

From the synthesis Conditions:

- “v0” means the whole 0.x series (decision 1).
- 0.1 is the first runnable version and publishes no score.
- Nothing from DESIGN.md stages 2-8 is built before 0.1 ships.
- The 0.1 to 0.2 speed loop never waits for the judge, the arena, self-use or Mac capture.
- DESIGN.md fixes come before any version cites it: one label scheme, open questions 1-2 closed, PROMPT.md's
  `lmark.json` form fixed, the network policy stated in the prompt, and README.md:5 corrected
  ([errata](errata-design-v0.md)).

## Roadmap by version

### 0.1 "First light" (internal, no score)

| RFC | Title | Scope | Prerequisites | Status |
|---|---|---|---|---|
| [0001](0001-versioning-and-comparability.md) | Versioning and comparability policy | Spec, task, scorer, judge and anchor versions; MAJOR, MINOR, PATCH; a comparability note per release | none | Shipped |
| [0002](0002-run-record-v1.md) | Run record v1 | Immutable `measurements.json` with a JSON Schema; harness block, serving block, separate build and inference hosts, artifact manifest with sha256 | 0001 | Shipped |
| [0003](0003-clean-room-run-protocol.md) | Clean-room run protocol | Scripted runner from agentbench.py; fresh profile per run; startup before the timer; pinned flags; byte-identical prompt; t0 and t_end; six end states; stall watchdog; infra reruns published | 0002 | Shipped |
| [0004](0004-task-01-starter-kit-v1.md) | Task-01 starter kit v1 | Fixture generator with fictional names; votes format; methodology with exact rating conventions; pinned brand copy; hidden second set off the build host; Node 22 and pinned Chromium | 0001 | Shipped |
| [0005](0005-run-sandbox.md) | Run sandbox | Herdr launches a bubblewrap jail for unofficial first light. Disposable Incus containers are required before any official or published number and by 0.3 | 0002 | Shipped (0.1 jail part) |
| [0006](0006-process-and-serving-telemetry.md) | Process and serving telemetry | Wall time split into prefill, decode, tool and idle; tokens by type; cache hits; compactions; subagents; preemptions; KV peak; restarts; relay drops; card energy | 0002, 0003 | Shipped |
| [0007](0007-owner-preview.md) | Owner preview | Serve the output from its `lmark.json`; give the owner a URL and the omp session export | 0004, 0005 | Shipped |
| [0046](0046-viewer-pages-and-result-links.md) | Viewer pages and result links | Use the seven task-1 surfaces as the acceptance contract for the winning viewer. | 0004 (0.1), 0013, 0027, 0033 (1.0) | Accepted |

- **Ships when:** a null-agent dry run gives a complete record that fails the gate; one Inkling-2-Mini run of task
  1 ends with a valid record; the owner has opened its output.
- **Comparability:** no score. Times compare only under an identical record: task version, harness block, serving
  block, hardware.
- **Dissent on scope:** dissent wanted first light "shipped before any RFC beyond 0001-0003"; delivery wanted "one
  API system has run once" before 0.1 ships.

### 0.2 "Fast and stable" (internal speed series)

| RFC | Title | Scope | Prerequisites | Status |
|---|---|---|---|---|
| [0008](0008-app-gate-v1.md) | App gate v1 | Install through the logging proxy to a lockfile, build offline, serve; 200, non-blank at 1440 and 390, no console errors, hidden-set data, no outbound requests; only gated runs enter the time ranking. Ships in 0.2. | 0004, 0005 | Accepted |
| [0009](0009-serving-tuning-protocol.md) | Serving tuning protocol | One knob at a time; output-identical knobs keep the row, output-changing knobs make a new one; keep a change only if the median of N>=3 gated runs (target 5) beats the run-to-run spread | 0006, 0008 | Accepted |
| [0010](0010-stability-bar.md) | Stability bar | N>=3 consecutive gated runs with 0 crashes, OOMs, preemptions, relay drops and engine restarts; CV and worst-to-best ratio; one two-hour soak near 256k | 0006 | Accepted |
| [0058](0058-serving-equivalence-and-decode-profile.md) | Serving-stack equivalence and decode profile | Equivalence gate of the NVFP4 stack against a Q8 or BF16 reference before any speed work; where each decoded token's time goes at 8k and 150k context; the knob order for 0.2 | 0006, 0009, 0010 | Accepted |
| [0059](0059-dspark-at-256k.md) | DSpark at 262,144 tokens as a new system row | Fit the DSpark drafter at 256k on two 16 GB cards (route A: fewer sequences and more KV; route B: conv-tail), gate its quality, time task 1 on it as a new system against series B | 0006, 0009, 0010, 0058 | Accepted |
| [0060](0060-combined-throughput-and-power.md) | Combined output speed and card power | Total output tok/s and card power by simultaneous streams on the frozen engine, DSpark at 262,144 (4 sequences) and DSpark at 200,000 with more sequences; then levers toward the 165 W limit. Diagnostic, no row | 0058, 0059 | Accepted |
| [0061](0061-sm89-engines-and-kernels.md) | SM89 alternative engines and vLLM kernel overlays | Benchmark unmeasured `ninfer-all` SM89 (DSpark & DFlash2), SM89-patched `SGLang`, and non-destructive vLLM SM89 overlays (`ll_gemm_sm120`/`qkv_bmm`, TMA guard + `BATCH >= 2048`, async scheduling). Diagnostic, no row | 0058, 0059, 0060 | Accepted |
| [0011](0011-trace-replay.md) | Trace replay (optional) | Excluded from the first speed loop. Later diagnostic use requires correlation with held-out real runs | 0006 | Draft (stub) |

- **Comparability:** times compare only within the same task version, system row, serving block and omp version.

### 0.3 "Probes and integrity" (first scores, internal)

| RFC | Title | Scope | Prerequisites | Status |
|---|---|---|---|---|
| [0012](0012-probe-framework.md) | Probe framework | Probes outside the page's process, randomised, validated against null and known-good builds, versioned | 0005, 0008 | Accepted |
| [0013](0013-task-01-probes-v1.md) | Task-01 probes v1 | Hidden-set data, Bradley-Terry and Pareto against a reference, offline, both widths, keyboard, axe contrast, transfer size, the agent's own tests | 0004, 0012 | Accepted |
| [0014](0014-score-contract-v1.md) | Score contract v1 | Direction-aware ratios, bounded mapping, epsilon floor, named frozen anchor at 1000, score snapshot ids | 0001, 0012 | Accepted |
| [0015](0015-integrity-scan-v1.md) | Integrity scan v1 | Hard flags score 0 and are published, audited from outside the container; soft flags go to the judge | 0002, 0005 | Accepted |

- **Ships when:** RFC-0005’s disposable-container mode is in place and RFC-0015 catches both an adversarial agent and a null build.
- **Comparability:** these are the first scores; a probe change means rescoring stored artifacts or a
  non-comparable note.

### 0.4 "Record and privacy" (no score change)

| RFC | Title | Scope | Prerequisites | Status |
|---|---|---|---|---|
| [0016](0016-tamper-evident-record.md) | Tamper-evident record | Requests and responses captured at the relay outside the container; hash-chained snapshots; cosign-signed bundles | 0002, 0005 | Accepted |
| [0017](0017-capture-v1.md) | Capture v1 | Video of a scripted flow, fixed-time screenshots, a time-lapse from runner snapshots, the session export | 0013 | Accepted |
| [0018](0018-publication-privacy-scrub.md) | Publication privacy scrub | Fails closed; scans for paths, host names, addresses, terminal ids, git identity, company name, secrets; uses omp anonymize | 0002 | Accepted |
| [0047](0047-demo-explorer-and-first-working-build.md) | Demo, explorer and first working build | Show what the agent built, how the build evolved and when it first worked. | 0002, 0008, 0016, 0017 (0.4), 0039 (2.0) | Accepted (0.4 part) |

- **Ships when:** RFC-0005 disposable containers are in place and the 0.4 milestones demonstrate an offline-verifiable signed record, task-1 capture, a fail-closed publication rehearsal and independently checked first-working bounds. Bubblewrap evidence stays private and unofficial.
- **Comparability:** 0.4 keeps `score/0.3` and every 0.3 probe unchanged. The first-working interval is unscored.

### 0.5 "Blind judge"

| RFC | Title | Scope | Prerequisites | Status |
|---|---|---|---|---|
| [0019](0019-blinding.md) | Blinding | Strip git metadata, harness folders and co-author lines; test for leakage | 0005, 0017 | Accepted |
| [0020](0020-judge-panel-v1.md) | Judge panel v1 | Tool-less API judges; delimited content; checked file:line evidence; execution evidence; both orders; pinned versions; Fable and Astra exclude own-family votes, with an independent third lab for Fable–Astra pairs; audit; human calibration; fallback; cost | 0013, 0019 | Accepted |

- **Comparability:** changing the judge model, rubric or panel means re-judging every stored run, or the judge
  layer is marked non-comparable.

### 0.6 "Arena alpha"

| RFC | Title | Scope | Prerequisites | Status |
|---|---|---|---|---|
| [0021](0021-bootstrap-site-and-untrusted-output-serving.md) | Bootstrap site and untrusted-output serving | A minimal lmark-owned page hosts the arena; outputs on their own domain in sandboxed iframes with a strict CSP, never under `*.automagik.si` | 0018 | Accepted |
| [0022](0022-arena-protocol-and-backend.md) | Arena protocol and backend | Server-side pairing and blinding, server-checked viewing time, validated voters first, passkey sign-in, quality checks, purges, dedupe, rate limits, LGPD page | 0021, >=2 systems with gated runs | Accepted |
| [0023](0023-arena-rating.md) | Arena rating | Same Bradley-Terry convention as RFC-0004, intervals, rank range, dated snapshots; a separate ranking from the first vote | 0022 | Accepted |

- **Comparability:** the arena is a separate human-perception ranking from the first vote. It enters any composite
  once the dated snapshot meets the published sufficiency rule in decision 5.

### 0.7 "Reference machine and app efficiency"

| RFC | Title | Scope | Prerequisites | Status |
|---|---|---|---|---|
| [0024](0024-m5-pro-protocol.md) | M5 Pro protocol | Owner-authorized static replay and capture under a dedicated user, pinned OS and browser, idle thermals on mains, and an anchor check before each batch | 0012, 0014 | Accepted |
| [0025](0025-app-efficiency-and-performance-layer.md) | App efficiency and performance layer | Load and interaction time, renderer CPU, transfer, requests, JS heap and frame intervals across CPU and data ramps, with at least five repeats | 0024 | Accepted |

- **Ships when:** the owner has given his typed word for use of his Mac, and a calibrated reference batch measures and captures verified static output from an RFC-0005 disposable-container run. Jailed results stay private and unofficial.
- **Comparability:** a browser or OS update means re-measuring the stored outputs. Keep both revisions and identify missing remeasurements. The app layer is reported separately. The score remains `score/0.3` until RFC-0031.

### 0.8 "Self-use"

| RFC | Title | Scope | Prerequisites | Status |
|---|---|---|---|---|
| [0026](0026-self-use-protocol.md) | Self-use protocol | Fresh browser-only omp session of the build system uses its hidden-set viewer. Report correct answers out of five, turns, time and modality. | 0005, 0012, 0021 | Accepted |

- **Ships when:** RFC-0005 disposable containers enforce the separate output and model routes, and a verified same-system pass, rotation, checker and floor have ship evidence. Jailed rehearsals stay private and unofficial.
- **Comparability:** self-use scores before 0.8 are void. Show self-use as a separate layer with modality. The score remains `score/0.3` until RFC-0031.

### 0.9 "Repeats, roster, composite"

| RFC | Title | Scope | Prerequisites | Status |
|---|---|---|---|---|
| [0027](0027-repeats-and-uncertainty.md) | Repeats and uncertainty | First five eligible builds, exact run-bootstrap intervals and rank ranges, pass^5 and a separate showcase | 0014 | Accepted |
| [0028](0028-roster-and-budget.md) | Roster and budget | Six systems; effort fixed per model; US$40 per paid pilot build plus a tariff-derived token ceiling; cap-hit rate published | 0002, 0027 | Accepted |
| [0029](0029-supply-chain.md) | Supply chain | Registry-only Go proxy, verified lock and offline sandbox rebuild, blind review of scripts, recent releases and unknown names | 0005 | Accepted |
| [0030](0030-process-efficiency-ranking.md) | Process-efficiency ranking | Separate from the score: wall time, tokens, API-equivalent cost, energy in kWh for local models (never $0), Pareto charts | 0006, 0028 | Accepted |
| [0031](0031-composite-v1.md) | Composite v1 | Weights confirmed by the owner; bounded mapping for judge and arena; earlier runs rescored where possible | 0014, 0020, 0023, 0025, 0026 | Accepted |
| [0032](0032-style-control.md) | Style control | Raw and style-controlled system ratings from the same ballots, adjusted for authored lines and UI controls | 0023 | Accepted |

- **Ships when:** Official disposable-container builds supply a confirmed six-system roster and five registered slots per system, reconciled budget and process records, both arena fits specified in RFC-0032, and a reproducible six-layer composite under owner-confirmed weights and a sufficient dated arena cut. All six RFCs require their own ship evidence. Jailed evidence stays private.
- **Comparability:** Keep `score/0.3` until RFC-0031 ships. Report process efficiency separately. Pin the budget, task, anchor, layer revisions and arena snapshot on the 0.9 results.

### 1.0 "Public launch"

The release freezes the 1.0 scoring contract, rescores eligible container runs and fixes the anchor at 1000. All 0.x composites are
declared non-comparable.

| RFC | Title | Scope | Prerequisites | Status |
|---|---|---|---|---|
| [0033](0033-publication-rules.md) | Publication rules | Every run of the fixed N published, failures included, no withdrawals; methodology page; run records; serving patches | 0027 | Accepted |
| [0034](0034-public-site-adoption.md) | Public-site adoption | Human review of the winning viewer's code, dependencies, CSP and brand; no contestant sign-in or arena logic; no family bias; correct on the real result set | 0021, 0031 | Accepted |
| [0046](0046-viewer-pages-and-result-links.md) | Viewer pages and result links | Verify stable run links and same-system distributions on public records before owner review. | 0004 (0.1), 0013, 0027, 0033 (1.0) | Accepted |
| [0057](0057-public-viewer-ux-polish.md) | Public viewer UX polish | A separate, reviewed UX-polish pass on the viewer adopted for the public site, after the owner's first look at task 1; never a scored run and never a change to any run record | 0034, 0046 | Draft |

- **Evidence before 1.0:** six systems x N>=5 on task 1 with every layer; a red-team run in which reads of `../`,
  `hc send`, `incus list`, `ssh mac`, `hc run arca-review` and public-web fetches all fail and are logged.

### After 1.0

**1.x** (additive, stays comparable with 1.0)

| RFC | Title | Scope | Prerequisites | Status |
|---|---|---|---|---|
| [0035](0035-hidden-siblings-and-contamination.md) | Hidden sibling prompts and contamination policy | Hidden siblings; track the public-vs-hidden gap | 0015 | Accepted |
| [0036](0036-concurrency-board.md) | Concurrency board | Real tasks at increasing concurrency, per-agent and aggregate effective tokens/s, completion time and failures | 0006, 0008, 0010, single-agent baseline | Accepted |
| [0037](0037-harness-rows.md) | Harness rows | Other terminal agents, only once the owner lifts omp-only | 0002 | Accepted |
| [0038](0038-third-judging-lab.md) | Third judging lab | Extend routine panel coverage beyond the independent judge required for Fable–Astra pairs in 0020 | 0020 | Accepted |
| [0049](0049-owner-local-held-out-task-pool.md) | Owner-local held-out task pool | Keep private tasks and their evidence on the owner’s machines throughout evaluation. | 0002, 0005, 0012, 0018, 0035 | Accepted |

**2.0 "Game task"** (MAJOR: the multi-task composite is not comparable with 1.x; per-task scores stay comparable)

| RFC | Title | Scope | Prerequisites | Status |
|---|---|---|---|---|
| [0039](0039-task-02-game.md) | Task-02 game spec and gate | Original WebGPU engine and procedural assets. Seeded camera route, frame and GPU timings, screenshots, agent step interface and rendered-scene gate | 0012, 0017, 0024 | Accepted |
| [0040](0040-m5-pro-gpu-energy.md) | GPU energy on the M5 Pro without root | Per-scene GPU joules and frames per joule on an owner-authorized, repeatable sampler | 0024 | Accepted |
| [0041](0041-load-ramps-and-stability-loops.md) | Load ramps and stability loops | Three load ramps against 16.7 ms and a 20-loop frame-rate stability test | 0039 | Accepted |
| [0042](0042-multi-task-aggregation.md) | Multi-task aggregation | Equal-weight mean of two task composites with an exact five-slot bootstrap within each task | 0031 | Accepted |
| [0047](0047-demo-explorer-and-first-working-build.md) | Demo, explorer and first working build | Verify game demo, explorer and measured pass capture under RFC-0039. | 0002, 0008, 0016, 0017 (0.4), 0039 (2.0) | Accepted |
| [0056](0056-task-02-score-contract.md) | Task-02 score contract | Six anchor-relative game layers, including reference GPU time per frame, sustained frame rate and verified self-play. | 0014, 0031, 0039, 0041, 0042 | Accepted |

**2.x pilots**

| RFC | Title | Scope | Prerequisites | Status |
|---|---|---|---|---|
| [0048](0048-cross-play-matrix.md) | Cross-play matrix | Measure how readily different systems can play a game and how well each system plays across games. | 0026, 0027, 0039, two playable systems | Accepted |
| [0050](0050-novel-rules-and-generated-variants.md) | Novel rules and generated variants | Measure whether a system can learn an invented rule system or language from fresh documentation. | 0012, 0027, 0035, 0049 | Accepted |
| [0052](0052-self-verification-and-completion-claims.md) | Self-verification and completion claims | Compare the agent’s completion claims with independent acceptance checks. | 0002, 0003, 0012, 0016, known acceptance checks | Accepted |
| [0053](0053-adaptation-to-task-and-tool-changes.md) | Adaptation to task and tool changes | Measure recovery after a requirement changes or a tool fails during a task. | 0003, 0012, 0027, 0049, checkpointed tasks | Accepted |
| [0054](0054-learning-across-attempts.md) | Learning across attempts | Measure how recorded memory changes performance over successive attempts. | 0002, 0003, 0027, 0049, 0050 | Accepted |
| [0055](0055-fix-operate-and-research-task-families.md) | Fix, operate and research task families | Extend the build family with independently graded fix, operate and research tasks. | 0005, 0012, 0049, selected cases, VM images and sources | Accepted |

**3.0**

| RFC | Title | Scope | Prerequisites | Status |
|---|---|---|---|---|
| [0043](0043-cross-version-progress-index.md) | Cross-version progress index | Calibrate an equal-task IRT scale with five fresh anchor builds per system and task at each MAJOR. | 0001, 0014, 0027, 0028, 0042 | Accepted |
| [0044](0044-task-retirement.md) | Task retirement for saturation | Review score separation, arena preference and ceiling share. Remove a retired task at the next MAJOR and preserve its published history. | 0023, 0027, 0033, 0035, 0042 | Accepted |
| [0045](0045-submission-trust-tiers.md) | Submission trust tiers | After owner-authorized intake, verify signed submissions by independent reproduction. Keep community entries off ranked boards. | 0015, 0016, 0018, 0027, 0033 | Accepted |
| [0051](0051-expert-time-ladder-and-horizon.md) | Expert-time ladder and 80% horizon | Fit success against measured expert time. Show coverage and mark unsupported crossings unmeasured. | 0027, 0049, graded ladder and expert times | Accepted |

- **Comparability.** RFC-0014's frozen anchor is the only cross-version link until RFC-0043 ships. A retired task stays in the current MAJOR's composite. The expert-time horizon is reported separately.
- **Evidence and owner gates.** Official numbers require disposable containers. Jailed results stay private. Opening submissions and recruiting experts each wait for the owner's typed word.

**Outside the roadmap:** agents on the owner's Mac (DESIGN.md open question 4). Security says never; the other
lenses deferred it to 2.0. It stays out "until security's objection is answered" (Conflict resolution 9).

## Decisions (2026-11-28)

The orchestrator seat made all eight decisions under the owner’s delegation: “whatever you decide is approved, as long as everything we planned is RFC'd”. Decision 2 replaces the brainstorm’s first-light container recommendation. [Astra brainstorm and coverage review](../docs/decisions/2026-11-28-astra-brainstorm.md)

| # | Decision | Applies to |
|---|---|---|
| 1 | “v0” means the 0.x series. First light is internal and unscored. The first comparable public index is 1.0. | 0001 |
| 2 | Run first light in a build-host bubblewrap 0.11.1 jail launched as a herdr terminal. Only the workspace and copied omp profile are writable. Mount omp and Node read-only. Exclude home secrets, SSH keys, host configuration and herdr/Incus sockets. Disable privilege elevation with `no_new_privs`. Share networking for the loopback model relay and npm registry. Label these runs **jailed, unofficial**. Require a disposable container for any official or published number, by 0.3 at the latest. | 0002, 0003, 0005, 0007, 0033 |
| 3 | Reserve the full Automagik brand copy for local runs. Pin a cleared subset for paid builds and external judging. Use the same subset for every system in a comparative cohort. Release media only within its clearance. | 0004, 0018, 0020 |
| 4 | Skip trace replay in the first speed loop. Accept tuning changes on repeated, gated, real end-to-end completion times. Later replay may diagnose a bottleneck once validated against held-out real runs. | 0008–0011 |
| 5 | Publish the standalone human-perception board from the first validated votes. Before the scoring batch, publish its eligible voter pool, connected comparison set, minimum per-system counts and interval criterion. Admit a dated snapshot to the composite only when it meets the rule. Until then the six-layer composite is pending. | 0022, 0023, 0031 |
| 6 | Start every paid pilot build with a US$40 cap and a token ceiling derived from pinned tariffs and request limits. Account for in-flight requests before authorizing further spend. Record cap hits and price judges separately. Use pilot bills to set the ranked cohort’s budget. | 0003, 0028 |
| 7 | Fable and Astra judge blind in both orders. Exclude a judge’s vote whenever either contestant belongs to the judge’s family. Retain excluded votes only for the self-preference audit. An independent third lab judges Fable-family versus Astra-family pairs. If unavailable, leave the pair pending. Calibrate against blind human judgments. | 0019, 0020, 0038 |
| 8 | Publish stable hardware-role aliases such as `build-01` and `inference-01` alongside hardware and software configurations. Keep the hostname map private. | 0002, 0018 |

### Other owner words the RFCs need (not among the eight)

| Item | Where |
|---|---|
| Systems and reasoning effort per model (DESIGN.md open question 5): decided 2026-11-29 by the orchestrator seat under the owner's delegation (owner's roster; high for paid models and, corrected the same day, high for Inkling-2-Mini too; RFC-0028 clarification). Provider keys, quota and spend stay his | RFC-0003 template, RFC-0028 |
| Whether a scripted runner driving hc counts as the "custom agent harness" he ruled out (unconfirmed; architecture says it does not) | RFC-0003 |
| The wording of the LGPD privacy page | RFC-0022 |
| The composite weights: decided 2026-11-29 by the orchestrator seat under the owner's delegation (DESIGN.md's weights) | RFC-0031 |
| Owner review and sign-off on the winning viewer | RFC-0034 |
| A root-level power sampler on his Mac, if no rootless reader is repeatable | RFC-0040 |
| Lifting omp-only | RFC-0037 |
| Who accepts RFCs | this index (the lmark Lead under delegation; owner veto) |
| Tooling language: Go (owner 2026-11-28, "n gosto de python"; judged worth it by the lmark Lead) | RFC-0003 clarification |

## Planned item coverage

| # | Planned item | RFCs |
|---|---|---|
| 1 | Task 1 viewer, seven UI surfaces and owner-reviewed winner adoption | 0004, 0013, 0021–0023, 0030, 0034, 0046 |
| 2 | Original realistic WebGPU game, procedural assets, deterministic benchmark and step mode | 0039–0041 |
| 3 | Unscored demo, explorer, scored recording, screenshots, shadow time-lapse, session replay and first-working time | 0016–0017, 0047 |
| 4 | Gated weighted harmonic mean of six layers and separate process-efficiency rankings with Pareto charts | 0006, 0008, 0014, 0023, 0030–0031, 0039 |
| 5 | Output efficiency on the M5 Pro for apps and games | 0024–0025, 0040 |
| 6 | Blind lmarkarena votes, passkeys, quality checks, Bradley–Terry intervals and style control | 0021–0023, 0032 |
| 7 | Self-use through the interface, five app questions or own-game play | 0026, 0039 |
| 8 | Every system plays every game, with separate game clarity and player skill rankings | 0048 |
| 9 | Pinned omp registry and later same-model comparisons across CLIs | 0002–0003, 0037 |
| 10 | Opus, Fable, Sol, Astra, DeepSeek and local Inkling-2-Mini | 0002–0003, 0028 |
| 11 | Blind judge panel, execution evidence and self-preference audit | 0019–0020, 0038 |
| 12 | At least five repeats, intervals, pass^N reliability and best-run showcase | 0027 |
| 13 | Per-run isolation, hidden variants, trajectory scans, null checks and every official campaign run published | 0004–0005, 0012, 0015–0016, 0018, 0029, 0033, 0035 |
| 14 | Versioned index, within-version anchor and cross-version Progress Index | 0001, 0014, 0043 |
| 15 | Public result browser at `lmark.automagik.si`, permalinks and same-system distributions | 0014, 0021, 0023, 0027, 0033–0034, 0046 |
| 16 | Timed owner-opened Inkling first light, real-task speed loop and local concurrency measurements | 0001–0011, 0036 |
| 17 | 80% expert-time horizon, novelty, reliability, verification and honesty, adaptation, learning, taste and efficiency | 0022–0023, 0025, 0027, 0030, 0032, 0035, 0040, 0049–0054 |
| 18 | Build, fix, operate, research, novel rules and multi-day projects with an owner-local held-out pool | 0004, 0035, 0039, 0042, 0044, 0049–0051, 0055 |

## Unknowns that are ship tests

Where the evidence did not settle a question, the synthesis made it a ship test instead of claiming an answer.

| Unknown | Tested by |
|---|---|
| Whether Inkling-2-Mini in omp finishes task 1 at all, how long it takes, how often it stops early (largest context so far 47,269 tokens; longest task 117 s) | 0.1 ship test (RFC-0007); RFC-0010 |
| Whether the patched vLLM nightly stays up through a multi-hour run near 262,144 tokens; what omp does on a relay drop | RFC-0003 infra test; RFC-0010 soak run |
| Run-to-run variance of task-1 completion time, which decides N | RFC-0009, RFC-0010 |
| Prefill and decode speed at 150k-256k; batched tokens above 1024; async scheduling at 256k | RFC-0006 records; RFC-0009 tests |
| Whether trace replay predicts end-to-end time | RFC-0011 correlation check |
| Whether herdr notes can be turned off per send; whether a multi-line prompt pastes cleanly | RFC-0003 delivery paths |
| What enters omp's context (cached skills, context files, history recaps); whether `--offline` stops spotlight, web search and OTLP | RFC-0002 `skills_loaded`, `context_files_loaded`, `profile_files`; RFC-0005 egress log |
| Container overhead; whether an Incus container can be a herdr `--on` machine | RFC-0005 |
| Whether DSpark is lossless with tool calls at 256k on SM89; whether the SM89 patches change output quality | RFC-0009 |
| Whether Fable and Astra judge fairly while competing | RFC-0020 audit and calibration |
| Which approved transfer route and calibration evidence support use of the owner's M5 Pro? Can GPU power be read there without root in 2.0? | RFC-0024, RFC-0040 |
| Voter recruitment without spam; whether `id.automagik.si` is ready | RFC-0022 |
| API cost of six systems x five runs plus judges | RFC-0028 |
| Whether the inference host stays stable for a whole campaign | RFC-0010 |
| Single-lens claims not re-verified by the synthesis (the GitHub App key readable by the agent; no per-terminal permissions in herdr) | RFC-0005 `sandbox-check` removes the exposure either way |

## Files

- [README.md](README.md): this index
- [errata-design-v0.md](errata-design-v0.md): DESIGN.md errata, each mapped to its RFC
- Full RFCs, 0.1: [0001](0001-versioning-and-comparability.md), [0002](0002-run-record-v1.md),
  [0003](0003-clean-room-run-protocol.md), [0004](0004-task-01-starter-kit-v1.md), [0005](0005-run-sandbox.md),
  [0006](0006-process-and-serving-telemetry.md), [0007](0007-owner-preview.md)
- Full RFCs, 0.2: [0008](0008-app-gate-v1.md), [0009](0009-serving-tuning-protocol.md), [0010](0010-stability-bar.md), [0058](0058-serving-equivalence-and-decode-profile.md), [0059](0059-dspark-at-256k.md), [0060](0060-combined-throughput-and-power.md), [0061](0061-sm89-engines-and-kernels.md)
- Full RFCs, 0.3: [0012](0012-probe-framework.md), [0013](0013-task-01-probes-v1.md), [0014](0014-score-contract-v1.md), [0015](0015-integrity-scan-v1.md)
- Full RFCs, 0.6: [0021](0021-bootstrap-site-and-untrusted-output-serving.md), [0022](0022-arena-protocol-and-backend.md), [0023](0023-arena-rating.md)
- Full RFCs, 0.7: [0024](0024-m5-pro-protocol.md), [0025](0025-app-efficiency-and-performance-layer.md)
- Full RFCs, 0.8: [0026](0026-self-use-protocol.md)
- Full RFCs, 0.9: [0027](0027-repeats-and-uncertainty.md), [0028](0028-roster-and-budget.md), [0029](0029-supply-chain.md), [0030](0030-process-efficiency-ranking.md), [0031](0031-composite-v1.md), [0032](0032-style-control.md)
- Full RFCs, 1.0: [0033](0033-publication-rules.md), [0034](0034-public-site-adoption.md), [0046](0046-viewer-pages-and-result-links.md) (also covers the 0.1 viewer contract); stub [0057](0057-public-viewer-ux-polish.md)
- Full RFCs, 1.x: [0035](0035-hidden-siblings-and-contamination.md), [0036](0036-concurrency-board.md), [0037](0037-harness-rows.md), [0038](0038-third-judging-lab.md), [0049](0049-owner-local-held-out-task-pool.md)
- Full RFCs, 2.0: [0039](0039-task-02-game.md), [0040](0040-m5-pro-gpu-energy.md), [0041](0041-load-ramps-and-stability-loops.md), [0042](0042-multi-task-aggregation.md), [0047](0047-demo-explorer-and-first-working-build.md#20-game-milestone--accepted-2026-11-29) (game milestone), [0056](0056-task-02-score-contract.md)
- Full RFCs, 2.x: [0048](0048-cross-play-matrix.md), [0050](0050-novel-rules-and-generated-variants.md), [0052](0052-self-verification-and-completion-claims.md), [0053](0053-adaptation-to-task-and-tool-changes.md), [0054](0054-learning-across-attempts.md), [0055](0055-fix-operate-and-research-task-families.md)
- Full RFCs, 3.0: [0043](0043-cross-version-progress-index.md), [0044](0044-task-retirement.md), [0045](0045-submission-trust-tiers.md), [0051](0051-expert-time-ladder-and-horizon.md)
- The roadmap tables above list the other RFCs and their current status.
