# RFC-0046: Viewer pages and result links

- **Status:** Draft (stub)
- **Version:** lmark/0.1 task contract, 1.0 public acceptance
- **Prerequisites:** RFC-0004. Public acceptance also requires RFC-0013, RFC-0027 and RFC-0033.

## Summary

Use the seven task-1 surfaces as the acceptance contract for the winning viewer.

## Scope (Arca decision)

The leaderboard shows system and per-task ranks. Plot score against cost, elapsed time and output tokens with a Pareto frontier on each chart. A run page links to its captured output. Compare two to four runs with synchronized videos, a wipe slider, a layer radar and overlaid frame-time traces. Include the task page, blind local vote UI and methodology page.

Give each run a stable URL. Scope its comparison to other comparable runs of the same system and task version. Show the average, best, histogram and count. Explain an empty cohort. At 0.1 use the pinned prompt and fixtures. RFC-0013 adds automated checks later. At 1.0 repeat the checks on published records under RFC-0027 and RFC-0033 before owner review under RFC-0034.

## Dissent

This scope was added after the council synthesis.

## To be specified

Fixture examples for ties and empty cohorts, media sync tolerance, permalink behavior across regrades and the public adoption checks.

## References

- [Decision brief and coverage review](../docs/decisions/2026-11-28-astra-brainstorm.md#proposed-rfc-scope)
- [Task 1 viewer prompt](../tasks/01-viewer/PROMPT.md)
