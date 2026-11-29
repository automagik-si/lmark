# RFC-0057: Public viewer UX polish

- **Status:** Draft (stub, to be specified)
- **Version:** lmark/1.0
- **Prerequisites:** RFC-0034, RFC-0046

## Summary

A separate UX-polish pass on the task-1 viewer that becomes the public site. It is never a scored run, and it never
changes the record of the run that produced the viewer.

## Scope (owner feedback via the orchestrator seat, 2026-11-29)

The owner opened the output of the first timed Inkling run of task 1
(`01-viewer/omp-19.2.1_inkling-2-mini_nvfp4_think-medium/1`) and wrote: "great it just need ux polishing". The Arca
seat seat-8f5c69 ruled that a UX-polish pass is not a scored run, must not change that run's record, and is planned as its
own follow-up, against the viewer that becomes the public site (RFC-0034), not against this first-light output.

To be specified:
- Input: the viewer adopted under RFC-0034, as a copy with provenance (source run id, its `workspace-final`
  digest). The source run's record, artifacts and score inputs stay untouched; the polished viewer is a derived
  artifact with its own version and digest.
- Who polishes it (a human, an lmark worker, or both), with what review, and how its changes are listed against the
  source (diff, dependency changes, CSP) for the RFC-0034 human review.
- What "UX polish" covers: the seven task-1 surfaces of RFC-0046 at 1440 and 390 widths, keyboard and screen-reader
  paths, empty, loading and error states, copy and visual consistency. What it never does: change data, ratings,
  run results or the methodology text.
- Acceptance: the owner reviews the polished viewer privately before any public use; publication stays his word
  (RFC-0033).

## Dissent

Added when the RFC is written in full.
