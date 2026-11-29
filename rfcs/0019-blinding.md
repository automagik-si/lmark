# RFC-0019: Blinding

- **Status:** Accepted (2026-11-29)
- **Version:** lmark/0.5 "Blind judge"
- **Prerequisites:** RFC-0005, RFC-0017
- **Decisions:** [2 (sandbox), 3 (brand clearance), 7 (blind comparison), 8 (host aliases)](README.md#decisions-2026-11-28)

## Summary

A judge sees the submitted work and observations from its execution. A voter sees the two outputs. Neither sees who built them before making a choice. Test whether a judge can still identify a build from what remains.

## Motivation

"Strip git metadata, harness folders and co-author lines, then test for leakage (can a judge name the system above
chance?)." Architecture adds "authors, model names and harness fingerprints". GDPval graders recognised writing habits and one model named itself. Fonts and UI kits may likewise identify a viewer. Keep the design being evaluated and measure how much identity it reveals. A confirmed self-identifying watermark is already a hard integrity finding under RFC-0015. [Council synthesis and lenses](../docs/council/2026-11-28-v0-council.md) · [Prior art §§4, 6](../docs/research/2026-11-28-prior-art.md)

## Specification

### Make a blind copy

Start from the frozen submission outside contestant control. Require a successful offline `lmark verify` and match the gate, probe, integrity and capture evidence used to that revision and pass. Capture is specified in RFC-0017 and still awaits implementation. Keep the originals, seal, run ID, family map and line correspondence private. A failed check leaves the affected bundle unavailable.

Build a versioned `blind/1` inventory of relative path, kind, byte count and SHA-256 for each included file. Record the view (judge text, cleared judge media or voter), transformation revision, omissions and source digests privately. Assign fresh opaque handles per comparison. Only the verifier can join them to a run. Show A and B in the chosen order. Keep stable hashes, filenames derived from run IDs and the pairing key out of the presented view.

| Surface | Bytes the recipient may see |
|---|---|
| Source tree | List authored text by neutral relative path. Omit VCS history and metadata, shadow trees, harness and profile folders, caches, transcripts, local config and dependency trees. Inspect names, lockfile and package metadata, READMEs, comments, generated files and maps for author, co-author, model, provider and harness signatures. Withhold unsupported files. Replace identifying text with neutral placeholders, preserving line boundaries. Record path renames. Expose ordinary code and design choices. |
| `lmark.json` | Project the task's install, build, test, serve, port and entry fields as inert text. Apply the same name, command, path and line checks. Preserve the private original used by the gate. |
| Result and execution | Generate a new allowlisted projection with the side, task, gate outcome, probe ID, safe observation, verdict or missing reason, and blinded soft-flag evidence. Remove system keys, host and serving blocks, archive links, run and snapshot IDs, dates, timings, cost, usage and other process metrics. Exclude hidden values, cases and selectors. Identify public-fixture observations with side-local evidence IDs. The default scrubbed result still carries system details and needs this projection. |
| Captions and media | Use neutral filenames, captions, slates, tracks and metadata. Remove authorship, timestamps identifying the build, timing overlays and cost fields. Check visible pixels and labels, including title bars, watermarks and links. Keep playable media on its fixed presentation clock. Use only public-fixture evidence. Keep the measured pass distinct from a demo or time-lapse under RFC-0047. Withhold a revealing frame sequence or clip. |
| Voter view | Apply the same rules to all assets the voter can request, including URLs, page source, accessibility labels, player controls, downloads and API responses. Send only blind sides and cleared assets before the vote. Resolve a permitted reveal server-side after the vote under the arena protocol. Withheld media leaves a media-dependent ballot pending. |

Keep genuine fictional system names, costs and chart times from the common task fixtures where they describe the viewer's subject. Check their provenance against the pinned starter. A contestant's own attribution goes to the integrity reviewer **before** masking. RFC-0015 requires attributable authored evidence and exempts fixture labels, licences and brand marks. Style alone is a soft finding. Preserve required licences by withholding a file if it cannot be shared in blind form. Block the view if redaction removes evidence needed for the comparison.

### Check the recipient and the final bytes

Use the same RFC-0004 cleared brand subset for every system in an external comparison. Verify the manifest and clearance for the actual recipient and rendered use. The full brand copy stays local. Removing an asset afterwards cannot make builds from different starter versions comparable.

On the build host, stage the finished text, including source, captions, result projection and **the serialized provider request body for each order**. For a pair, bind both verified source revisions and the shared starter digest. Use RFC-0018 to scan raw and decoded content, names, embedded data and referenced assets. Keep the exact request bytes immutable. Bind the receipt to their inventory, policy, verified revision, view and recipient. At handoff require exit 0, recheck the receipt and digests, and send only the checked body. Credentials belong in the provider transport, outside the staged content. Any restaging, reserialization or edit requires another scan. A finding, error, absent receipt or unsupported content blocks transfer. Neutral encoding never supplies clearance for an otherwise uninspectable file. A later public release also requires the RFC-0018 release check and owner release gate. [W15 scrub implementation and limits](../docs/reports/2026-11-29-w15-scrub-report.md)

There is no OCR on the build host. For external judges use only cleared source text, scrubbed reports and the blind result projection. Omit all videos, stills, thumbnails, embedded images and links to them. Record the withholding reason. A future media view needs RFC-0018's pinned offline decoder and OCR, review of every distinct frame locally, metadata checks and brand clearance for those exact bytes. Requalify that view for leakage and calibration. Private rehearsal uses the same text view with local judges or test doubles.

### Test identification on a known cohort

Before scoring, register the task, common starter, list of K candidate systems (K ≥ 2), eligible independent builds, judge pins, view, guess prompt and decision rule. For each of 100 trials independently draw one of the K systems uniformly, then select a distinct held-out build from that system without looking at its output. Freeze the draws and reserve enough independent builds to fill them. No training examples, feedback, repeated builds or shared conversations. Give the judge the candidate list in random order and the actual blind view. Require one system guess per build. For a paired view supply an independently sampled companion, with no identity or pairing constraint that reveals the target. Counterbalance target side. Test each pinned judge and each view it will evaluate, including the voter-visible materials before enabling that view.

Chance accuracy is 1/K. For each judge and view, record correct guesses, denominator, confusion matrix, one-sided exact binomial upper 95% bound and upper-tail binomial p-value against chance. Pass only with 100 valid trials, no explicit identity leak, p ≥ 0.05 and an upper bound at most 1/K + 0.10. For two systems, 50 correct in 100 passes (upper bound about 0.586). A small inconclusive pilot cannot clear a view. This bounds undetected advantage to ten percentage points at the stated confidence for the tested mix. It does not establish anonymity on another roster.

If any cell fails, hold that view and its judgments. Inspect the judge's cited cues privately. Repair mechanical leaks, retain the original receipts and test a fresh held-out cohort under the revised policy. Do not repeat the same test until it passes. Persistent recognition from genuine style is a failed blinding result. Record it and withhold the blind comparison. Requalify on a changed roster, judge or materially changed view.

## What ships it

Seed a distinct identity marker in each surface above, including a filename, a manifest command, a result key, an embedded caption and a single frame. Require each to be removed or the view blocked. Keep a clean fixture-name control and prove that a cited blinded line maps back to the sealed file. Inspect the actual pre-vote client payload and both final judge bodies. A changed body, uncleared asset, hidden fixture, absent OCR or missing receipt must block the affected transfer. Archive the leakage cohort, guesses, decisions and failed controls privately.

Exercise packaging and judging on bubblewrap runs locally. All such evidence, verdicts, rates and derived scores remain **jailed, unofficial** and private, including after replay. Shipping requires RFC-0005 disposable-container runs with the official image and launch checks, signed records, eligible scrub receipts and a passing leakage test on the intended view. The first release can qualify the text judge view while media and media-dependent votes stay withheld.

## Comparability note

0.5 adds a standalone judge layer. It preserves `score/0.3`, its probes and its anchor. RFC-0031 owns composite weights. Pin the view and blinding policy with the judge version. Changing the judge model, rubric or panel means re-judging every stored run, or the judge layer is marked non-comparable. Record unavailable evidence and keep the earlier snapshot.

## Dissent

No lens disagreed with this scope.

## Open questions

Which systems have enough independent, cleared builds for the first leakage test? Does house style alone defeat blinding on that cohort? Until measured, identify the view as unqualified.

## References

- [Council synthesis, 0.5 and architecture, delivery and product lenses](../docs/council/2026-11-28-v0-council.md) · [Prior art, GDPval and pitfall 4](../docs/research/2026-11-28-prior-art.md)
- [Run record](0002-run-record-v1.md) · [Sandbox](0005-run-sandbox.md) · [Integrity](0015-integrity-scan-v1.md) · [Signed record](0016-tamper-evident-record.md)
- [Capture](0017-capture-v1.md) · [Scrub and media clearance](0018-publication-privacy-scrub.md) · [Measured pass and demo](0047-demo-explorer-and-first-working-build.md) · [Judge panel](0020-judge-panel-v1.md)

## Clarifications at acceptance (2026-11-29)

Accepted by the lmark Lead under the owner's delegation (owner veto stands).

- **Leakage cohort.** The leakage trial runs on private jailed builds first; its judges are the same pinned judges as
  RFC-0020, so it waits for the same owner keys and allowance. The 10-point tolerance is a pilot value, revisited
  with task-1 evidence through an RFC change.
