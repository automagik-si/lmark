# RFC-0020: Judge panel v1

- **Status:** Draft (stub)
- **Version:** lmark/0.5 "Blind judge"
- **Prerequisites:** RFC-0013, RFC-0019
- **Decision:** [7 · Own-family exclusion](README.md#decisions-2026-11-28)

## Summary

The independent review the owner decided on (Fable or Astra as judge, its verdict adding weight to the score),
built so that two competing labs do not judge alone without an audit.

## Scope (council)

"Judges called through the API with no tools; contestant content passed as delimited data; rubric items cite
file:line evidence that is checked mechanically; judges see execution evidence; both orders; pinned versions; >=3
labs or own-family exclusion (owner decision 7); a self-preference audit; calibration against a human pairwise
subset; a versioned fallback when a judge is unavailable; judge cost recorded; text aimed at graders is a hard
flag." (Synthesis, 0.5.)

Use Fable and Astra as pinned, tool-less API judges. Exclude every verdict where the judge shares the family of either contestant. Keep excluded verdicts for the published self-preference audit alone. Assign Fable-family versus Astra-family pairs to an independent third lab. If unavailable, leave the pair pending. Use both presentation orders and calibrate on a blind human subset. External judges receive only material cleared for the provider under RFC-0004.

Lens detail to carry into the full RFC:

- The owner's decision in DESIGN.md (Fable or Astra as judge) is fixed. Open question 3 of DESIGN.md (both judge and
  both compete) is owner decision 7.
- Security: judges must not start through the `codex-astra` or `arca-review` herdr templates, which have network
  access, auto-approved tools and write access to herdr state.
- Architecture: Fable has hit usage limits in this fleet before; a judge outage stalls scoring without a versioned
  fallback.
- The judge rubric is listed as "still to make" in the task README.
- Unverified: whether Fable and Astra can be called as tool-less API judges outside omp and herdr.

## Comparability (council, 0.5)

"Changing the judge model, rubric or panel means re-judging every stored run, or the judge layer is marked
non-comparable."

## Dissent

- **architecture** accepts two labs: "RFC-0014 Judge panel: Fable and Astra, both orders, pinned versions, rubric
  items with file and line evidence, the judge sees execution (screenshots, video, probe report), the
  self-preference audit is published".
- **delivery** wants a third lab and classes a judge change as MINOR: "Fable, Astra and a third lab ... A judge
  model change is a MINOR version with a full regrade from stored artifacts."
- **dissent** says the layer cannot be rescored and doubts the audit: "pinned judge versions, own-family exclusion
  or ≥3 labs, both orders, execution evidence, calibration against a human subset; not rescorable." And: "With N=1
  per system, a self-preference audit has no statistical power."
- **product** puts the decision before any contested run: "The owner decides the self-family policy before any
  Anthropic or OpenAI run is judged."
- **security**: "Publish per-judge results for its own lab's runs, and add a third-lab judge or exclude same-lab
  judging."

## To be specified

The rubric for task 1, the judge prompt and input bundle, the evidence checker, the panel and fallback rules, the
self-preference audit, the human calibration subset, the judge record and `judge_version`, ship evidence and the
comparability note.

## References

- Synthesis: Consensus rules; Conditions, 0.5 RFC-0020 and owner decision 7; Conflict resolution 7; Evidence gaps
  (fair judging).
- Lenses: architecture (RFC-0014), delivery (RFC-015), product (RFC-0040, RFC-0041), security (RFC-004 Judge
  isolation and injection policy), dissent (RFC-0009).
- Prior art: §1f AA's LLM judges; §3 ArtifactsBench, BigCodeArena; §4 GDPval; §5 row 8; §6 pitfall 3.
