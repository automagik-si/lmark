# RFC-0018: Publication privacy scrub

- **Status:** Accepted (2026-11-29)
- **Version:** lmark/0.4 "Record and privacy"
- **Prerequisites:** RFC-0002
- **Decisions:** [2 (official runs), 3 (brand clearance), 8 (public host aliases)](README.md#decisions-2026-11-28)

## Summary

Build a separate public candidate from private evidence. Release only the exact candidate bytes that passed the privacy scan and the container and brand checks.

## Motivation

“Fails closed (privacy-scan.sh exits 0 on findings; this must not); scans for home paths, host names, LAN and tailnet addresses, terminal ids, the git identity, the private company name and secret-shaped strings; uses omp anonymize.” Security found a literal private build-host name in the result's build field. Architecture observed that running under the owner's account and loading host skills could expose private context through replays. A public result can leak the same text through a filename, a frame or an HTML export. [Council synthesis, security, architecture and delivery](../docs/council/2026-11-28-v0-council.md)

## Specification

### Stage a derivative

1. Check the private source record and its manifest. For a 0.4 record check the RFC-0016 seal. Record isolation, both official flags and evidence of RFC-0005 sandbox and red-team checks for the image and launch line. Run the scrub for bubblewrap too. Only **container-official** records can enter the release queue. Keep **jailed, unofficial** and legacy bare-host runs private, including rescored results.
2. Stage an explicit inventory per run. Include result JSON, public methodology and reports, session replay, captions, thumbnails, video, timed stills, time-lapse and any source or explorer files offered for download. Check links and all served dependencies against the declared release inventory or approved public destinations. Raw relay bodies, full session logs, hidden-set data, private ledgers, private keys and the alias map stay in the private store. Use RFC-0015's redacted finding and verdict for eligible runs. Keep failures visible in the result even when media must be withheld.
3. Generate public host fields with stable role aliases such as `build-01` and `inference-01`. Preserve reproducible hardware, software and toolchain detail. Keep the actual mapping and private match dictionary off all public paths. Check free text, embedded metadata and filenames after substitution. Apply decision 3 to source **and** rendered output: full brand copy is local-only, paid builds and external judging use the pinned cleared subset, and a comparative cohort uses one subset. Require clearance for the intended external use of the actual assets shown.
4. For each main or child session included, run pinned `omp anonymize` on a private copy. It redacts turn contents, retains metadata and replaces paths and literals with consistent mock tokens. Scan the anonymized data, then run `omp --export` on that data. Scan the final HTML, embedded JSON, attributes, URLs, attachments and assets again. Record versions and input/output digests privately. An anonymizer error, missing child or failed export cannot produce a clean replay. RFC-0007's private owner export is a separate artifact.

### Scan the bytes that would leave

Inspect paths and contents of every staged item with a pinned policy and private dictionary. Decode formats according to content, including escaped text, JSON strings, HTML entities, URL escapes, embedded data and archive members. Check original and decoded forms. Reject escaping links, duplicate paths, unknown encodings or uninspectable payloads. If a traversal or decoding limit is hit, return a scanner error. Inspect metadata, including image text chunks, video tags and source maps. Build these policy cases into the controls.

| Match class | Test |
|---|---|
| Private paths and infrastructure | Match home-directory forms and private workspace prefixes, configured short and qualified host names, LAN/private, loopback, link-local and tailnet IP literals, including IPv6, URLs and ports. Check terminal and pane IDs alone and in commands or links. |
| Personal and company identity | Match the private git author, committer, emails and co-author forms. Match the private company name everywhere. Its sole exception is the one exact owner-approved line on the privacy page, bound to that page and line content. A run artifact has no exception. |
| Credentials | Match secret variable assignments, authorization and cookie values, known provider-token formats, private-key blocks and secret-shaped high-entropy strings. Allow digest fields only in their validated schema position and format. Keep rule versions and calibrated positive and negative fixtures. |
| Media or clearance violation | Match unapproved brand material or hidden fixtures, private text or identifying imagery. Require the media evidence below. An unsupported media path blocks that candidate. |

**Media clearance.** Text scanning cannot clear pixels. There is no OCR tool on the build host today. All screenshots, video, thumbnails and time-lapses stay private until a media clearance path exists. For v1, add a pinned Tesseract binary and language-data digest to the offline verifier. Decode the actual candidate with pinned ffmpeg. Inspect every still and every decoded frame at native size, including slates, and scan the OCR output with the same rules. Identical decoded pixels may share one inspection by hash. Compare decoded frame counts and timestamps with the media index. Require silent video with no extra streams. Check container metadata too. A reviewer examines every distinct frame for unread text, identifying images and brand clearance, and records a decision tied to its digest. Any unreadable or unresolved region blocks clearance. A clean transcript, filename or sparse frame sample gives no clearance. Retain frame receipts privately.

### Exit and release contract

| Exit | Meaning | Publication |
|---|---|---|
| 0 | Every included item was completely checked and cleared under the pinned policy. | Eligible only after the separate container, brand and owner release gates. |
| 1 | One or more findings, including policy or clearance violations, with complete scanner operation. | Block. |
| 2 | Scanner or dependency error, incomplete coverage, unreadable or unsupported input, or changed bytes. Error takes precedence if there are also findings. | Block. |

Every other exit, signal or missing receipt also blocks publication. Keep a private report with rule, artifact digest, location and safe reason. Avoid echoing matched private values. Bind the receipt to the source seal when present, sorted relative path/size/SHA-256 inventory, scanner and policy versions, media and clearance receipts. Recheck the inventory at handoff and release only those bytes. A changed byte invalidates the receipt. To publish a text-only candidate, explicitly omit the uncleared media, remove every link and embedded copy, give a withholding reason and rescan the whole revised inventory. Keep the private signed record intact. No scan initiates an upload.

## What ships it

Seed each match class into synthetic JSON, a filename, an anonymized session metadata field, encoded HTML and image metadata. All must block. Exercise a pixel-only leak in a still and a single video frame, plus a missing OCR binary, decoder failure, incomplete scan, changed file after scan, rejected brand and missing report. Verify exits 0, 1 and 2 and the publisher's handling of an unexpected exit. Check a clean, aliased, cleared text-only candidate from a container-official control through a local release rehearsal. A clean jailed control and a legacy control must still be refused. With OCR absent, demonstrate the media block. Clearing actual media requires the full media test above. Archive the private receipts. RFC-0005 containers are required for 0.4.

## Comparability note

0.4 keeps `score/0.3` and every 0.3 probe unchanged. The scrub determines which evidence may leave. Preserve every run's original numbers, failure, eligibility and version when deriving public records.

## Dissent

**Security** placed the scrub after the judge and arena: “Spec 0.6, RFC-006 Publication privacy scrub.” The synthesis moved it to 0.4, before publication.

## Open questions

Can the pinned OCR and frame review clear small, low-contrast labels in the capture controls? Keep media withheld until the controls demonstrate coverage. The owner supplies the exact privacy-page line and asset clearances.

## References

- [Council synthesis and lenses](../docs/council/2026-11-28-v0-council.md) · [Arca decisions](README.md#decisions-2026-11-28)
- [Brand and hidden fixtures](0004-task-01-starter-kit-v1.md) · [Sandbox eligibility](0005-run-sandbox.md) · [Owner preview](0007-owner-preview.md) · [Integrity disclosure](0015-integrity-scan-v1.md) · [Capture](0017-capture-v1.md)

## Clarifications at acceptance (2026-11-29)

Accepted by the lmark Lead under the owner's delegation (owner veto stands).

- **Frame reviewer.** The reviewer of each distinct frame is a person or a model running locally on the build host or
  the private verifier. Uncleared media or text is never sent to an external service for review: that is an outward
  act. The cost of per-distinct-frame review is measured in the ship rehearsal; reducing it (for example sampling)
  needs an RFC change, never a silent shortcut.
- **OCR dependency.** Tesseract and its language data are added as pinned user-level files under the verifier root.
  If that needs a system package or root, it is a host change and waits for the owner.
- **Media clearance built (W44, 2026-11-29).** Pinned user-level Tesseract 5.5.2 (English data) and FFmpeg/FFprobe
  7.1.1 under the verifier root, every file checked against a manifest before and after each decode; `lmark scrub`
  decodes PNG and silent single-stream H.264 MP4 at native size, OCRs each distinct frame, reconciles the capture's
  `media-index/1` and keeps private receipts; every distinct frame needs an approved `media-review/1` decision. All
  synthetic controls block, including a pixel-only still and a single-frame clip. Measured coverage answers the open
  question in part: OCR read 15/24 PNG and 11/24 H.264 test labels and missed 6-7 px text and near-white text, so the
  per-frame reviewer stays mandatory. Real media stays withheld until a reviewer is appointed, the capture emits its
  media index (RFC-0017) and the container and owner release gates pass.
