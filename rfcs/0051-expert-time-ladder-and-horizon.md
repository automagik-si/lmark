# RFC-0051: Expert-time ladder and 80% horizon

- **Status:** Draft (stub)
- **Version:** lmark/3.0 capability series
- **Prerequisites:** RFC-0027, RFC-0049 plus graded families spanning the ladder and recorded expert baselines.

## Summary

Estimate the expert task duration at which a system succeeds on 80% of tasks.

## Scope (Arca decision)

Sample graded families across 15 minutes to one week of expert work, including multi-day projects. Record independent expert completion times and repeated agent outcomes. Fit success probability against log expert time. Report the 80% crossing and its interval. Mark a crossing outside the observed ladder as unmeasured. Graded families spanning the ladder and measured expert baselines are prerequisites for fitting.

## Dissent

This scope was added after the council synthesis.

## To be specified

Task sampling, baseline aggregation, success criteria, interval construction and reporting when the ladder has sparse coverage.

## References

- [Decision brief and coverage review](../docs/decisions/2026-11-28-astra-brainstorm.md#proposed-rfc-scope)
