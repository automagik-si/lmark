# RFC-0024: M5 Pro protocol

- **Status:** Accepted (2026-11-29)
- **Version:** lmark/0.7 "Reference machine and app efficiency"
- **Prerequisites:** RFC-0012, RFC-0014
- **Owner decisions:** DESIGN.md stage 5 and the 2026-11-28 decisions on hardware and output efficiency. Index decisions 2, 3 and 8 govern isolation, clearance and hardware-role aliases.

## Summary

The owner's own MacBook M5 Pro is the reference machine. Use begins with his typed word. Until then, the build host can rehearse the entire procedure under the label **build-host rehearsal, not reference-machine**. A reference batch measures previously built task-1 sites and captures the public-fixture traversal.

> "A dedicated low-privilege macOS user; pinned macOS and Chrome for Testing; mains power; low-power mode off; idle thermals; an anchor rerun before each batch, with the batch rejected if the anchor drifts; >=5 repeats under a CV limit. lmark serves only the static output there; the agent's install and serve commands never run on that machine." (Synthesis, 0.7.)

## Motivation

A laptop the owner uses daily can change between two batches. Delivery identified power source, background apps, thermal state and ProMotion refresh as sources of timing variation. Architecture asked for rejection when the anchor drifts “more than X%”. A frozen site measured before the candidates can reveal a change even when the version strings match. 3DMark likewise qualifies results against the configuration used to obtain them. [Council, architecture, delivery and security](../docs/council/2026-11-28-v0-council.md) · [Prior art §2, validation and same-hardware results](../docs/research/2026-11-28-prior-art.md)

## Specification

### Owner access and machine record

Book a window the owner releases for this purpose. His typed approval must precede **any** use, including reading hardware details, copying a file, installing a browser or running a measurement. Record the scope privately, including how bundles and evidence may be carried. Use local operator control by default. Remote control requires his express approval of that route. Use an existing dedicated standard account with no administrative rights, personal files, keychain access, sync, extensions or saved credentials. If creating the account or establishing the required isolation needs a privileged or system change, leave setup pending for the owner. Use no root and change no system settings without his separate word. A mismatch in a power or display setting postpones the batch.

Privately record the hardware model, chip and core configuration, memory, active display, refresh mode/rate (including adaptive refresh), macOS version **and build**, native browser build and binary digest, launch flags, browser sandbox, profile-template digest, locale, viewport/scale, driver and trusted server versions. Pin the task's Chrome for Testing version using the matching macOS binary. Record mains and low-power status, thermal state, other active work and the check times. Use the stable alias `reference-01` with the reproducible configuration in cleared evidence. Keep the mapping and device identifiers private.

### What crosses onto the machine

1. After the build timer ends, verify the sealed submission, gate receipt for both fixture sets at both widths, and integrity eligibility. An official cohort requires the RFC-0005 disposable-container provider and the separate RFC-0012 verifier. Runs built in bubblewrap and all results derived from them stay **jailed, unofficial** and private, on either machine.
2. On the verifier, export the public and hidden static sites separately from the RFC-0008 offline builds. Bind each to the run, seal, gate, fixture digest and declared entry. Inventory every served relative path, length, media type and SHA-256, including route fallbacks and headers actually needed by the viewer. Verify the static replay against the calibrated navigation controls and gate observations. A viewer requiring a contestant process to serve a route has no reference result for that path. Keep the original gate verdict. Never execute contestant install, build, serve or test commands or run an agent on the Mac.
3. Deliver only the verified regular static files and trusted, pinned measurement tools through the approved route. Reject escaping paths, links, devices and files outside the manifest. Keep source archives, personal directories, verifier answers and the hidden seed out of the served tree. Verify hashes again on arrival. The lmark-owned read-only static server exposes only the selected site's origin to its browser. Use a sandboxed Chromium with a fresh profile and a private CDP pipe. Enforce and check a browser network boundary allowing only that origin, including workers, redirects and sockets. Check with a denied-request control before admitting sites. If that boundary cannot be verified unprivileged, the batch is unavailable.
4. Return hash-indexed evidence to the private verifier. Hidden builds, pixels and raw traces stay private. Clear the disposable browser profile and staged copies after verified handoff. RFC-0018's fail-closed scrub and brand clearance apply to the exact bytes of any outward derivative. The owner's word for local measurement grants only that use.

### Calibrate and run a batch

Before viewing results, record the batch ID, ordered artifact list, fixed number of consecutive repeats (five by default, minimum five), fixture and flow plan, environment pins and capture policy. Keep the machine on mains, low-power mode off, with no competing user workload. Before starting, require five consecutive one-minute samples of nominal thermal state and at least 90% aggregate CPU idle time in each minute. Read the system counters as the standard user and store each interval and idle fraction. Log thermal and power evidence across the batch and the observed refresh mode. Owner activity, loss of observation, a thermal warning, sleep, a power/configuration change or an interruption closes the batch. Retain the attempts and reason. Resume only in a new approved window or the time left in the current one, with a fresh calibration.

Use RFC-0014's frozen `anchor/1` static output. Its role here is to detect machine drift. The calibration medians never rescale a score. Use its private `anchor/0` counterpart only for a jailed rehearsal. Define the calibration case as RFC-0025's public, desktop, unthrottled cold leaderboard load. Warm the browser binary and static server with one complete disposable traversal of that case. Discard that profile. For each new environment, establish the baseline from the first complete stable block of anchor repeats, saving all attempts and the median load time and renderer CPU time. Both medians must be positive. Freeze those bytes, pins, receipts and medians before measuring candidates.

Before **each** candidate batch, including the first, warm up in the same way and rerun that anchor block from clean profiles. Both metrics must pass RFC-0025's sample CV and max/min limits. For each metric compute the absolute difference between the new and frozen median, divided by the frozen median. Accept at **≤10%** on both, using unrounded values. A baseline of 200 ms admits 220 ms and rejects 221 ms. Reject the whole batch on drift, instability, missing evidence or a changed anchor. Keep the rejection and never reset a baseline to absorb a failing check. A planned change of environment opens a new series. A candidate's own variable performance is marked on its row under RFC-0025.

### Capture and record

Use RFC-0017's public-fixture capture plan, formats and fixed-time stills on the reference machine. Record machine alias, pass ID, submission and static digests, fixture, plan, actual inputs and frame timestamps. A measured-pass video requires the read-only observer on that same pass, with its overhead fixed across comparable measurements. A separately scheduled demo or replay gets its own ID. The explorer uses the archived public site. Build-time snapshots, first-working bounds and session export remain tied to the original build clock and evidence. No hidden traversal supplies public media. [Capture v1](0017-capture-v1.md) · [Demo, explorer and first working build](0047-demo-explorer-and-first-working-build.md)

Write a new checksummed batch index linked to the original seal. Include environment and isolation, authorization scope reference, anchor block and baseline, all attempt IDs, interruptions, layer and capture receipts. Earlier build-host captures retain their recorded origin. The 0.7 handoff moves capture and measurement after the build and adds nothing to the agent's wall time.

## What ships it

1. **Obtain the owner's typed word before anyone uses his Mac**, including for inventory or setup. The build-host rehearsal, using a simulated machine record and real host label, can be completed before this step. It supplies no reference timings.
2. Verify the disposable-container provenance and separate verifier, approved transfer route, account isolation and static-only serving. Demonstrate a rejected file digest and denied egress. Preserve an idle/thermal record, a frozen anchor baseline, a passing batch and a rejected drift case (a labelled controlled receipt suffices for the rejection).
3. On the authorized Mac, replay a gated container artifact, reproduce the anchor decision from its raw values and open the public capture at a recorded input. Verify returned hashes, private hidden evidence and the RFC-0018 publication rehearsal. Link the batch and the release comparability note. These are future ship receipts.

## Comparability note

"A browser or OS update means re-measuring the stored outputs." Start a new environment ID and freeze a new baseline on the same anchor bytes. Inventory every old cohort member. Verify both archived static manifests, serve the same bytes under the recorded routes and rerun the same inputs, repeats and capture policy on the new pins. Link old and new indices by run and artifact digest. A missing or damaged output, unavailable owner window or failed calibration leaves that member pending or non-comparable, with its reason. Compare only members measured under the same configuration. Keep the original record, capture and score snapshot addressable. Hardware, display mode, driver, flow or observer changes also split timing series. Build-host rehearsals cannot fill reference rows.

## Dissent

- **security** on agents: "Do not run agents on the owner's Mac (answers DESIGN open question 4)." Agents on the Mac stay outside the roadmap (synthesis, Conflict resolution 9).
- **dissent** placed the reference machine at 0.4, "app efficiency without energy".

## Open questions

Which owner-approved window, account and transport can support an isolated session? Can the laptop meet the proposed drift and repeat limits across normal use? Record failures during calibration. The council's consensus is "GPU power on the M5 Pro stays off the critical path until the game task (2.0)." Delivery notes that `powermetrics` needs sudo. Energy sampling belongs to RFC-0040.

## References

- [Owner decisions and stage 5](../DESIGN.md) · [Index decisions](README.md#decisions-2026-11-28) · [Council synthesis and lenses](../docs/council/2026-11-28-v0-council.md)
- [Run clock](0003-clean-room-run-protocol.md) · [Container provider](0005-run-sandbox.md) · [Gate and driver](0008-app-gate-v1.md) · [Verifier](0012-probe-framework.md) · [Frozen anchor](0014-score-contract-v1.md)
- [Privacy and clearance](0018-publication-privacy-scrub.md) · [App measurements](0025-app-efficiency-and-performance-layer.md) · [2.0 GPU energy](0040-m5-pro-gpu-energy.md)

## Clarifications at acceptance (2026-11-29)

Accepted by the lmark Lead under the owner's delegation (owner veto stands).

- **Owner's Mac.** Every use of `reference-01` (transport, account, installing the pinned browser, any measurement
  window) waits for the owner's word, scoped to what he approves. Hidden-set static outputs go to the Mac only in a
  private folder he approves, are listed in each measurement receipt, and are moved aside after the batch.
- **Pilot values.** The idle rule, the 10% drift tolerance and the 4x CPU stress point are pilot values, revised only
  by an RFC change after the first calibration.
