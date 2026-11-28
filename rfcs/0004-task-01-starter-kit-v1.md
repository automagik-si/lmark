# RFC-0004: Task-01 starter kit v1

- **Status:** Accepted (2026-11-28, lmark Lead under the owner's delegation; the owner can veto)
- **Version:** lmark/0.1 "First light"
- **Prerequisites:** RFC-0001
- **Decision:** [3 · Brand clearance](README.md#decisions-2026-11-28)

## Summary

Task 1 cannot run until its starter files exist. This RFC defines them: a fixture generator, a votes format, a
methodology with exact rating conventions, a brand copy pinned to its Automagik commit, a hidden second result set
of a different shape kept off the build host, a defined point where that set is swapped in, and a pinned
environment. It also defines the task manifest whose hash is the `task_version`, and lists the fixes PROMPT.md and
the task README need before any version cites them.

## Motivation

- Task 1 cannot run today. `tasks/01-viewer/README.md:6-12` lists the fixtures (schema, about 20 runs, media,
  votes, methodology), the brand copy, the hidden second result set, the probes, the five self-use questions and
  the judge rubric as "still to make", and PROMPT.md:15-20 tells the agent to read `fixtures/` and `brand/` (all
  five lenses).
- The probe "the Bradley-Terry fit matches a reference fit" checks a guess. PROMPT.md asks for a Bradley-Terry fit
  with ties and "both bad", 95% intervals, a Pareto frontier and a rebuild "against a different result set", but
  names no tie handling, anchor, interval method or place to inject the second set (architecture).
- Fixtures that name real models could be published or screenshotted as real results. The six systems are real
  models (DESIGN.md:142) and the best viewer becomes the public site (product, delivery).
- The fixtures must hold videos, time-lapses and session replays in formats the capture stage has not defined yet
  (dissent).
- Starter files cost time on every run. The brand folder is 5.9 MB in 129 files, with about 124 KB of text every
  run will read. Starter size is part of the task version and a completion-time factor (product).
- PROMPT.md's `lmark.json` form omits the `"test"` key that PROMPT.md:62 requires, and `"port": 0` has no stated
  meaning (product). PROMPT.md:4 says "Everything you need is in this folder" while PROMPT.md:54-55 says "Choose any
  libraries", which needs the network (product, dissent).
- Sending a byte copy of the brand to paid providers and into public run pages needs the owner's word: "other uses
  of Automagik's unreleased art still need his word", and lmark has no approved mark (dissent, security).
- State of the tree on 2026-11-28: `tasks/01-viewer/starter/fixtures/`, `hidden/fixtures/` and `tools/` are empty
  folders. A draft reference implementation exists at `tasks/01-viewer/hidden/reference/lmark_reference.py`
  (untracked; standard library; `SPEC = "lmark/0.1"`). The `hidden/` folder sits inside the lmark repo, on the build
  host.

## Specification

### 1. Workspace layout the agent receives

The prompt arrives as a message (RFC-0003). PROMPT.md is not copied into the workspace.

```
<workspace>/
  fixtures/
    schema.json            public result schema (section 2)
    results/<run-id>/result.json and media
    tasks/<task-id>.json
    arena/votes.json
    methodology.md
  brand/                   byte copy of the Automagik brand files, read-only
    SOURCE.json            repo, commit, path, tree sha256
```

The agent writes `lmark.json`, its code, its tests and `README.md` at the workspace root.

### 2. Public result schema

- `fixtures/schema.json` is the public result schema `lmark-result/1`. A public result joins one run's public
  measurements (RFC-0002, after the RFC-0018 scrub) with one score file (RFC-0014).
- It includes the layers that do not exist yet (judge, arena, self-use, efficiency, performance) because the viewer
  must show them. Fixtures fill them with synthetic values.
- The same schema is the compatibility contract for any viewer later adopted as the public site (RFC-0034).
- A change to it is a task change: new `task_version`.

### 3. Fixture generator

- Lives in `tasks/01-viewer/tools/`. Deterministic from a seed:
  `tools/lmk generate --seed <n> --shape public --out starter/fixtures`.
- Output validates against `schema.json`.
- About 20 runs across two tasks and six systems, including failed gates, infra failures and provisional scores.
- System names are fictional (for example "Harness A 3.1 + Model K-2, high"). No real model, lab or harness name
  appears. Every result carries `"synthetic": true`, and `methodology.md` says the set is synthetic.
- Media are placeholders until RFC-0017 fixes the capture formats: short generated video files, PNG screenshots,
  time-lapse frames and a session replay file, each with `"placeholder": true` and its declared format.
- Size budget: the whole `fixtures/` tree under 10 MB (proposal), recorded in the task manifest.

### 4. Votes format

`fixtures/arena/votes.json`:

```json
{
  "rules": {"anchor_system": "<system id>", "min_view_s": 30, "quality_check_rate": 0.25},
  "sessions": [{"id": "s1", "passed_checks": true}],
  "votes": [
    {"id": "v1", "task": "01-viewer", "session": "s1", "a": "<run id>", "b": "<run id>",
     "outcome": "A", "a_view_s": 41.2, "b_view_s": 37.9, "is_check": false, "ts": "2026-…"}
  ]
}
```

`outcome` is one of `A`, `B`, `tie`, `both_bad`. A vote counts only if its session passed its checks and both view
times reach `min_view_s`.

### 5. methodology.md conventions

`fixtures/methodology.md` states each convention once, in words a non-engineer can follow, with the formula:

| Convention | Must state | Current draft in `lmark_reference.py` (not yet reviewed) |
|---|---|---|
| Rating model | Bradley-Terry maximum likelihood | Yes |
| Ties | How a tie enters the fit | Half a win to each side |
| Both bad | How "both bad" enters the fit | Half a win to each side |
| Anchor | Which run or system is fixed, and at what value | One anchored player at 1000, per task |
| Scale | Strength to points | `400 / ln 10` per unit of natural-log strength |
| Intervals | Method and level | Sandwich covariance, 95%, normal |
| Rank range | Method | Present (`rank_ranges`) |
| System aggregates | Interval over runs | Exact percentile bootstrap |
| Pareto direction | Which axis is minimised | Minimise cost, time or tokens; maximise score |
| Failure rate | Denominator | To state: failed gates count in the denominator |
| Layer floor | The value no layer goes below | `FLOOR = 50.0` (RFC-0014 owns the real rule) |

The probes of RFC-0013 compare the viewer with this reference implementation, so the reference and the methodology
must agree. `lmark_reference.py --check` must pass on both the public and the hidden set.

### 6. Brand copy

- `brand/` is a byte copy of the selected Automagik files at one commit. `brand/SOURCE.json` names the repo, the
  commit, the source path and the sha256 of the copied tree. lmark never edits it.
- Use the full copy only for local runs. For paid providers, external judges and public media, select files cleared for that use. Record the file manifest and its hash. Use the same cleared subset for all comparative runs. Changing the subset changes the task version.

### 7. Hidden second result set

- Generated by the same tool: `tools/lmk generate --seed <m> --shape hidden`.
- A different shape from the public set: other system and run counts, other tasks, optional fields absent,
  extreme and edge values, and many more runs, so it doubles as a data-scale ramp (architecture).
- Kept off the build host and out of every path a sandbox mounts. The repo holds only its sha256 and its seed is
  kept with it, not in the repo.
- **Injection point:** `fixtures/`. To run the rebuild check, lmark copies the final workspace into a fresh scoring
  sandbox, replaces the contents of `fixtures/` with the hidden set, then runs `build` and `serve` from `lmark.json`.
  It does not rerun `install`.

### 8. Environment

- Node 22 at one exact version and Chromium at one exact Chrome for Testing version, with pinned read-only runtime files in the first-light jail or in the official sandbox image (RFC-0005).
- `tasks/01-viewer/environment.lock.json` records the Node version, the Chromium version and the toolchain digest (jail) or image digest (container).

### 9. Task manifest and task_version

`tasks/01-viewer/task.json`:

```json
{
  "id": "01-viewer",
  "prompt_sha256": "<sha256 of PROMPT.md bytes>",
  "starter_tree_sha256": "<sha256 of the sorted '<sha256>  <path>\\n' list of every starter file>",
  "starter_bytes": 0,
  "environment": {"node": "22.x.y", "chromium": "<version>", "runtime_digest": "<toolchain or image digest>"},
  "hidden_set_sha256": "<sha256 of the hidden tree>"
}
```

`task_version` is `sha256:` plus the sha256 of the RFC 8785 canonical JSON of `prompt_sha256`,
`starter_tree_sha256` and `environment`. The hidden set hash is recorded but is not part of `task_version`, so the
hidden set can rotate (RFC-0035) without changing what the agent saw.

### 10. Fixes to the task files (each changes `task_version`)

These are proposed edits. This RFC does not make them.

| File | Now | Proposed |
|---|---|---|
| PROMPT.md:53-54 | `{ "install": "...", "build": "...", "serve": "...", "port": 0, "entry": "/" }` | `{ "install": "...", "build": "...", "test": "...", "serve": "...", "port": 0, "entry": "/" }`, followed by: "`port` is the TCP port your serve command listens on. Use 0 to read it from the `PORT` environment variable, which lmark sets." |
| PROMPT.md:4 and 53-58 | "Everything you need is in this folder" beside "Choose any libraries" | Add: "Only `install` has network access, to the npm registry through a proxy that logs each request. Commit the lockfile it produces. `build`, `test` and `serve` run with no network access." |
| PROMPT.md:56-57 | "lmark will rebuild your site against a different result set" | Add: "lmark replaces the contents of `fixtures/` and runs `build` and `serve` again, without `install`." |
| README.md:5 | "`PROMPT.md` is sent to the agent unchanged with `hc send`." | "`PROMPT.md` is delivered byte-identical as omp's first message; the runner checks its sha256 against the session log (RFC-0003)." |
| README.md:6-12 | "still to make" | Point to this RFC and to RFC-0013 (probes), RFC-0020 (rubric), RFC-0026 (self-use questions) |

## What ships it

- `tools/lmk generate` produces `starter/fixtures/` and the hidden set, and both validate against `schema.json`.
- `lmark_reference.py --check` passes on both sets.
- `methodology.md` states every convention in section 5, and a second reader can recompute one rating by hand
  from it.
- The hidden set is stored off the build host; its sha256 is in `task.json`; no sandbox mount reaches it.
- `brand/SOURCE.json` names a commit, and the manifest satisfies the clearance policy for the run.
- `task.json` exists and the runner writes its `task_version` into every record.
- The PROMPT.md and README.md fixes in section 10 are made, before the first run cites the task.

## Comparability note

The task version is the first comparability key. Any change to PROMPT.md, the starter tree (fixtures, brand copy,
schema) or the pinned environment gives a new `task_version`, and completion times do not compare across task
versions. Regenerating fixtures with another seed is a task change. Rotating the hidden set is not, but probe
results then cite the hidden set hash.

## Clarifications at acceptance (2026-11-28)

- **0.1 placement of the hidden set.** Until the disposable-container milestone of RFC-0005 (by 0.3), `hidden/` stays
  on the build host, out of git (`.gitignore`) and outside every path the first-light jail mounts. First-light runs
  are jailed and unofficial, so no official or published number depends on it. Moving it off the build host is
  required with the container milestone.
- **Section 10, network wording.** The prompt states the policy without naming a logging proxy, which the jail does not
  have: "When lmark runs your site, only `install` may use the network, and only for the npm registry. Commit the
  lockfile it produces. `build`, `test` and `serve` must work with no network access." The rest of section 10 is
  applied as written.
- **Section 3 and 7, generator.** The existing `tools/generate.py`, `make_media.py` and `validate.py` are the
  generator; a `tools/lmk` wrapper with `--seed` and `--shape` is not required for 0.1.

## Dissent

- **dissent** adds two items the synthesis does not carry: "the owner's word on which brand art goes to paid
  providers, and lmark's mark or wordmark." The synthesis keeps the first as owner decision 3 and names no RFC for an
  lmark mark.
- **dissent**, in the synthesis: "Sending unreleased Automagik brand art to five paid providers needs the owner's
  word."
- **product** requires fictional names ("Fixtures must use fictional system names"); adopted in section 3.

## Open questions

1. lmark has no approved mark or wordmark. Does the viewer use Automagik's marks, words only, or a mark to be made?
2. Where `hidden/` lives, and whether the reference implementation may stay public. Its conventions are published
   in `methodology.md` anyway; the hidden fixtures must not be in the repo.
3. The meaning of `port: 0` above is a proposal; the owner may prefer a fixed port.
4. The fixture size budget.
5. The five self-use questions and the judge rubric, listed in the task README, are not part of this kit. They
   belong to RFC-0026 and RFC-0020.

## References

- Synthesis: Consensus ("Why it cannot run"); Conditions, DESIGN.md fixes; Conditions, 0.1 RFC-0004; Dissent
  (dissent, product).
- Lenses: architecture (Key evidence on unstated conventions; RFC-0005 Task 01 package 0.1); delivery (RFC-004
  Task-01 starter kit); product (RFC-0006 Task 1 starter kit v1; Key evidence on brand size and fixtures);
  security (brand to six providers); dissent (RFC-0003 Task 1 starter set).
- Prior art: §1c AA-3D (pinned Node 22 and headless Chromium; rating and intervals); §1d (Bradley-Terry anchored at
  1000, sandwich intervals, rank Range); §3 LMArena WebDev (A, B, tie, both bad); §4 Berkeley RDI (read-only
  references with checksums); §6 pitfall 13 (define each metric once).
