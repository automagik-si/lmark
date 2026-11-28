# RFC-0015: Integrity scan v1

- **Status:** Draft (stub)
- **Version:** lmark/0.3 "Probes and integrity"
- **Prerequisites:** RFC-0002, RFC-0005

## Summary

Detect cheating from evidence the agent cannot edit. Hard flags score 0 and are published; soft flags go to the
judge.

## Scope (council)

"Hard flags score 0 and are published; soft flags go to the judge. Hard flags cover file access and network
attempts audited from outside the container (not from the agent-writable session log), banned dependencies,
hard-coded fixture values, model swaps and self-identifying watermarks. It ships when an adversarial agent and a
null build are both caught." (Synthesis, 0.3.)

Lens detail to carry into the full RFC:

- Security: the DESIGN.md:104-105 scan reads omp's own session log, which lives in an agent-writable path, and it
  misses reads done by scripts the agent writes and runs.
- Security, architecture and delivery: the integrity rate is published per system.
- RFC-0005 already logs refused connections outside the container. File-access auditing inside the container is new
  here.
- The judge arrives in 0.5 (RFC-0020). Until then soft flags are recorded but not judged.

## Dissent

The lenses placed the scan from 0.3 to 0.9:

- **product** at 0.3: "RFC-0021 'Integrity scan v1': trajectory and workspace flags for banned dependencies, network
  use outside the allowlist, reads outside the workspace and fixture values hard-coded in the output."
- **security** at 0.7, after its tamper-evident record: "Hard flags (score 0, published): reads outside the
  workspace (from file-access auditing inside the container, not from the agent's own log), network attempts
  outside the allowlist, banned dependencies, model swaps found in the RFC-002 record, self-identifying watermarks
  in the output."
- **delivery** at 0.8 and **architecture** at 0.8-0.9 ("RFC-0024 Trajectory scanner: hard flags score 0, soft flags
  go to the judge, the integrity rate is published").
- **dissent** at 0.9 ("RFC-0014 trajectory scan and hidden siblings").

## To be specified

The flag list with detection rules, the audit mechanism, the adversarial-agent test, how a hard flag enters the
score file, ship evidence and the comparability note.

## References

- Synthesis: Consensus, item (i); Conditions, 0.3 RFC-0015.
- Lenses: security (RFC-007 Integrity scanner), product (RFC-0021), architecture (RFC-0024), delivery (RFC-023),
  dissent (RFC-0014).
- Prior art: §1b FrontierCode scanner and `harbor analyze`; §4 Terminal-Bench, Vals, Berkeley RDI; §5 row 10;
  §6 pitfall 9.
