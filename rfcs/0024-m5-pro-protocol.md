# RFC-0024: M5 Pro protocol

- **Status:** Draft (stub)
- **Version:** lmark/0.7 "Reference machine and app efficiency"
- **Prerequisites:** RFC-0012, RFC-0014

## Summary

How the owner's MacBook M5 Pro is used as the reference machine without running untrusted code as the owner and
without letting machine drift move scores.

## Scope (council)

"A dedicated low-privilege macOS user; pinned macOS and Chrome for Testing; mains power; low-power mode off; idle
thermals; an anchor rerun before each batch, with the batch rejected if the anchor drifts; >=5 repeats under a CV
limit. lmark serves only the static output there; the agent's install and serve commands never run on that
machine." (Synthesis, 0.7.)

Consensus rule: "GPU power on the M5 Pro stays off the critical path until the game task (2.0)."

Lens detail to carry into the full RFC:

- The owner's decision that hardware efficiency is part of the score is fixed.
- Delivery: background load controlled, refresh rate noted (ProMotion vsync adds variance); `powermetrics` needs
  sudo.
- Security: a pinned Chromium profile and no keychain for the measurement user.
- Architecture: the batch is rejected if the anchor drifts "more than X%".
- Unverified: which machine name is the M5 Pro reference, how probes and captures reach it, and whether remote
  control is allowed for scoring runs.

## Comparability (council, 0.7)

"A browser or OS update means re-measuring the stored outputs."

## Dissent

- **security** on agents: "Do not run agents on the owner's Mac (answers DESIGN open question 4)." This protocol
  runs no agent there; agents on the Mac stay out of the roadmap (synthesis, Conflict resolution 9).
- **dissent** placed the reference machine at 0.4, "app efficiency without energy".

## To be specified

The machine record, the measurement user setup, the anchor drift limit, the CV limit, batch scheduling around the
owner's use of the laptop, ship evidence and the comparability note.

## References

- Synthesis: Consensus rules; Conditions, 0.7 RFC-0024; Conflict resolution 9; Evidence gaps (reference machine).
- Lenses: architecture (RFC-0019 M5 Pro protocol), delivery (RFC-020 Reference machine protocol), product (RFC-0061),
  security (RFC-003), dissent (RFC-0008).
- Prior art: §2 3DMark validation and result browser (same-hardware comparison).
