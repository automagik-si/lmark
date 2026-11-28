# RFC-0001: Versioning and comparability policy

- **Status:** Accepted (2026-11-28, lmark Lead under the owner's delegation; the owner can veto)
- **Version:** lmark/0.1 "First light"
- **Prerequisites:** none
- **Decision:** [1 · v0 is the 0.x series](README.md#decisions-2026-11-28)

## Summary

lmark will ship many versions. This RFC fixes how a version is named, what each kind of change does to old
numbers, and the comparability note every release carries. Raw measurements are written once and never change.
Scores are derived from them, one score file per spec version, so a new version can rescore old runs without
touching what was measured.

## Motivation

- The labels already disagree. DESIGN.md:1 calls the document "design v0"; the result.json sketch at DESIGN.md:114
  says `"spec": "lmark/0.1"` (all five lenses).
- The lmark repo has no commits, so no version exists for a run to cite (architecture).
- result.json mixes raw measurements with derived scores. Regrading is simpler if each run's measurements are
  immutable and scores are computed per spec version (delivery).
- AA regrades old attempts when its verifiers change (Terminal-Bench 4.0 outputs rescored with the 4.1 verifiers)
  and marks versions that are not comparable. It built an IRT Progress Index because index versions cannot be
  compared over long periods (prior art §1a).
- Silent drift costs trust: METR's regularisation fix moved horizons by up to 20% (prior art §6, pitfall 13).
- The judge (weight 25) and arena (weight 20) layers, 45% of the DESIGN.md weight, depend on judge models that get
  retired and on votes collected at one time. They cannot always be rescored (dissent).
- Consensus rules in the synthesis: "Versioning and comparability is RFC-0001. Raw measurements never change;
  scores are derived per spec version." And: "Dozens of versions need a cross-version anchor, like AA's Progress
  Index, to stay comparable."

## Specification

### 1. Version identifiers

Every run record (RFC-0002) and every derived score file carries the ids that apply to it.

| Field | Form | Example | Defined by | First used |
|---|---|---|---|---|
| `spec` | `lmark/MAJOR.MINOR[.PATCH]` | `lmark/0.1` | this RFC | 0.1 |
| `task_version` | `sha256:<64 hex>` of the task manifest | `sha256:9f2c…` | RFC-0004 | 0.1 |
| `record_schema` | `measurements/<n>` | `measurements/1` | RFC-0002 | 0.1 |
| `scorer_version` | `<spec>+<git commit of the scorer>` | `lmark/0.3+4be1c0d` | RFC-0014 | 0.3 |
| `anchor_version` | `anchor/<n>` | `anchor/1` | RFC-0014 | 0.3 |
| `judge_version` | `judge/<n>` | `judge/1` | RFC-0020 | 0.5 |
| `arena_snapshot` | `arena/<YYYY-MM-DD>/<n>` | `arena/2027-03-01/1` | RFC-0023 | 0.6 |

- Each id resolves to a git commit and to the sha256 of every file it names.
- `judge/<n>` names every judge model with its pinned version, the rubric sha256 and the judge prompt sha256.
- `anchor/<n>` names the anchor run ids and the sha256 of their `measurements.json`.
- One label scheme only. The spec line is `lmark/0.N`. "v0" is not a version label in records, files or pages.
  The owner’s term “v0” covers the entire 0.x series.

### 2. Raw and derived data

- **Raw:** `measurements.json` and the artifact files its manifest lists (RFC-0002). Written once when the run is
  recorded, then read-only. Never edited.
- **Corrections:** an append-only `annotations.jsonl` beside the record. One JSON object per line:
  `{"ts": "...", "author": "...", "field": "...", "reason": "...", "ref": "RFC-NNNN or issue"}`. Scorers read
  annotations. Nothing rewrites a measurement.
- **Derived:** `scores/<spec>.json` per run, one file per spec version, computed only from raw data and annotations
  by that version's scorer. Rolling back a version means republishing the previous version's score files.
- 0.1 and 0.2 publish no score, so they write no score files.

### 3. Change classes

| Class | What it changes | Effect on stored runs |
|---|---|---|
| MAJOR | The score scale, the formula, the task prompt, or the anchor | Not comparable. Old score files stay, labelled with their spec. |
| MINOR | Adds a layer, a probe or telemetry | Every stored run is rescored from stored artifacts. Comparable per layer after the rescore. |
| PATCH | Fixes a scorer bug | Full regrade of every stored run. |

Rules:

1. A release takes the class of its most breaking change.
2. A MINOR change that needs an artifact an old run did not keep cannot be applied to that run. The new score file
   marks the affected layer `"not_rescorable": "<reason>"`, and the release note lists those runs.
3. A change to the prompt, the starter files or the pinned environment creates a new `task_version` (RFC-0004).
   Measurements from different task versions are never pooled.
4. Inside 0.x the second number counts releases: 0.1, 0.2 ... 0.9. Each 0.N note classifies every change it
   contains with the three classes above and states comparability per measure.
5. At 1.0 every 0.x composite is declared non-comparable, every kept 0.x run is rescored, and the anchor is fixed at
   1000 (synthesis, 1.0).

### 4. Comparability keys

Two numbers compare only when their keys match.

- **Process numbers** (completion time, tokens, energy): `time_key` is the sha256 of the canonical JSON of
  `task_version`, the harness block, the serving block, the hardware of the build and inference hosts, and the
  isolation mode, toolchain or image digest and sandbox limits, all taken from RFC-0002. This is the 0.1 rule: "times compare only under an identical record
  (task version, harness block, serving block, hardware)".
- **Scores:** the same `spec` (within 1.x and later, the same MAJOR), the same `anchor_version`, and for the layers
  that use them the same `judge_version` and a stated `arena_snapshot`.
- **Canonical JSON:** RFC 8785 (JSON Canonicalization Scheme). UTF-8, keys sorted, no insignificant whitespace.

### 5. Comparability note

Every release publishes `releases/lmark-<version>.md` before any of its numbers is shown. Template:

```
# lmark/0.N "<name>": comparability note
Date:
RFCs shipped: RFC-NNNN (class), ...
Class of this release: MAJOR | MINOR | PATCH
Comparable with: <versions and measures>
Not comparable with: <versions and measures, and why>
Rescored: <count> stored runs with scorer <scorer_version>
Not rescorable: <run ids, layer, reason>
Raw data: unchanged | annotations added (listed)
Anchor: <anchor_version> | none
Judge: <judge_version> | none
Arena snapshot: <arena_snapshot> | none
Infra failures and reruns: <run ids> (RFC-0003)
Known gaps:
```

### 6. Release rule

A version ships when all four hold:

1. each required RFC milestone for that release has shipped. For phased RFCs, use the milestone in the release’s [roadmap table](README.md). Optional replay does not gate the first speed loop;
2. its ship evidence exists and the note links to it;
3. for a MINOR or PATCH release, every stored run has been rescored with the new scorer;
4. the note is published.

## What ships it

- The 0.1 records carry `spec: "lmark/0.1"`, a `task_version` and `record_schema: "measurements/1"`, and the
  RFC-0002 validator checks all three.
- `releases/lmark-0.1.md` exists and says: no score; times compare only under an identical `time_key`.
- DESIGN.md errata (a) is resolved: one label scheme, open questions 1 and 2 closed
  ([errata-design-v0.md](errata-design-v0.md)).

## Comparability note

This RFC defines comparability and produces no number. Runs made before it, such as the ten agentbench small-task
runs, carry no spec and compare with no lmark version.

## Dissent

- **dissent** orders the RFCs differently and sets other rules: "RFC-0004 'Versioning and comparability policy'
  (requires 0001), before any 0.x score. A major version changes scores and is declared non-comparable; a minor
  version adds telemetry or views and stays comparable. Fixed anchor runs are rescored at each major. Arena Elo is
  frozen per version. Judge verdicts are stored, and a judge swap is a major. A cross-version link works like AA's
  Progress Index." (Its RFC-0001 is the run record.) Here a MINOR may add a layer, the judge-change class is left to
  RFC-0020, and the cross-version index is RFC-0043 in 3.0.
- **dissent** on rescoring: "The judge and arena layers (45% of the weight) cannot be rescored once judge models
  retire and votes are collected, so dozens of score-changing versions would split the history into incomparable
  pieces."
- **delivery** wants a stricter release rule: "Every release ships only after all stored runs are rescored with its
  scorer and a rank-change report is published. Rolling back a version means republishing the previous scorer's
  derived score files. Raw measurements never change." It classes a judge change as MINOR: "A judge model change is
  a MINOR version with a full regrade from stored artifacts." The rescore and rollback parts are adopted above; the
  rank-change report is not, and stays an open question.

## Open questions

1. The judge-change class: MAJOR (dissent), MINOR with a full regrade (delivery), or "re-judging every stored run,
   or the judge layer is marked non-comparable" (synthesis, 0.5). RFC-0020 picks one and section 3 follows.
2. A rank-change report with every release (delivery): adopt it or not.
3. The consensus says dozens of versions need a cross-version anchor; the synthesis places the IRT index at 3.0
   (RFC-0043). Until then the frozen anchor of RFC-0014 is rescored in every version. Is that enough through 2.0?
4. Where `releases/` and the run store live once the repo is public.

## References

- Synthesis: Consensus (rules list); Conditions (scope rule; DESIGN.md fixes; 0.1 RFC-0001; 1.0); Conflict
  resolution 10 (one numbering).
- Lenses: architecture (Required conditions, 0.1 RFC-0001); delivery (RFC-001; the release and rollback rule);
  product (Fix versioning first); dissent (RFC-0004 policy; Key evidence on rescoring).
- Prior art: §1a "Versioning and regrading" and "Progress Index"; §2 "Demo vs scored test" (official score only
  under default settings); §5 row 12; §6 pitfall 13.
