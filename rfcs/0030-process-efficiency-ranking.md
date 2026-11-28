# RFC-0030: Process-efficiency ranking

- **Status:** Draft (stub)
- **Version:** lmark/0.9 "Repeats, roster, composite"
- **Prerequisites:** RFC-0006, RFC-0028

## Summary

The separate ranking the owner decided on for the efficiency of the process: time, tokens, cost and energy, shown
beside the score and never inside it.

## Scope (council)

"Kept separate from the score: wall time, tokens by type, API-equivalent cost, and energy in kWh for local models
(never $0), with Pareto charts." (Synthesis, 0.9.)

Lens detail to carry into the full RFC:

- The owner's decision "efficiency of the process is a separate ranking" is fixed.
- Product: "Local models get energy in kWh (from nvidia-smi on gpu-host) at a stated price, or 'n/a, local'; they are
  never shown as $0 on the Pareto chart."
- RFC-0006 records card energy and `cost_usd: null` for local systems.
- AA computes cost at API token prices, stacked by token type, and plots score vs cost and score vs time with a
  Pareto line (prior art §1b, §1e).

## Dissent

- **delivery** placed a first process board in the speed loop: "RFC-009 Process ranking v1 board (needs 005 and
  008), separate from the score" at 0.2.

## To be specified

The price table and its date, the energy price for local systems, chart definitions, ship evidence and the
comparability note.

## References

- Synthesis: Conditions, 0.9 RFC-0030.
- Lenses: product (RFC-0082 Process ranking), architecture (RFC-0023), delivery (RFC-009).
- Prior art: §1b "Cost"; §1e; §5 row 7.
