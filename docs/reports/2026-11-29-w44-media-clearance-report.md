# W44 RFC-0018 media clearance

Implemented on `feat/media-clearance` in `1856c9d`, following the provisioning changes at `be9f4af`, `e7d7034` and `fcf976d`. The synthetic controls proved that the verifier catches a fictional identity present only in the pixels of a still or one video frame. Real media remains withheld pending local review and the existing release gates. The worker launch arguments show GPT-6.2 Sol, high reasoning effort and fast tier.

## Provisioned verifier tools

The lead-authorized Herdr job installed 137 exact conda-forge archives as user-level files under `~/.local/share/lmark/verifier/tools/ocr`. All downloads and installation ran under `nice -n 15`. The script verified each archive's SHA-256 before the offline micromamba import. Micromamba reported that local file URLs lacked package checksum metadata. The script's independent archive checks remained active. The installed environment is about 964 MiB. The host FFmpeg and FFprobe were already present. I pinned the decoder and OCR together so the verifier can check their executables, associated shared libraries and trained data using one manifest.

| Pin | SHA-256 |
| --- | --- |
| Package lock, `tools/media-ocr-linux-64.lock` | `f624d912abb4be7264f7e4cab69226befbefaa852054ff49f246245666c6ddb4` |
| Installed `tools/ocr/manifest.json` | `4e449a04f318f295c505b8f920f44ee3bae30f67c2790536e445fad8990d9b2b` |
| Tesseract 5.5.2 package, `h1f36d38_0` | `67125e3aa53a069c1cd5b17ff2b9cb66019b8bc8615a45c456dbd9093721ebd6` |
| FFmpeg and FFprobe 7.1.1 package, `gpl_hbbdf940_911` | `fdbec8d65b252c08a73ee418eb5b0a4d05579556b432d715adde7f783562e9b4` |
| Installed Tesseract | `2fe995d8a8628abc3f416bf815edae66922a03ad5a37c90f7bbaae46cdddb4a8` |
| Installed English trained data | `7d4322bd2a7749724879683fc3912cb542f19906c83bcc1a52132556427170b2` |
| Installed FFmpeg | `0a1d6517a497e2c94b1acb17771f51ff6359b9cfed858a491601fc3c2ffce36f` |
| Installed FFprobe | `3e4d408731a561d2e8d50a2bb52c36b6009958ac10210986b7beae3e882f9f5f` |

The manifest pins the SHA-256 of all 6,353 regular files and the target text of 541 symlinks. Symlinks must resolve inside the same pinned environment. The verifier walks the tree before inspecting each media item and checks it again after a complete decode. Extra files, changed digests, missing files and unsafe modes fail closed. The first control exposed group-writable modes on conda payloads. The provisioning script now removes those write bits, and the Herdr control job applied the same restriction to the installed bundle. The manifest digest was unchanged because file content and link targets were unchanged.

## Clearance and handoff

- A private `scrub-plan/1` pins the installed manifest with `media_tools_sha256`. Each `kind: "media"` entry supplies the `media_index` digest. The accepted profiles are opaque 8-bit PNG stills and self-contained, silent H.264/yuv420p MP4 with exactly one video stream. Unsupported formats and embedded media copies block clearance.
- The capture producer supplies a canonical `media-index/1` object under `media/indexes/<hex>`. It records `artifact_sha256`, `seal_sha256` for a sealed source, `width`, `height` and ordered integer `pts`. Video also records `time_base` as a fraction. A PNG uses `pts: [0]` and omits `time_base`. The index must originate with the capture. The verifier reads it and does not regenerate it from the candidate under test.
- Scrub decodes the bytes it scanned at their native dimensions. For video, FFprobe reconciles the single stream, packet coverage, dimensions and indexed frame timestamps. FFmpeg independently verifies each decoded frame and timestamp. PNG chunks, MP4 and stream tags, and supported AVC supplemental text receive the existing scrub rules. Unsupported metadata or incomplete decoding returns 2.
- Exact decoded pixels, including geometry, determine which frames can share inspection. For each distinct frame, English Tesseract runs at native size with PSM 11. The existing scrub rules inspect its output. The private scan receipt in `media/scans/<hex>` records the index and tool pins, decode completion, ordered frame digests and timestamps, review PNG digests and OCR-output digests. The native PNGs live under `media/frames/<hex>`. Scrub reports avoid printing OCR text or matches.
- The initial `media-review/1` ledger under `media/reviews/<hex>` points to `scan_sha256` and has a `decisions` map keyed by pixel digest. Every entry starts `pending`. A local reviewer eventually provides a new canonical ledger with a `reviewer` and one decision per distinct frame. Every entry must be `approved` for text readability, identity and brand. Pending, rejected, unreadable and unresolved decisions block. An incomplete or changed ledger is a scanner error. Pin the new ledger with the input's `media_review` field and rerun scrub in an empty stage.
- The scrub report binds the index, tools, frame scan and review to the staged inventory and source seal. Handoff checks the exact staged bytes, receipts, review and archived images. Local release still requires the existing container, integrity and rendered brand evidence. The separate owner release gate remains in force.

## Ship controls

All runs used fictional names and synthetic data. The final private archive is `~/.local/share/lmark/verifier/media/w44-controls.rPnikE`. Its `controls.log` SHA-256 is `cadbe06a089160b00dca70a6610ff0efba8d6d9cafd8d3f67f0c654ec7d93df4`. It contains the scan outcomes, per-distinct-frame receipts and calibration results.

| Control | Observed result |
| --- | --- |
| Four rule classes in JSON, filename, anonymized session metadata and entity-encoded HTML | All 16 blocked at exit 1 with the seeded match class. Real OMP 19.2.1 also exported a clean synthetic main and child replay at exit 0 and blocked all four seeded metadata classes at exit 1. |
| Four rule classes in PNG text metadata | All four blocked with the seeded class plus incomplete media coverage in the standalone scanner. With the pinned media path, the fictional PNG metadata control exited 1 and identified the text chunk. The MP4 metadata control exited 1 and identified the container tag. |
| Pixel-only still and single-frame clip | Both exited 1 with an OCR identity finding. The still had one frame. The silent clip had three frames and two distinct images. Only frame 2 carried the label. |
| Missing or modified OCR tool, corrupt PNG, mismatched PTS, missing indexed frame and audio track | Each exited 2. |
| Review and handoff | A complete scan without a reviewer exited 1 and recorded pending decisions. Rejected, unreadable and unresolved test decisions blocked. A fictional approval of a clean still exercised exit 0 and handoff 0. That jailed candidate exited 1 at the release check. A missing review image or changed staged bytes returned 2 at handoff. |
| Text-only local release rehearsal | The synthetic container-official control passed with injected sealed evidence and valid attestations. Jailed and bare-host controls exited 1. Rejected and unbound brand evidence blocked. A missing receipt and a receipt with unexpected exit 77 both returned 2. |

## Small, low-contrast labels

A 640 × 360 native frame displayed one two-word fictional label in DejaVu Sans on white. Each size and foreground color was tested in PNG and silent H.264/yuv420p at CRF 18. Recognition required both words in order. In the table, each cell shows PNG followed by H.264.

| Font size | Black | `#d0d0d0` | `#f7f7f7` | `#fdfdfd` |
| --- | --- | --- | --- | --- |
| 32 px | yes / yes | yes / yes | yes / yes | yes / yes |
| 18 px | yes / yes | yes / yes | yes / yes | yes / no |
| 12 px | yes / yes | yes / yes | yes / no | yes / no |
| 9 px | yes / yes | yes / yes | yes / no | no / no |
| 7 px | no / no | no / no | no / no | no / no |
| 6 px | no / no | no / no | no / no | no / no |

OCR recovered 15 of 24 PNG labels and 11 of 24 H.264 labels. Native decode, PNG conversion and OCR took a median 165 ms for PNG and 151 ms for H.264 under the control workload. Faint and small labels can escape OCR, including some that PNG preserves and H.264 loses. The test covers one font and controlled backgrounds. The reviewer requirement applies to every distinct frame. No person or local model has been appointed, and human review time remains unmeasured.

The capture producer still needs to emit the media index for an actual sealed capture. Review of actual native frames, measured review cost, asset and rendered brand clearance, and the container-official and owner release gates are still required before publication. This run used no real capture, browser job or `lmark gate` job.

## Repository gates

Go 1.26.9 with `GOTOOLCHAIN=local`, `GOPROXY=off` and `GOSUMDB=off`. `gofmt -l .` printed no paths. `CGO_ENABLED=0 go build -o bin/ ./cmd/...`, `git diff --check`, `go vet ./...`, and `go test -count=1 ./...` all exited 0 under `nice -n 15`. The real pinned OMP controls were enabled in the full suite. The separate Herdr control run enabled the pinned media tools, archived receipts, and exited 0. The repository gate log is at `bin/w44-local/go-final.log` with SHA-256 `e0e7b029c63cf206893f791781725f3033eb713664f86e279d3d86216930977b`.
