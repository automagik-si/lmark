# RFC-0049: Owner-local held-out task pool

- **Status:** Draft (stub)
- **Version:** lmark/1.x before private trials
- **Prerequisites:** RFC-0002, RFC-0005, RFC-0012, RFC-0018, RFC-0035

## Summary

Keep private tasks and their evidence on the owner’s machines throughout evaluation.

## Scope (Arca decision)

Version the tasks, solutions, graders and variant seeds locally. Give each task an opaque public identifier. Run private inference and judging on owner machines. Keep prompts, source, citations that disclose private material, interaction traces and raw artifacts in local storage. Export only reviewed aggregate results and opaque identifiers.

## Dissent

This scope was added after the council synthesis.

## To be specified

Local manifests and access boundaries, export review, rotation and a trial that verifies custody from selection through reporting.

## References

- [Decision brief and coverage review](../docs/decisions/2026-11-28-astra-brainstorm.md#proposed-rfc-scope)
