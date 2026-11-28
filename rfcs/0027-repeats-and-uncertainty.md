# RFC-0027: Repeats and uncertainty

- **Status:** Draft (stub)
- **Version:** lmark/0.9 "Repeats, roster, composite"
- **Prerequisites:** RFC-0014

## Summary

With one prompt, all variance is run variance. Every published ranking uses at least five runs per system,
intervals over runs, a reliability badge and a rank range.

## Scope (council)

"N>=5, bootstrap intervals over runs, pass^N, rank range; the best run is a showcase only." (Synthesis, 0.9.)

Settlement: "N>=5 for any published ranking." (Conflict resolution 5.)

Lens detail to carry into the full RFC:

- DESIGN.md:98-100 already says published scores need five or more runs, a bootstrap interval and pass^N, and that a
  best run may be the showcase, never the score.
- The draft reference implementation computes exact percentile bootstrap intervals over runs
  (`lmark_reference.py`).
- METR's intervals span about 2x in each direction; gaps of 10-20% are noise (prior art §4).

## Dissent

- **dissent** wants repeats much earlier and split by system type: "0.3 repeats: N≥3 local and ≥5 API runs,
  bootstrap intervals, pass^N, published failure rate (RFC-0007, requires 0005)." It also warns: "An
  Automagik-branded board that ranks named commercial models from one run each, judged by contestants, is a
  reputational risk."
- **delivery** placed it at 0.8: "RFC-022 Repeats and intervals: N≥5, a bootstrap interval over runs, pass^N, rank
  range."

## To be specified

The interval method, the rank-range simulation, the pass^N badge rule, how infra-fail reruns enter N (RFC-0003),
ship evidence and the comparability note.

## References

- Synthesis: Conditions, 0.9 RFC-0027; Conflict resolution 5.
- Lenses: architecture (RFC-0021), delivery (RFC-022), product (RFC-0081), dissent (RFC-0007).
- Prior art: §4 METR, Terminal-Bench; §5 row 3; §6 pitfall 2.
