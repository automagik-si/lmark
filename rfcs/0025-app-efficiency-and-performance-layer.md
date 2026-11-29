# RFC-0025: App efficiency and performance layer

- **Status:** Accepted (2026-11-29)
- **Version:** lmark/0.7 "Reference machine and app efficiency"
- **Prerequisites:** RFC-0024
- **Owner decisions:** Hardware and output efficiency enter the eventual score. The agent's process efficiency has a separate ranking. Decisions 2, 3 and 8 apply to the evidence.

## Summary

For each task-1 viewer, report how long a leaderboard takes to load, how quickly a visible action completes, what the browser spends on that work, and how evenly it presents frames during a scroll. Show each result in its own units. The 0.7 release publishes a separate app layer and keeps the RFC-0014 probe score at `score/0.3`. RFC-0031 owns admission to the composite and its weights.

> "CPU time, transfer, JS heap and interaction latency per flow over CDP; CPU-throttle and data-scale ramps; deterministic metrics measured on a pinned Chromium anywhere." (Synthesis, 0.7.)

## Motivation

AA-3D found “speed does not separate models”. Its median frame time was under 1.3 ms against a 16.7 ms budget. For a viewer, more rows and less CPU time can expose slow rendering that a starter leaderboard hides. Architecture identified the larger hidden fixture set as a ready-made second workload. Product distinguishes “Deterministic metrics are measured on a pinned Chromium anywhere; timing metrics on the reference machine.” The council identifies CPU, transfer and memory as the app's output costs. Frames per joule belongs to the game. [Council, 0.7 and lenses](../docs/council/2026-11-28-v0-council.md) · [Prior art §§1c and 5](../docs/research/2026-11-28-prior-art.md) · [Owner decisions](../DESIGN.md)

## Specification

### Workloads and repeats

Use RFC-0024's static outputs, machine and batch receipt. Verify the RFC-0008 gate and RFC-0015 eligibility first. A failed gate or hard flag skips the layer with the reason. Incomplete eligibility evidence leaves it unverified. Preserve the existing gate, integrity finding and score. A gate pass alone proves only the entry checks. Use the RFC-0012 external CDP controller and the RFC-0013 semantic navigation plan calibrated on the required independent layouts and extra positives. Keep expected IDs, inputs and seed with the verifier.

Measure each combination of two viewport sizes (1440 × 900 and 390 × 844 CSS pixels, scale 1), two fixture sets (starter and larger hidden) and two CDP CPU slowdown factors (1× native and 4×). Record actual run counts and fixture digests. Verify that the second set is larger before claiming a data ramp. Apply the slowdown before navigation to every applicable renderer target, verify coverage and keep display, network and server settings fixed. Compare one factor at a time. Publish each cell separately. A difference between fixture sets describes those two workloads, which also differ in content.

| Flow | Script and measurement window |
|---|---|
| Cold leaderboard | In a new profile navigate to the declared entry. Start at main-document navigation start. End five seconds after the document load event, matching the RFC-0013 transfer window. Require the leaderboard to show a distinguishing label from this set by the end. Record load time to the event and the separate evidence of visible data. |
| Open a run | In a fresh traversal, prepare the working leaderboard. Use its own link for the first eligible task-1 run with video in lexical ID order, as selected for the RFC-0013 pair. Time the activation through presentation of the expected run ID and its score or recorded status. |
| Compare | Prepare the viewer's compare controls for the two RFC-0013 task-1 run IDs. Time the final activation through presentation of both expected identities and their comparison. Save how the calibrated plan reached the action. |
| Scroll the leaderboard | Start at the top of the populated leaderboard in a fresh traversal. The controller targets its scrolling surface and sends a downward gesture of one viewport height over one second. Record input boundaries, actual offsets and the browser's presentation timestamps during the gesture. Verify visible movement where the list overflows. Record a fitting list as such, with frame interval unavailable. |

The action windows start at the final trusted input's browser timestamp. End at the first presented frame verified to contain the required state by the outside observer. Preserve actual frames or timestamped observations linking the state to that frame. Preparation and verification after the frame are outside the timed action. A page-supplied timer or “ready” flag cannot establish a result. Reuse the RFC-0013 limit of 120 seconds per requested action and the RFC-0008 120-second navigation budget for a missing load event. A timeout on a working calibrated driver records an incomplete flow. A driver gap makes it unverified. Neither earns a fast time.

Use the same private pass plan and selected IDs across repeats and replays. Predetermine the cell order from the recorded seed. For each cell and flow, run a block of five consecutive attempts (or the larger N fixed before the batch). Start each attempt with fresh storage and a foreground browser, disable cache, service-worker reuse and extensions, and attach the same observers before preparing the flow. Pin tracing and frame observation overhead for every repeat, including the anchor. A disallowed request invalidates that repeat even if the page handles the denial. Keep all attempted blocks. Repeats measure the same built site and do not count as new agent builds.

### Metrics and trace

| Figure | Definition for one repeat | Where and direction |
|---|---|---|
| Load time (ms) | Main-frame load event minus cold navigation start, on the browser's monotonic clock. Keep the response status and visible-data check. | Reference machine, lower is better. |
| Interaction latency (ms) | Input to first verified presented result for each of open-run and compare. Include navigation and layout if the action caused them. | Reference machine, lower is better. |
| Renderer CPU time (ms) | Sum non-overlapping renderer main-thread task CPU time inside the flow window, using trace thread-time counters and boundary samples. Count each distinct renderer main thread once, including a process swap. Exclude idle time, child slices already covered, workers, browser and GPU processes. Name this coverage on the row. Missing boundary or thread-time coverage leaves the value null. | Reference machine, lower is better. |
| Transfer (bytes) and requests (count) | Use CDP's encoded response-byte deltas received within the window. Include redirects as separate legs, partial transfers at the cutoff, frames, workers and media. Count each same-origin HTTP request leg started within the window once. Carry opening counters for in-flight legs into interaction windows. The cold-load receipt follows RFC-0013's accounting exactly. | Lower is better for the same functioning flow. Pinned Chromium on either host can reproduce deterministic counts. |
| Used JS heap (bytes) | At the end of the window take the CDP used-heap reading for each distinct main-thread JS isolate serving the page's live frames. Deduplicate shared isolates and sum the readings. Record target coverage and take no forced garbage collection. This is an end-of-flow footprint. | Reference machine, lower is better. |
| Frame interval (ms) | For the scroll window, difference successive actual page-frame presentation timestamps from Chromium's compositor trace on the observed display. Report p95 by nearest rank (sorted gaps, position ceiling of 0.95 × gap count), plus the gap count and gesture duration. Fewer than two presentations gives no interval. Missing trace coverage is unverified. | Reference machine, lower is better within the same display mode and workload. |

Use RFC-0012's pinned Chromium driver on both hosts. Label the producing host on every row. A deterministic claim for bytes or requests requires identical values on all repeats, with the same server, headers, routes and request coverage. If they vary, keep the observed distribution as host-specific. Build-host times, CPU, heap and frame intervals are **build-host rehearsal, not reference-machine**. RFC-0006's agent wall time, tokens and inference-card energy belong to the process record. This layer takes no energy samples.

Keep a private, versioned trace bundle for each attempt. Store the CDP event stream as ordered JSON Lines (sequence, session/target, method, parameters and receipt time) and the native Chromium Trace Event JSON with its clock metadata. Index both by length and SHA-256. Retain the monotonic clock mapping, metric extractor revision, trace configuration, target/isolate lifetimes, presentation and action ledger, request boundaries, heap samples, expected and observed outcomes, and any lost events. Include run and seal IDs, static and fixture hashes, role alias, environment and batch IDs, viewport, slowdown, flow, pass seed reference and repeat ordinal. A reader must be able to derive the scalar, unit and missing reason from those files. Keep hidden inputs and raw trace data private. Only exact derivatives cleared under RFC-0018 qualify for publication.

### Stability and display

Report all repeat values, N, median, sample CV and worst-to-best ratio per metric per cell. Borrow RFC-0010's method for lower-is-better values. Divide sample standard deviation (denominator N − 1 for variance) by the arithmetic mean. Divide the largest value by the smallest. A complete block is stable for that metric when **CV ≤ 0.10 and max/min ≤ 1.25**, inclusive before rounding. Five identical positive counts yield CV 0 and ratio 1. For a complete all-zero block of true byte, request or CPU observations, report median 0, CV and ratio undefined, and “constant zero”. A mix of zero and positive counts or times has unbounded max/min and fails stability. A zero load time, interaction time, heap size or presentation interval needs verifier review and stays unverified. An unresolved timing or missing sample is null with a reason. Never replace it with zero.

A row with a failed action, interruption or missing sample retains its individual observations and has no qualifying median. A complete but unstable row shows its median and spread labelled unstable. For example, load times of 90, 95, 100, 105 and 110 ms give a median of 100 ms, a sample CV of about 0.0791 and a ratio of about 1.222. Both limits pass. Compare stable rows only within the same flow and cell. Constant-zero costs may be shown directly in their unit. In 0.7 there are no normalized points or weights for these metrics. RFC-0014 prescribes the inverse ratio for eligible positive lower-is-better inputs in a later score. A zero denominator needs an explicit rule before admission. The RFC-0013 transfer probe keeps its original budget and credit.

## What ships it

- Rehearse on the build host with a known-good viewer, the null submission and the required navigation controls. Confirm flow identities, viewport and slowdown application, working-set size and coverage on both fixture builds. Demonstrate that a broken interaction, denied request and dropped trace cannot produce a qualifying row.
- With RFC-0024's owner authorization, approved anchor batch and disposable-container provenance, measure one gated viewer across the matrix on the reference machine. Archive every repeat. Recompute one row of each metric from its trace, including a transfer cutoff, a heap shared by multiple frames where applicable, and a p95. Reproduce an unstable or incomplete control verdict. A jailed rehearsal and its derivatives stay private and unofficial.
- Replay stored outputs under a second labelled browser or OS configuration using the procedure below. Keep both receipts and show a missing-output reason. Publish the 0.7 comparability note with eligible evidence under the existing release gates. Verify that the `score/0.3` snapshot still resolves.

## Comparability note

"A browser or OS update means re-measuring the stored outputs." Under RFC-0024, verify the archived public and hidden static bytes for each cohort member, calibrate the same anchor on the new environment, then repeat all cells with the same fixtures, inputs, N and observer policy. Link the new trace and layer receipts to their predecessors. Preserve old rows. List unavailable members and failed cells explicitly. Compare only rows from the same environment, fixture, flow, viewport, throttle and measurement revision. The 0.7 layer leaves `score/0.3` in force until RFC-0031.

## Dissent

No lens disagreed with this scope.

## Open questions

Will the larger set force scrolling on every control? Does 4× slowdown reveal timing differences with stable repeats? Can the pinned browser relate a presented frame to the observed result across document changes? Record coverage and spread on the controls before admitting any affected metric.

## References

- [Architecture, delivery, product and synthesis](../docs/council/2026-11-28-v0-council.md) · [AA-3D and 3DMark prior art](../docs/research/2026-11-28-prior-art.md)
- [Fixture swap](0004-task-01-starter-kit-v1.md) · [Process telemetry](0006-process-and-serving-telemetry.md) · [Stability method](0010-stability-bar.md) · [Task-1 probes](0013-task-01-probes-v1.md)
- [Score contract](0014-score-contract-v1.md) · [Reference machine and capture](0024-m5-pro-protocol.md) · [Composite](0031-composite-v1.md)

## Clarifications at acceptance (2026-11-29)

Accepted by the lmark Lead under the owner's delegation (owner veto stands).

- **Score.** 0.7 publishes app-efficiency figures as their own layer; `score/0.3` stays until RFC-0031. Rehearsals on
  the build host are labelled not reference-machine and never enter a reference figure.
