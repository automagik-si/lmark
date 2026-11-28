# RFC-0044: Task retirement for saturation

- **Status:** Draft (stub)
- **Version:** lmark/3.0
- **Prerequisites:** none named by the council

## Summary

Retire a task when it no longer separates systems.

## Scope (council)

"Task retirement for saturation." (Synthesis, 3.0.)

Lens detail to carry into the full RFC:

- AA retires evals (MATH-500, AIME 2025, MMLU-Pro, LiveCodeBench) and removes saturated items; its arenas retire a
  prompt when the favourite's win rate is indistinguishable from chance (prior art §1a, §1d).
- METR TH1.1 is "nearly saturated"; ratio-scaled performance scores and pairwise ratings saturate less than rubric
  pass rates (prior art §6, pitfall 14).

## Dissent

No lens disagreed with this scope.

## To be specified

The saturation test, what happens to a retired task's runs and pages, ship evidence and the comparability note.

## References

- Synthesis: Conditions, 3.0 RFC-0044.
- Lenses: delivery (RFC-035 task retirement for saturation).
- Prior art: §1a; §1d; §6 pitfall 14.
