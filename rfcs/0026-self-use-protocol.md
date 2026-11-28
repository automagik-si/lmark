# RFC-0026: Self-use protocol

- **Status:** Draft (stub)
- **Version:** lmark/0.8 "Self-use"
- **Prerequisites:** RFC-0005, RFC-0012, RFC-0021

## Summary

The owner decided that the model uses what it built. A fresh session of the same system gets only the running
output and five hidden questions, through the same browser tool for every system.

## Scope (council)

"A fresh session in a separate container that can reach only the served output; the same pinned browser tool for
every system, with an accessibility-tree path for text-only models such as Inkling; five hidden questions rotated
each pass; modality recorded; epsilon floor applied." (Synthesis, 0.8.)

Lens detail to carry into the full RFC:

- The owner's decision "The model plays its own game (for an app: uses it)" is fixed.
- Security: omp's default tools include bash, read, grep, glob and eval with browser helpers, so without a tool
  restriction the self-use agent can read the source instead of using the interface. "The self-use session gets
  browser tools only."
- Delivery: "Never the owner's Chrome through omp's browser relay."
- Inkling is served text-only (`--language-model-only`, `input: [text]`). AA-3D found that looking at one's own
  render early tracks Elo (Spearman 0.82).
- Architecture: self-use then measures the system's browsing ability as much as the output's quality.
- The epsilon floor (RFC-0014) keeps a failed self-use from zeroing the score.
- The five self-use questions are listed as "still to make" in the task README.

## Comparability (security lens)

"Self-use scores before it are void."

## Dissent

The lenses placed self-use from 0.6 to 0.8:

- **architecture** at 0.6-0.7, **delivery** and **product** at 0.6, **dissent** at 0.7 ("declared tool access,
  text-only systems flagged"), **security** at 0.8 ("Spec 0.8, RFC-008 Self-use sandbox"). The synthesis takes 0.8.

## To be specified

The browser tool and its accessibility-tree path, the question set and rotation, the answer checker, measures
(success, turns, time), modality recording, ship evidence and the comparability note.

## References

- Synthesis: Conditions, 0.8 RFC-0026.
- Lenses: security (RFC-008 Self-use sandbox), delivery (RFC-019), product (RFC-0050), architecture (RFC-0020),
  dissent (RFC-0012).
- Prior art: §1c AA-3D (self-inspection tracks Elo; pinned headless Chromium); §4 GDPval (visual self-inspection).
