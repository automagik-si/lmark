# RFC-0028: Roster and budget

- **Status:** Draft (stub)
- **Version:** lmark/0.9 "Repeats, roster, composite"
- **Prerequisites:** RFC-0002, RFC-0027
- **Decision:** [6 · US$40 paid-build pilot cap and token ceiling](README.md#decisions-2026-11-28)

## Summary

The six systems of the first public board, each with a fixed reasoning effort, and a recorded spending cap on every
paid run.

## Scope (council)

"Six systems; reasoning effort fixed per model; --max-cost plus a token cap, recorded, with the cap-hit rate
published (owner decision 6; a cost cap is not a time limit)." (Synthesis, 0.9.)

From the first paid build, apply a uniform US$40 pilot cap and a recorded token ceiling derived from pinned provider tariffs and request limits. Reserve for in-flight calls before admitting another request. Record actual spend, token usage, end state and cap hits. Account for judge calls separately. Use pilot bills and cap-hit traces to set the ranked cohort’s budget before its first run.

Lens detail to carry into the full RFC:

- DESIGN.md open question 5 (systems for v0: Opus, Fable, Sol, Astra, DeepSeek, Inkling; which reasoning effort per
  model) stays the owner's. It is not one of the eight decisions.
- The owner's decision "no time limits in v0" is fixed. omp's `--max-cost` "stops sending model requests once the
  session's spend reaches this many USD; requests already in flight can finish past it". omp 19.2.1 shows no token
  cap flag, so the token cap needs a mechanism.
- Security: the cap "needs the owner's word because it ends runs, though it is not a time limit."
- Delivery: "Before the first paid run: validate cost telemetry on one system and set a published cost cap as a
  safety stop, with the cap-hit rate reported."
- Unmeasured: the API cost of six systems x five runs of task 1 with no time limit, plus judge calls. AA-3D cost
  $0.20 to $32.08 per scene under a 3 h cap.
- Decision 6 binds the first paid run, which may come before 0.9 (delivery asked for one API-system run in 0.1).

## Dissent

No lens opposed the cap; they differ only on when it is needed (before the first paid run, per delivery and the
synthesis).

## To be specified

The roster file, the effort per model (from the owner), the token-ceiling calculation, enforcement mechanism and post-pilot campaign budget, how a capped run is recorded
and counted, ship evidence and the comparability note.

## References

- Synthesis: Consensus rules; Conditions, 0.9 RFC-0028 and owner decision 6; Evidence gaps (API cost).
- Lenses: architecture (RFC-0022 Roster and budget), delivery (cost-cap condition), security (RFC-009 Supply chain
  and spending caps).
- Prior art: §1c AA-3D cost per scene; §3 ARC-AGI-3 cost cap; §6 pitfall 7.
