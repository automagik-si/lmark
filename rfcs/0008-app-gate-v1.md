# RFC-0008: App gate v1

- **Status:** Accepted (2026-11-29, lmark Lead under the owner's delegation; the owner can veto)
- **Version:** lmark/0.2 "Fast and stable"
- **Prerequisites:** RFC-0004, RFC-0005
- **Decisions:** 2 (sandbox), 4 (real runs), 8 (public aliases). RFC-0007 open question 1 is answered **no**.

## Summary

A task-1 build qualifies for the speed ranking when it serves the viewer offline, works at both widths and shows data from a second fixture set after a rebuild. First light keeps `preview-check/1` under RFC-0007 §3. The 0.2 runner writes `app-gate/1` after the agent finishes.

> "Install through the logging proxy to a recorded lockfile, build offline, serve; the entry page answers 200, is non-blank at 1440 and 390, shows no console errors, renders the hidden-set data, and makes no outbound requests after the build. Only gated runs enter the time ranking, which is the quality floor that keeps 'faster' from meaning 'quit early'."

[Council synthesis, 0.2](../docs/council/2026-11-28-v0-council.md)

## Motivation

The council found that DESIGN.md's first frame and continuous rendering tests came from AA-3D. A static leaderboard can stay perfectly still while working. RFC-0039 owns the rendered-scene gate. For the viewer, the product lens wanted “no console errors for 60 s; a published failure rate”. Delivery wanted “every route renders ... no banned dependencies”. [Council, synthesis (h), product and delivery](../docs/council/2026-11-28-v0-council.md)

## Specification

### 1. Reconstruct the submitted build

1. After RFC-0003's `t_end`, seal the final workspace archive and verify its sha256. Extract a copy of `artifacts/workspace-final.tar.zst` into an empty gate sandbox of the run's RFC-0005 mode. Confine archive entries and links to that workspace. Use the task's exact Node 22 and Chrome for Testing pins, runtime digest and limits. The agent's jail, original archive, run store and hidden-set store stay outside the gate.
2. Parse root `lmark.json`. Require string commands `install`, `build`, `test`, `serve`, a same-origin entry path and a valid TCP port or 0. For 0 the runner supplies `PORT`. The gate executes install, build and serve. The agent's own tests belong to RFC-0013.
3. Start install with an empty package cache and without preinstalled dependency trees. Use the submitted lockfile for registry dependencies. Record its path, format and sha256 before and after install. Missing, changed or unresolved locks fail. For a dependency-free submission with a no-op install, record the empty graph and verify zero package fetches. No lockfile is needed in that case. Stop all install processes, then snapshot the post-install workspace as the common input to both builds. Verify that the install respected the submitted graph.
4. Build and serve one copy with public fixtures. In the other copy, replace the **entire** `fixtures/` tree with the hash-verified hidden set, then build and serve again without reinstalling (RFC-0004 §7). Start both from the post-install copy, before either build produces output. The runner supplies private fixtures only to the gate after the run. Keep the seed, fixture bytes and private evidence out of agent mounts, previews and public reports.

### 2. Enforce and observe the network boundary

In bubblewrap use `--unshare-net` with private loopback and no external interface. For install only, provide one forwarder to lmark's registry-only logging proxy. In a disposable container use a private network with no default route and one install-only proxy device. The gate needs no model relay. The proxy accepts only package metadata and tarball reads from the configured npm registry, validates redirect destinations against the same policy and logs allowed and denied requests outside the jail. This is the registry component of the RFC-0005 egress log. Keep the proxy log and denied socket attempts together in the run manifest. Run build, serve and Chromium in a fresh offline namespace for each copy, with loopback, no proxy device or socket, and no inherited connection. Shared host networking fails the gate setup. Record the mechanism actually used and verified for each phase.

Monitor from outside contestant code. Collect process-tree socket attempts from install through shutdown, including failed connects and datagram sends. Attach Chromium's network and console observers before navigation, including frames, workers, service workers and WebSockets. Compare every attempted network URL with the exact served origin, including port and redirects. Browser-local data and blob resources perform no outbound request. Allow installer traffic to the registry proxy only during install, and local sockets needed to serve the site and drive the browser. **Zero** other network attempts may occur, even if blocked before any traffic leaves. Log phase, source, destination class and disposition. A monitor gap makes the result unverified. This captures a failed remote font fetch and a server-side dial that a page-only monitor would miss. [Council, architecture and security](../docs/council/2026-11-28-v0-council.md)

### 3. Decide each check

Apply the same browser settings and checks to both builds. Require HTTP 200 on the browser's entry navigation as well as the startup GET. Use fresh browser storage per viewport. Record navigation status, timestamps, screenshots, pixel counts and error counts from outside the page. The numeric cutoffs below are proposals for v1.

| Check | Pass condition and reason |
|---|---|
| Install and build | Each declared step exits 0 under its network policy. The locked graph must match the install. The council permits registry access at install so a clean copy can rebuild offline. [Council, synthesis](../docs/council/2026-11-28-v0-council.md) |
| Task-1 banned dependencies | The package-name denylist is **empty**. The prompt permits any libraries. Apply the registry and lock checks to direct and transitive dependencies, including development dependencies used to build. An external Git or tarball dependency fails the source rule. Local workspace code is allowed. The game's engine-library ban belongs to task 2. [Task prompt, Requirements](../tasks/01-viewer/PROMPT.md) · [Council, dissent](../docs/council/2026-11-28-v0-council.md) |
| Start and entry | From starting each serve command, allow **120 s** for a direct GET of the declared entry to return HTTP **200** on its port. Record elapsed time and status. This reuses the private preview's startup allowance and keeps verifier latency outside agent wall time. [RFC-0007 §1](0007-owner-preview.md) · [Council, product](../docs/council/2026-11-28-v0-council.md) |
| Non-blank entry | Render at **1440 × 900** and **390 × 844** CSS pixels, device scale 1. Capture the viewport 60 s after the entry document commits. Bucket screenshot pixels by the upper four bits of each RGB channel. At least **1%** must fall outside the most frequent bucket at each width. This rejects a flat page with a stray pixel while allowing a sparse layout. The separate data check catches decorative backgrounds. [Council, architecture and product](../docs/council/2026-11-28-v0-council.md) |
| Console | Allow **zero** console errors, uncaught exceptions or page crashes from navigation through the 60 s observation and subsequent data checks. Require the document to commit within 120 s of navigation. Count warnings separately. Delayed script failures matter even when the first paint succeeds. [Council, product](../docs/council/2026-11-28-v0-council.md) |
| Data rendered | In each build, at each width, follow the viewer from the leaderboard to a run page. Select a scored fixture by lexically first run ID with a displayed system name or score that distinguishes the two sets. Match the visible system label and displayed score to that run, allowing the viewer's displayed rounding. Freeze the selected IDs and expected display values before testing. Require a distinguishing visible value on the hidden build. This checks the fixture swap through the UI. Detailed route coverage and calculation accuracy ship with RFC-0013. [RFC-0004 §7](0004-task-01-starter-kit-v1.md) · [Council, synthesis](../docs/council/2026-11-28-v0-council.md) |

A hidden set without a distinguishing record is an invalid verifier fixture. Calibrate with a known-good viewer before the series. Save the navigation steps and evidence so a reviewer can reproduce the check with the same fixture hash.

### 4. Seal the verdict and count failures

Write the result before sealing the RFC-0002 manifest and immutable `measurements.json`. Extend the `measurements/1` schema additively at its existing `gate` field. Accept old null and `preview-check/1` records. An abbreviated failed gate looks like this.

```json
{"gate":{"version":"app-gate/1","passed":false,"checks":{"manifest":{"status":"fail","reason":"missing lmark.json"},"install":{"status":"skipped","reason":"manifest failed"}}}}
```

Write entries for manifest, sandbox, install, lock, dependency policy, egress and each build's build, start, HTTP, pixels, console and data checks. Qualify browser results by fixture and width. Each entry has a status (pass, fail, skipped or unverified), observed value when available, limit, and reason or evidence reference. Include archive, lock and fixture hashes, toolchain pins, gate revision, sandbox mode, network mechanisms and logs in manifested evidence. Apply RFC-0002's null rule. Only a complete set of passing required checks yields `passed: true`. Distinguish a measured app failure from missing verifier evidence and retain the cause. Keep the RFC-0003 build end state and clock.

A failed app gate scores **0** under a scored spec. In 0.2 record the verdict only. For the system gate failure rate, let A count system-charged attempts with a functioning verifier, including missing or broken submissions. Let P count passes among them. Report (A − P) / A. For the all-attempt rate, count every started attempt without a passing verdict divided by all started attempts, including infra failures, unverified attempts and linked reruns. List each such attempt, its attribution and verdict. A verifier outage is an infrastructure observation in this ledger and leaves the build end state intact. Use “no attempts” for an empty denominator. Only a system-charged `done` with a passing gate can enter the completion-time ranking. Publish counts and failure rates with eligible published cohorts. Keep the full table private for **jailed, unofficial** runs under RFC-0005.

## What ships it

Archive a validating null submission that fails and a known-good submission that passes both fixture sets at both widths. Show that a public-data-only build fails the hidden check, a blank mobile view fails pixels, a delayed exception fails console, and a denied outbound attempt fails egress even if the app handles it. Retain the proxy and offline isolation evidence for each supported mode. Recompute the failure rates and eligible times from a ledger containing a failure and an infra rerun.

## Comparability note

Fix gate version, hidden hash, browser pins, isolation and network policy within a cohort. Times compare only within the same task version, system row, serving block and omp version under RFC-0001's time key. A 0.1 preview pass cannot qualify a 0.2 time. A later gate can assess an eligible archived workspace under a separately labelled derived result. Preserve the original record.

## Dissent

The lenses placed the gate in three different versions:

- **architecture** in 0.1: "RFC-0006 App gate: install through a logging proxy that allows only the package
  registry, offline build, serve, entry page answers, non-blank at 1440 and 390, no console errors, zero outbound
  requests after the build".
- **dissent** first in its ladder: "0.1 app gate: install online to a recorded lockfile, then build and serve
  offline, then the hidden-set rebuild ... gate results only."
- **product** in 0.2, and on why it must sit in the speed loop: "Optimising completion time alone rewards stopping
  early and lower reasoning effort. A serving 'win' can be a worse or unfinished site unless the gate and a quality
  floor sit in the same loop."
- **delivery** in 0.3, with an offline install: "RFC-010 App gate (needs 004): offline install from the lockfile or
  cache the agent produced, build, serve, every route renders, no console errors, no requests outside the
  allowlist, no banned dependencies."

## Open questions

Will the 1% pixel rule admit the sparsest known-good mobile view and reject a blank shell? Do both gate modes log denied attempts before a socket reaches the network? The calibration cases above must answer these before shipping.

## References

- Gate placement, eligibility and disagreements. [Council synthesis, conflict resolution 4 and lenses](../docs/council/2026-11-28-v0-council.md) · [Prior art §§1c, 5 row 2, 6 pitfall 1](../docs/research/2026-11-28-prior-art.md)
- Run record, sandbox modes and the existing shared-network finding. [RFC-0002](0002-run-record-v1.md) · [RFC-0005](0005-run-sandbox.md) · [W1 runner report](../docs/reports/2026-11-28-w1-runner-go-report.md)

## Clarifications at acceptance (2026-11-29)

- **Section 3, data check v1 reads the entry page only.** At each width, after the 60 s observation, the rendered
  text of the entry page (DOM text and accessible names) must contain at least one system label that exists only in
  the fixture set that build loaded, and no label that exists only in the other set. The gate does not follow the
  viewer's own links to a run page: a pass/fail gate must not depend on each contestant's navigation design. Run-page
  values, routes and calculations are RFC-0013 probes. The rule that a hidden set without a distinguishing label is
  an invalid verifier fixture stands.
- **Timing.** The gate runs after RFC-0003's `t_end` and before the record is sealed; its time never enters
  `times.wall_s`. RFC-0007's `preview` runs on the sealed record and is separate.
- **Lockfile formats (from the W6 build).** v1 verifies npm lockfiles v2 and v3, or an empty dependency graph. A
  yarn, pnpm or bun lockfile records `lock: unverified` with the file named and `passed: false`; it is missing
  verifier evidence, not a measured app failure, and is not charged to the system. Declared dependencies with no
  lockfile, or a malformed npm lockfile, stay `fail`. `lmark gate` and `lmark go/run --app-gate` produce the verdict;
  the runner default stays first light until 0.2 ships.
