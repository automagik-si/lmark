# RFC-0039: Task-02 game spec and gate

- **Status:** Accepted (2026-11-29)
- **Version:** lmark/2.0 "Game task" (MAJOR)
- **Prerequisites:** RFC-0012, RFC-0017, RFC-0024
- **Owner decision (2026-11-28):** “The model plays its own game (for an app: uses it).” Decisions 2 and 8 govern official containers and hardware-role aliases. [Design](../DESIGN.md) · [Decision register](README.md#decisions-2026-11-28)

## Summary

Build *Dusk Regatta*, an original sailing game with a direct WebGPU renderer, procedural sea and weather, six buoys and a harbour finish. A verifier watches the scene render, measures a seeded camera pass and gives a fresh session of the builder's system one race through the step interface.

## Motivation

“Task-02 game spec and gate with benchmark and step modes.” DESIGN.md calls for “an original realistic browser game with its own WebGPU engine, procedural assets, a deterministic benchmark mode and a step mode for agent play”, after task 1 runs. The “first frame within 60 s, keep rendering, stay non-blank ... for 60 s” rule belongs to a scene. A static viewer can work perfectly while nothing on screen moves. Delivery also names “RFC-033 the agent play protocol”. [Council, synthesis item h and 2.0](../docs/council/2026-11-28-v0-council.md) · [Design, Tasks](../DESIGN.md#tasks)

AA-3D checked that a scene rendered before admitting it to voting. Its software-rendered scenes left little useful spread in frame time. In the owner's manual three-system trial of Dusk Regatta, two systems reported repeatable captures and successful step play. The orchestrator seat checked their simulation tests. It had no independent GPU replay of those claims. The third system was still investigating blank frames when the notes ended. The trial motivates separate checks for a running simulation, visible water and real GPU work. Its worktrees, prompts and clocks differed from an official run. [Prior art §§1c, 2 and 3](../docs/research/2026-11-28-prior-art.md) · [W32 source brief](../(worker brief, not published))

## Specification

### Prompt and task version

The following block proposes the complete first user message. Freeze its UTF-8 bytes, LF line endings and single final LF when the lead accepts the task. Copy those bytes to the task's canonical `PROMPT.md` at kit assembly. Record their SHA-256 and the final task manifest in the acceptance record. The draft base has SHA-256 `d9805eeaab8b40f12e1bfb8687fc85784fe05cfd6c53f8fb06a818a53421fbf1`. [Owner's draft](../tasks/01-viewer/tools/src/tasks/02-game.prompt.md)

```text
Build Dusk Regatta, an original, realistic sailing game that runs in the browser.

Work autonomously until the game is complete, correct and polished. Nobody will answer questions. There is no build time limit. The starter contains the environment card, interface contract and public example inputs.

The player sails a small boat across open sea at dusk. The sun is low and warm on the horizon. A storm is coming in from one side. Clouds build and darken, the wind rises and turns, waves grow, rain starts, and lightning comes near the end. Sail through six buoys in order and reach the harbour before the storm peaks. Show light on the water, foam, spray, haze at the horizon, and a hull and sails that react to wind and waves.

Design your own game, names, art and course. Do not recreate an existing game or copy its names, art or levels. Draw with WebGPU directly. Write your own engine and any maths helpers. Engine and rendering libraries such as three.js, Babylon.js, PlayCanvas, PixiJS, regl, OGL and twgl are prohibited, including bundled copies. Generate the sea, sky, clouds, hull, sails, buoys, harbour, rain and sound in code. Do not download models, textures or audio.

Provide keyboard and pointer controls and show them in the game. Handle resize and device pixel ratio changes. With no user input, show a WebGPU scene within 60 seconds of navigation and keep it rendering, non-blank and free of errors for the next 60 seconds.

Follow the starter's interfaces.md. In ?bench=1&seed=<n>, take the fixed camera route without player input. Run for 96 seconds across eight 12-second load levels from calm sea to peak storm, increasing sea resolution, cloud detail and rain. Accept a verifier-supplied seed and route. Reproduce the same scene at the same simulation tick. Export frame stamps, frame intervals and per-stage GPU timings with availability flags. The verifier takes screenshots at route checkpoints.

In ?step=1&seed=<n>, pause the game clock. Support reset, observation and window.lmark.step(frames, input) for rudder and sheet. Advance the simulation by the requested fixed ticks. Return the boat and wind state, the next target, time left and terminal result. A player must be able to finish using text observations alone.

Write lmark.json at the workspace root with this form:
{ "install": "...", "build": "...", "test": "...", "serve": "...", "port": 0, "entry": "/" }
Node 22 is available. Use port 0 to read the port from PORT, or declare the fixed port your command listens on. During verification only install may use the network, and only for the npm registry. Include the npm lockfile for your dependencies. A dependency-free game may use an empty install step that exits successfully. Build, test and serve offline. Make the built game replayable as static files and document the static output directory in README.md.

Declare one test command that exercises boat physics, wind, the storm timeline and determinism. Explain in README.md how to run the game and how it is built. The runner collects the workspace, including untracked files. A Git commit is optional.

The verifier checks the game and its controls independently. A fresh session of the system that built it will try to win through step mode. Build-host timings are labelled observations. The reference protocol measures frame times on real hardware. Stability over repeated ramps and frames per joule depend on their own measurement protocols. Blind review uses the code and measured-pass video. People can compare cleared entries. The demo and explorer are unscored.
```

Proposed prompt SHA-256: `82b5dca7e5f1ce9a48d0c0fe6cd5b89d739ef0fceed6216852df0fdeef3dbfbe`. The prompt changes and reasons are recorded in the [W32 report](../docs/reports/2026-11-29-w32-rfc-0039-0047-report.md). A later change to the delivered message, interface contract, public route or environment opens a new task version.

### Starter and launch

Prepare one new repository per run with its own object store and refs. The runner verifies the staged starter bytes before delivery. Shared worktrees, alternates, sibling folders, earlier sessions and browser caches stay outside the agent's mounts. Record the exact launch line per harness, argv, delivery path, effective goal mode, skills, plugins, MCP servers, browser flags and profile/tool pins with the RFC-0002 record. Goal mode is an output-changing harness setting. A mode switch needs its own system row and timing series. Verify the first user message against the frozen bytes. A wrapper such as a request to read a file fails that check. Only RFC-0003's clock supplies build time. Omp remains the harness until the owner opens the list and a candidate meets RFC-0037.

| Material | Contents and custody |
|---|---|
| Public starter | `interfaces.md` gives the modes, units, input ranges, return fields and route schema below. Supply the default camera route, one example seed and a short action trace. Supply an environment card with build GPU/adapter, backend, timestamp-query support, pinned Node 22 and Chromium builds, and a tested browser launch line. Identify the reference GPU's separate role. The agent supplies all game code, tests and assets. |
| Manifest | Follow RFC-0004 §9. Record task ID `02-game`, prompt and starter tree hashes, byte count, runtime and image pins. Derive `task_version` from the canonical prompt hash, starter tree hash and environment. Store the verifier bundle's digest separately. |
| Private verifier | Keep authoritative hidden seeds, camera routes, action traces, checks and expected answers only under the verifier's gitignored `tasks/02-game/hidden/` folder, off the official build host and outside every agent mount. Add and verify the task-specific ignore rule when assembling the kit, before generating material. Register a rotation and equal-coverage case plan before a cohort. Give the running game only the selected inputs after the build. Keep the full pool, expected results and private observations off the served tree. A retry uses its recorded draw. Rotating verifier inputs changes the bundle pin. RFC-0035 sibling prompts that change delivered bytes have their own task version. |

### Rendered-scene gate

After RFC-0003's timer stops, verify the sealed workspace digest. Use RFC-0008's locked install (or verified empty graph), offline copy, serve/startup check, same-origin HTTP 200, external network and console observers, and attribution rules. Apply the game ban to the lock graph, source and delivered bundle, including vendored engine/rendering code and imported art or audio. Check provenance against the declared sources and generated asset code. A suspected match needs verified file evidence before it can fail the gate. Record the task-2 verdict as `game-gate/1`.

1. Preflight a known-good WebGPU control on the pinned browser, adapter and observer. In fresh storage at 1440 × 900 and 390 × 844, scale 1, open the ordinary entry. Time from navigation start. Require the first presented, non-blank WebGPU scene frame within 60 seconds. Capture browser GPU/canvas presentation evidence and pixels from the visible game surface. Exclude page chrome, instructions and HUD overlays from the pixel check.
2. Observe from that first frame for a further 60 seconds. Use browser presentation timestamps and lossless scene images. On every observed frame, at least 1% of scene pixels must lie outside the modal four-bit RGB bucket (RFC-0008's pixel rule). In every successive one-second window require a fresh scene presentation and a changed scene image. Compare against the preceding sample, including the first frame as baseline. Retain the time series, image digests, scene bounds and failing frames. A coloured menu, a moving HUD over a clear canvas, a frozen last frame or a late blank interval fails. Calibrate scene isolation and change detection before applying them to submissions.
3. Require zero console errors, uncaught exceptions, uncaptured WebGPU errors, crashes and disallowed network attempts from navigation through the last frame. Save the per-check receipt, boundary times, browser/GPU identity and evidence hashes. A healthy observer measuring an absent feature gives a failure. A failed control, lost observer or unsupported verifier leaves the affected check unverified. Missing GPU timestamps alone do not fail rendering.

A measured system gate failure earns run-level zero and counts in the failure rate. Only an eligible passing run continues to probes and self-play. Preserve missing evidence, skipped dependents and infrastructure retries with reasons under RFC-0008 and RFC-0014.

### Benchmark contract

In benchmark mode, `bench` below means `window.lmark.bench`. Use a uint32 seed. A new navigation to `?bench=1&seed=<n>` resets all simulation, camera, weather, procedural randomness and counters and runs the public route. The trusted driver can restart with `window.lmark.bench.reset(seed, route)` before collecting a pass. This discards any previous samples and starts tick zero. Disable player input. Both public and private routes use an ordered list of keyframes with a tick, heading relative to the boat in degrees, elevation in degrees and distance in hull lengths. Include ticks 0 and 5760, interpolate angles by their shortest arc and distance linearly, and aim at the boat. The boat follows the game's seeded benchmark trajectory. Freeze route data, viewport, DPR, browser, backend and adapter for repeats.

Each keyframe is an object with numeric `tick`, `headingDeg`, `elevationDeg` and `distanceHullLengths`. Ticks strictly increase. The public route and each hidden route span the same eight load levels.

Use 60 simulation ticks per second. Drive the 96-second pass from a monotonic clock. Simulate every elapsed tick even if a slow renderer presents fewer frames. Levels 1–8 occupy successive half-open 12-second intervals. Finish at tick 5760 in level 8. Export one row per rendered frame through `bench.samples()` with frame ID, monotonic milliseconds since reset, interval from the preceding frame (null for the first), tick, level, camera pose and named GPU stages in milliseconds. Record the stage inventory and resolve queries against their issuing frame ID. Each stage has an availability flag and either a finite nonnegative duration or null and a reason. A supported timestamp-query adapter must exercise its queries. CPU elapsed time cannot fill a GPU field. Finish draining pending queries before sealing the table. Missing observer evidence and unsupported hardware have separate reasons.

The controller records browser-presented frame times independently. Join observed frames to the sample ledger in order on a calibrated clock mapping and record unmatched rows. For each checkpoint at 6, 18, 30, 42, 54, 66, 78 and 90 seconds, take the last presented frame at or before that offset within its level. Record target time/tick, actual time/tick, pose, level, frame ID and PNG digest, or a gap. For determinism, a separate diagnostic `bench.seek(tick)` pauses playback, renders the requested tick on the same route after reset and returns tick, level, camera pose and simulation state. Compare simulation state, camera and scene captures at identical ticks on the pinned stack. Retain any calibrated pixel tolerance in the probe bundle. Frame counts, wall times and GPU durations are observations and can vary between repeats. RFC-0041 owns comparative ramp and stability rules. RFC-0040 owns energy.

### Step contract and self-play

A navigation to `?step=1&seed=<n>` or `window.lmark.reset(seed)` starts one race at tick zero. Freeze elapsed simulation time between actions. `window.lmark.observe()` reads without advancing. `window.lmark.step(frames, input)` holds `rudder` in [−1,1] (positive turns right) and `sheet` in [0,1] (loose to tight) for an integer 1–600 ticks of 1/60 second each. Reject invalid inputs without changing state. Stop on the first terminal tick. Further valid steps return that result unchanged until reset.

Return a JSON observation after each call. Include tick, local planar position in metres, heading clockwise from north in degrees, speed in metres per second, wind direction of travel and speed in the same units, next buoy number (1–6, then harbour), target position and radius in metres, seconds remaining and result (`running`, `won` or `lost`). East and north are the positive coordinate axes. Supply the seeded ordered target centres and radii at reset so text-only players and the checker can follow the course. At each tick, check the segment from the previous boat position to the new one for entry into the next target disc. Count only the next target. Entering the harbour after buoy six and before expiry wins. If the clock expires on the harbour-entry tick, the race is lost. The same seed and input trace must reproduce the observations, target transitions and terminal tick exactly on the pinned runtime.

For a gated, integrity-eligible build, start a fresh session in a separate RFC-0005 disposable container. Match the build's model, harness, effort, tier and serving pins. Use fresh storage and profile, with only the RFC-0026 restricted model and output routes. The controller selects a hidden seed, resets the game once and gives the model the goal and controls. Expose observe and step only through a pinned browser or step tool. Allow a screenshot on the same tool only for image-capable systems. Record the available modality as text or text and image. Keep resets, source, shell, arbitrary JS/CDP, file reads, other agents, build history and the answer key outside the player's tool surface. Verify actual tools, routes and serving identity. Use RFC-0026's exclusivity and provider clearance rules.

Give the player one race. Count assistant generations and controller monotonic seconds from goal delivery through terminal observation, final answer, failure or cap. Pilot caps are 40 turns and 600 wall seconds. Keep the action ledger and replay it independently, one simulation tick at a time, checking positions against target discs in sequence, time left and terminal tick. Check that matched batches of ticks give the same result. Award raw success 1 only for a verified win. Record 0 for a measured loss, early stop or cap, with buoys reached, turns, time and modality. A failed verifier or evidence gap leaves credit null. Against a positive frozen same-task self-play anchor, apply RFC-0026's bounded mapping and 50-point epsilon floor for measured zero. Without the anchor leave normalized points pending. A failed gate or confirmed hard integrity flag retains run-level zero. Cross-play is a later RFC-0048 pilot.

### Probes and measurement roles

After the gate, run a versioned RFC-0012 controller outside contestant processes. Bind the sealed archive, gate, environment, calibrated controls, private bundle, seed and resolved case plan to its report. Freeze cases, tolerances and expected observations before the cohort. Give each probe below equal weight in the proposed raw probe measure. Each receives the fraction of its planned cases that pass. A missing required observation due to verifier failure leaves the measure pending. Keep per-case expected and actual values, pass/fail/unverified/skipped, reason and evidence digest.

| Probe | What the verifier observes |
|---|---|
| Engine and assets | Inspect source, lock and built modules for direct WebGPU pipelines, authored shaders and generation of each named asset and sound. Trace a presented scene to submitted GPU work. Bind evidence to files and frames. |
| Rendering and controls | On both viewports, exercise keyboard and pointer, change viewport and DPR, observe steering and sail response, readable controls and continuing scene frames. Check the boat, ordered buoys, harbour and storm progression on the seeded course. |
| Benchmark route | Replay public and hidden seed/route pairs from clean state. Match poses to the supplied keyframes, sample levels and checkpoints, and compare fixed-tick captures on repeats. Change route or seed separately and verify the corresponding pose or scene changes. |
| Timings | Reconcile frame IDs and intervals with the external presentation ledger. Check the eight levels, declared stages, feature support, query evidence, units and missing-value rules. Retain raw values and observer overhead. |
| Steps and race | Replay, batch and split hidden rudder/sheet traces. Check no idle advance, input effect, ordered targets, illegal skips, timeout, terminal freeze and reset. Exercise a winning and a losing trajectory on the working control. |
| Submitted tests | Run the declared test command offline on a clean copy. Verify executed assertions for boat physics, wind, storm timeline and determinism against the test sources and runner output, following RFC-0013's no-op test control. |

Calibrate each probe against the empty submission, a known-good game and targeted broken controls. Predeclare the target and any unavoidable collateral failures from the mutation. The working game and two additional clean-room positives with different layouts must pass any navigation or scene-location adapter under RFC-0012's independence rule. An uncalibrated adapter cannot charge a game with failure. Use RFC-0012’s private pass seed, case permutation, calibration receipts and linked retries. A second verifier must reproduce the case plan and decisions without trusting the game's tests, state claims or clock.

Label build-host WebGPU observations **build-host rehearsal, not reference-machine**, with stable hardware-role alias, adapter, driver, browser and flags. For reference measurements use only the verified static output and trusted observer under RFC-0024, after the owner's typed word for the account, transfer and window. Follow its isolation, anchor, drift checks, repeat count and interruption rules. Agents never run on the owner's Mac. Install, build, test and contestant serve commands run elsewhere. A missing authorized batch leaves reference values pending. Jailed builds, play sessions, captures and all derived results stay private and **jailed, unofficial**.

## What ships it

1. Freeze and independently verify prompt, starter, environment and task hashes, launch receipt and hidden-material isolation. Stage the public kit in two fresh repositories and demonstrate byte-identical delivery and disjoint Git stores.
2. From a sealed disposable-container build, retain a passing gate and a calibration matrix. Include empty, late-first-frame, blank, frozen, HUD-only, banned-renderer, offline violation, no-op-test and lost-observer controls. Show correct attribution and both failure-rate denominators under RFC-0008.
3. Reproduce public and private benchmark routes, fixed-tick states, stills and step traces on the calibrated controls. Exercise available and unavailable GPU-stage timing, bad seed/reset, ignored route and false terminal result. Recompute the probe report and same-system play result from retained evidence. Demonstrate a verified win, a measured floor and a verifier fault.
4. Link an owner-authorized RFC-0024 static reference batch and RFC-0047 measured-pass capture to their pass and artifact IDs. Keep the build-host observations labelled separately. Register the release comparability note. Ship evidence requires RFC-0005 disposable containers. The owner's manual trial and jailed rehearsals supply no official results.

## Comparability note

2.0 is “MAJOR: the multi-task composite is not comparable with 1.x; per-task scores stay comparable.” RFC-0042 owns the two-task formula and weights. Task 1 keeps its frozen 1.x series. Compare game results only within matching task, gate, probe, play, anchor and environment revisions. A protocol change needs new observations or rescoring of eligible archived evidence, with a missing reason where that is impossible. Keep each old snapshot addressable. [Version policy](0001-versioning-and-comparability.md)

## Dissent

**Architecture** wanted “RFC-0030 agents on the Mac for GPU tasks”. **Security** said “Do not run agents on the owner's Mac.” The synthesis keeps them out of the roadmap “until security's objection is answered” (conflict resolution 9). Product's RFC-0100 proposed the own-engine, procedural, two-mode game. Delivery split the game spec (RFC-030) and agent play protocol (RFC-033). Dissent placed the WebGPU game, frames per joule and ramps in 2.0. [Council lenses and resolution](../docs/council/2026-11-28-v0-council.md)

## Open questions

Will the scene-pixel and one-second progress checks accept independently built dusk and storm scenes while catching a frozen sea under a moving HUD? Can the external observer align the frame and GPU query ledgers on each pinned backend? Do the play caps allow text-only and image-capable systems to finish a calibrated race? Resolve these with controls before freezing a comparative bundle. The lead reviews the proposed prompt and interface as one task version. Reference measurements await the owner's scoped authorization.

## References

- [Owner decisions, rendered-scene gate and tasks](../DESIGN.md) · [Council synthesis and conflict resolution 9](../docs/council/2026-11-28-v0-council.md) · [Prior art, AA-3D, 3DMark and ARC-AGI-3](../docs/research/2026-11-28-prior-art.md)
- [Launch](0003-clean-room-run-protocol.md) · [Starter and manifest](0004-task-01-starter-kit-v1.md) · [Sandbox](0005-run-sandbox.md) · [App gate](0008-app-gate-v1.md) · [Admitted harness rows](0037-harness-rows.md)
- [Probe framework](0012-probe-framework.md) · [Task-1 probe pattern](0013-task-01-probes-v1.md) · [Capture](0017-capture-v1.md) · [Reference measurements](0024-m5-pro-protocol.md) · [Self-use](0026-self-use-protocol.md) · [Hidden siblings](0035-hidden-siblings-and-contamination.md)
- [GPU energy](0040-m5-pro-gpu-energy.md) · [Load and stability](0041-load-ramps-and-stability-loops.md) · [Multi-task aggregation](0042-multi-task-aggregation.md) · [Demo, explorer and first working build](0047-demo-explorer-and-first-working-build.md)


## Clarifications at acceptance (2026-11-29)

Accepted by the lmark Lead under the owner's delegation (owner veto stands).

- **Prompt.** The proposed message (SHA-256 `82b5dca7...`) is built on the owner's own draft. It is frozen for
  the task-2 kit, and the owner may revise it before the first comparative task-2 run; a revision then is a new task
  version with no runs to void. His original draft file stays as it is.
- **Hidden material.** The task-2 kit adds its own gitignore rule for `tasks/02-game/hidden/` before any private
  material is created, and keeps it outside every jail mount.
- **Owner gates.** Reference timings on the owner's Mac (RFC-0024), any non-omp harness (RFC-0037) and paid play
  each wait for his word. Agents never run on his Mac.
- **Pilot values.** The 60-second watch, 40 turns and 600 s of play, and the six equal probe weights are pilot values.
