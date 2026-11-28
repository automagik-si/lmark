# DESIGN.md v0 errata

What DESIGN.md (design v0, 2026-11-28) gets wrong or leaves out, as the council listed it, and the RFC that fixes
each item. Source: the Synthesis of [docs/council/2026-11-28-v0-council.md](../docs/council/2026-11-28-v0-council.md),
"What DESIGN.md gets wrong or leaves out, by agreement" and "The lenses also agree on these rules".

This file changes nothing in DESIGN.md, PROMPT.md or the task README. The owner's decisions in DESIGN.md "Decided by
the owner" stand; none of the items below reopens one.

## Items (a) to (k)

### (a) The labels disagree

- **Council:** "'design v0' against "spec": "lmark/0.1". Open questions 1-2 are still listed although they were
  decided."
- **Where:** DESIGN.md:1 and :114. Open questions 1 (output efficiency in the score, process efficiency as a separate
  ranking) and 2 (the public domain) at DESIGN.md:136-137 are decided at DESIGN.md:22-23.
- **Fixed by:** [RFC-0001](0001-versioning-and-comparability.md): one label scheme, `spec: "lmark/0.N"`, with a
  separate `task_version`. DESIGN.md itself needs the two decided questions removed from its open list.

### (b) result.json cannot record the system being tuned

- **Council:** "There is no harness block: omp binary version and sha, a profile hash covering all 12 model roles,
  thinking level, approval mode, the skills/context/extensions/rules switches, the sha of the prompt as delivered.
  There is no serving block: the patched vLLM nightly with its SM89 patch-set hash, NVFP4, TP2+EP2, BF16 KV,
  max_model_len 262144, batched tokens 1024, async scheduling off, the incus-exec relay. Build host and inference host
  share one field."
- **Where:** DESIGN.md:113-125.
- **Fixed by:** [RFC-0002](0002-run-record-v1.md) (harness block, serving block, separate `hosts.build` and
  `hosts.inference`, artifact manifest) and [RFC-0006](0006-process-and-serving-telemetry.md) (telemetry block).

### (c) The prompt is not sent unchanged

- **Council:** "While herdr notes are on, hc send wraps it in <hc from="...">."
- **Where:** `tasks/01-viewer/README.md:5` ("sent to the agent unchanged with `hc send`").
- **Fixed by:** [RFC-0003](0003-clean-room-run-protocol.md) section 5 (byte-identical delivery, checked against
  the first user message in `session.jsonl`) and [RFC-0004](0004-task-01-starter-kit-v1.md) section 10 (the
  README wording).

### (d) The omp profile brings in undeclared inputs

- **Council:** "27-28 host skills (one of them brand-related), context files and history."
- **Where:** DESIGN.md:48-49 (stage 0 only pins and hashes the profile).
- **Fixed by:** RFC-0003 section 2 (a fresh profile per run from a pinned template, no skills, context files,
  extensions or rules); RFC-0002 (`profile_files`, `skills_loaded`, `context_files_loaded`); and
  [RFC-0005](0005-run-sandbox.md) (no host file reaches the container).

### (e) The stage-1 command is incomplete, and startup work is timed

- **Council:** "The stage-1 command leaves out --auto-approve, a pinned --thinking, --offline and the --no-skills,
  --no-context-files, --no-extensions and --no-rules switches. Startup model work (setup question, skills pass,
  splash, title) falls inside the timer."
- **Where:** DESIGN.md:50.
- **Fixed by:** RFC-0003 sections 3 and 4 (warm-up before the timer; the full flag list, with `--no-title`).

### (f) A run has no defined end

- **Council:** "It needs a stall watchdog that is not a time limit, plus an 'infra' failure class, so that a vLLM
  crash or relay drop is not charged to the model."
- **Where:** DESIGN.md:51 ("`hc wait` until the agent stops").
- **Fixed by:** RFC-0003 sections 6 to 8 and 11 (t0 and t_end, six end states, the watchdog, infra reruns);
  RFC-0006 section 4 (the infra evidence); [RFC-0010](0010-stability-bar.md) (the stability bar).

### (g) The score formula is broken in three ways

- **Council:** "The weighted harmonic mean goes to 0 or becomes undefined when any layer is 0, which makes self-use a
  hidden second gate. There is no direction rule for lower-is-better metrics. The reference run is never named, and
  an arena rating that keeps moving sits on a 'permanent' page."
- **Where:** DESIGN.md:73, :77-92.
- **Fixed by:** [RFC-0014](0014-score-contract-v1.md) (direction rule, epsilon floor, named frozen anchor, score
  snapshot ids); [RFC-0023](0023-arena-rating.md) (dated arena snapshots); [RFC-0031](0031-composite-v1.md) (the
  composite and its weights).

### (h) The gate is written for a rendered scene

- **Council:** "It contradicts PROMPT.md's install step and 'choose any libraries', and no network policy is
  stated."
- **Where:** DESIGN.md:54-57 against PROMPT.md:4 and :53-58.
- **Fixed by:** [RFC-0008](0008-app-gate-v1.md) (an app gate); RFC-0004 section 10 (the network policy stated in the
  prompt); [RFC-0029](0029-supply-chain.md) (supply chain). The rendered-scene gate moves to the game task,
  [RFC-0039](0039-task-02-game.md).

### (i) Integrity is only checked after the fact, on the same host and user

- **Council:** "The hidden set, the probes and other runs are all readable by the agent."
- **Where:** DESIGN.md:48, :51-53, :104-105.
- **Fixed by:** RFC-0005 (one sandbox per run); RFC-0004 section 7 (hidden set off the build host);
  [RFC-0015](0015-integrity-scan-v1.md) (scan from evidence outside the container);
  [RFC-0016](0016-tamper-evident-record.md) (tamper-evident record).

### (j) The plan is circular

- **Council:** "The arena is a task-1 deliverable, and the winning viewer becomes the site that hosts the arena."
- **Where:** DESIGN.md:129-130; PROMPT.md:45-48.
- **Fixed by:** [RFC-0021](0021-bootstrap-site-and-untrusted-output-serving.md) (an lmark-owned bootstrap site hosts
  the arena); [RFC-0022](0022-arena-protocol-and-backend.md) (server-side arena); [RFC-0034](0034-public-site-adoption.md)
  (adoption of the winning viewer after review).

### (k) Single runs cannot separate serving gains from noise

- **Council:** "METR treats 10-20% gaps as noise; small tasks showed a 6.7x spread in output tokens, while the
  async-scheduling gain was about 6%."
- **Where:** DESIGN.md:98 ("v0 runs each system once to prove the pipeline").
- **Fixed by:** [RFC-0009](0009-serving-tuning-protocol.md) (N>=3 gated runs, target 5, beating the measured spread);
  RFC-0010; [RFC-0011](0011-trace-replay.md) (optional replay for attribution); [RFC-0027](0027-repeats-and-uncertainty.md)
  (N>=5 for any published ranking).

## Rules the lenses agree on

| Rule (synthesis) | Where DESIGN.md stands | Fixed by |
|---|---|---|
| "Versioning and comparability is RFC-0001. Raw measurements never change; scores are derived per spec version." | DESIGN.md:108-109 keeps artifacts for rescoring, but result.json mixes raw values and scores (:121-123) | RFC-0001, RFC-0002 |
| "Serving changes that keep outputs identical keep the system row. Output-changing ones (quantisation, KV dtype, reasoning effort, unproven speculative decoding) create a new row." | "What a row is" names no serving rule | RFC-0002 section 4, RFC-0009 |
| "End-to-end completion time stays the headline." | Consistent with the owner's decision at DESIGN.md:25-26 | RFC-0003, RFC-0009, RFC-0011 |
| "The two competing labs must not judge alone without an audit." | DESIGN.md:66-68 proposes two contestant judges with an audit | RFC-0020, RFC-0038; owner decision 7 |
| "Arena votes count from validated voters and enter any composite only past a minimum vote count." | DESIGN.md:69-72 counts passkey voters; :88 puts the arena at weight 20, provisional | RFC-0022, RFC-0023, RFC-0031; owner decision 5 |
| "Paid runs need a recorded cost cap." | No cap | RFC-0028; owner decision 6 |
| "GPU power on the M5 Pro stays off the critical path until the game task (2.0)." | DESIGN.md:32-35 and :90 measure efficiency on the reference GPU, as frames per joule for games | RFC-0024, RFC-0025 (app efficiency without GPU power), RFC-0040 |
| "Dozens of versions need a cross-version anchor, like AA's Progress Index, to stay comparable." | DESIGN.md:77 uses a reference run per spec version, which resets the scale each version | RFC-0014 (frozen anchor rescored in every version), RFC-0043 |

## Fixes before any version cites DESIGN.md

From the synthesis Conditions:

| Fix | Fixed by |
|---|---|
| One label scheme: spec `lmark/0.N` plus a separate `task_version` = sha256 of prompt + starter + environment | RFC-0001, RFC-0004 section 9 |
| Close open questions 1-2 | A DESIGN.md edit (both are decided at DESIGN.md:22-23) |
| Fix PROMPT.md's `lmark.json` form: add the `"test"` key, define `port: 0` | RFC-0004 section 10 |
| State the network policy in the prompt: install online through a logging proxy to a recorded lockfile, then build and run offline | RFC-0004 section 10, RFC-0005 section 4 |
| Correct `tasks/01-viewer/README.md:5`'s claim that the prompt is sent unchanged | RFC-0004 section 10, RFC-0003 section 5 |

## Also noted by single lenses

The synthesis did not re-verify these. Each rests on one lens.

| Finding | Lens | Fixed by |
|---|---|---|
| DESIGN.md:51-53 says the agent cannot see the shadow repository; as runs are set up today it can | security | RFC-0005, RFC-0016 |
| DESIGN.md:117 records `"build": "bench-host"`, a host name, in a file meant for publication | security | RFC-0002 (separate hosts), RFC-0018; owner decision 8 |
| DESIGN.md:61-62 gives the self-use agent "only the running output", but omp's default tools include bash, read and grep | security | RFC-0026 |
| DESIGN.md:71 relies on passkey sign-in for one vote per person; passkeys are cheap to make | security | RFC-0022 |
| DESIGN.md:66-68 proposes two judges who are both contestants, against the research's own row 8 (>=3 vendors; drop or audit each judge's family) | dissent | RFC-0020; owner decision 7 |
| DESIGN.md:48 puts runs under a relative `runs/<task>/...`, possibly inside the lmark repo | dissent | RFC-0002 section 1, RFC-0005 section 9 |
| DESIGN.md:108 says every artifact is kept so old runs can be rescored; the judge and arena layers (45% of the weight) cannot always be | dissent | RFC-0001 section 3, rule 2 |
| DESIGN.md:140-141 (open question 4) leaves agents on the Mac for game tasks open | security ("Do not run agents on the owner's Mac") | Out of the roadmap (Conflict resolution 9) |

## Observed in the tree on 2026-11-28 (not from the council)

- `tasks/01-viewer/hidden/` (with `hidden/reference/lmark_reference.py` and an empty `hidden/fixtures/`) sits inside
  the lmark repo, on the build host. RFC-0004 section 7 requires the hidden set off the build host and out of every
  sandbox mount.
