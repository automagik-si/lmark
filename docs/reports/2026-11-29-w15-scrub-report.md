# W15 publication privacy scrub

Implemented RFC-0018 staging, scanning, private receipts and local release checks on `feat/scrub-go`. All five recorded null runs cleared the text-only scan and handoff. The release check refused all five because they were jailed. The signed-record adapter passed synthetic verification controls. The live signed-record rehearsal follows the W14 merge.

Worker launch settings observed on the assigned pane were GPT-6.2 Sol, high reasoning effort and fast service tier.

## Operation and design

- `lmark scrub <run-id|run-dir> --stage <empty-dir> [--verifier-root DIR] [--plan NAME]` creates a private candidate and prints its receipt digest. The default inventory contains a result projection and a media withholding note. Separate stages permit retries without overwriting prior candidates. The source record stays intact.
- The verifier root and stage use mode `0700`. The runtime writes local facts as a private `0600` object. Operators can supply `scrub/aliases.json` for stable role aliases and `scrub/dictionary.json` for additional private infrastructure, identity and restricted terms. The result projects away private preview and launcher locations while retaining measurements, hardware, tool versions, eligibility flags and gate outcomes.
- A `scrub-plan/1` plan in `scrub/plans` declares relative destinations, input kinds, source names and exact SHA-256 digests. Inputs come from `scrub/inputs`. The plan can request a replay, declare approved HTTPS destinations, pin the external-use brand subset, and reference private brand, container and RFC-0015 integrity receipts. Exact private run artifacts such as raw sessions and relay spools are rejected as candidate inputs. The public integrity projection retains the verdict, rule IDs, safe reasons and a recorded hard flag's score override.
- Replay requires pinned OMP 19.2.1. The scrubber copies inventoried transcripts into isolated private scratch space, runs anonymization, checks that all main and child sessions returned, scans each anonymized transcript, then exports and scans each HTML file. It decodes OMP's embedded base64 JSON. OMP's viewer scripts are checked against exact approved URLs and subresource integrity values. OMP diagnostics stay private and the replay evidence records tool, input and output digests.
- The scanner checks filenames, raw text and decoded views, with bounds on bytes, traversal and nesting. It checks referenced files against the inventory and requires approval for external destinations. It treats ambiguous archives, unsupported active content and uninspectable encodings as scanner errors. Reports describe findings using rule, artifact SHA-256, a structural location and a fixed reason. Blocked reports store the inventory hash without reproducing candidate paths.
- The receipt binds the scanner binary, policy, measurements, manifest and sorted relative path, byte count and SHA-256 inventory. When a frozen revision exists, the CLI calls `lmark verify --verifier-root <root> <run-id>`, uses the verified copy and binds both revision and seal digests. It checks the frozen measurements and manifest against the same verified seal. A required seal, verifier failure or receipt mismatch returns 2.
- `--check <receipt>` rechecks the source, policy and exact staged inventory. `--release-check` additionally requires sandbox isolation, both official flags, the seal, a passing local image and launch-line attestation for RFC-0005 checks, a redacted integrity verdict and rendered brand clearance bound to the inventory. An operator can obtain rendered approval from an initial inventory, then rerun staging in an empty directory with the approval pinned in the plan. The owner release action remains a separate gate.

## Match policy

| Class | Checks |
| --- | --- |
| Private paths and infrastructure | Home and workspace forms, locally observed short and qualified hostnames and interface addresses, configured aliases, private and loopback addresses, link-local and tailnet ranges, IPv4-mapped IPv6, terminal and pane identifier shapes. |
| Personal and company identity | Local Git author and committer configuration and environment names and emails, the configured project-origin company term, and verifier-supplied spelling or identity literals. These terms also apply in co-author text. |
| Credentials | Secret variable and credential header assignments, cookies, recognizable provider tokens, private-key block markers and entropy checks. Exact digest exemptions are scoped to validated fields and the pinned replay format. |
| Media or clearance | Configured hidden-fixture and uncleared-brand literals, pinned source and rendered clearance, undeclared dependencies, withheld-media links and unavailable media clearance. |

## Ship evidence

| Control | Observed result |
| --- | --- |
| Four synthetic match classes in JSON, filenames, anonymized session metadata and entity-encoded HTML | All 16 blocked with exit 1 and the seeded rule class. |
| All four classes in PNG text metadata | Each metadata class recorded. Media coverage took precedence and returned exit 2. |
| Real pinned OMP with one synthetic main and one child session | Clean replay exported both HTML files with exit 0. Each of four seeded metadata controls blocked with exit 1. |
| URL and base64 decoding, private IPv6 forms, TAR/GZIP and ZIP content, duplicate JSON keys and unindexed ZIP trailer | Decoded findings returned 1. Invalid or incomplete inputs returned 2. |
| Missing OMP, invalid image decoder input, missing report and changed staged bytes | Exit 2 for each. |
| Fake W14 verifier with wrong run, malformed or extra output, missing binary, timeout, nonempty reasons, invalid digest or unexpected exit | Verification refused. A verified frozen fixture produced a receipt bound to both digests and a changed revision broke handoff. |
| Clean synthetic container-official, jailed and bare-host controls | Official fixture with verified seal, matching container attestation, redacted integrity and rendered clearance passed local release check. Jailed and bare-host fixtures were refused. The official control used an injected verifier with synthetic evidence. |
| Rejected brand, undeclared link and clearance absent from the original receipt | Publication or local release check blocked. |
| Pixel-only mark in a PNG and in one of three frames in a silent MP4 | Exit 2 with media clearance unavailable in both cases. A separate explicitly withheld text-only candidate returned 0. |
| Five existing null runs, private verifier | All five returned scan 0, handoff 0 and local release check 1. Private receipts were retained. |
| Repository gates | Pinned Go 1.26.9, gofmt and Git diff checks, `CGO_ENABLED=0 go build -o bin/ ./cmd/...`, `go vet ./...` and `go test -count=1 ./...` with the real OMP controls enabled all passed. |

## Media and remaining release evidence

Tesseract was absent. The verifier archives blocked still and clip receipts and uses the existing text-only path. Provision a user-owned Tesseract executable, any required user-local shared libraries and the exact trained language data under the verifier root. Pin and verify their digests and record the executable version and language set. Provision the pinned ffmpeg decoder alongside that evidence. The media verifier then needs to compare native-size decoded frames and timestamps with the capture index, require a silent video with the expected streams, hash and deduplicate identical pixel frames, scan OCR text under the same dictionary, and bind each distinct frame's locally produced review decision to its digest. Unreadable or unresolved regions block clearance. Installation requiring a system package, root or host configuration waits for the owner.

RFC-0018's disposition for unsupported formats was applied to active imported JavaScript, complex HTML and CSS dependencies, unsupported archive variants and unhandled media metadata. These return 2 until the scanner has coverage. Brand subset consistency across a real cohort, an owner's exact privacy-page line exception and frame clearance need owner-provided evidence. Run artifacts receive no privacy-page exception. The positive official case is synthetic and does not replace a container-official run with real source and brand attestations. The W14 verifier contract is integrated and the live offline seal rehearsal remains a post-merge check. No release upload or publication was initiated.

`golang.org/x/net/html` is pinned for HTML tokenization and entity-aware attribute extraction. `github.com/klauspost/compress/zstd` is pinned for bounded Zstandard decoding. The HTML dependency updates the existing indirect `golang.org/x/text` pin.
