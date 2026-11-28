# RFC-0035: Hidden sibling prompts and contamination policy

- **Status:** Draft (stub)
- **Version:** lmark/1.x (additive, stays comparable with 1.0)
- **Prerequisites:** RFC-0015

## Summary

Once the prompt and the winning site are public, later systems can find them. Score hidden siblings of the task,
rotate hidden material, and publish the gap between public and hidden scores.

## Scope (council)

"Hidden sibling prompts and a contamination policy, tracking the public-vs-hidden gap." (Synthesis, 1.x.)

Lens detail to carry into the full RFC:

- Security: "After the first publication, agents can find earlier winners with web search, so build-time web search
  stays off." "Keep and rotate hidden result sets, probe names and self-use questions; publish the gap between
  public and hidden scores." "Each rotation is versioned."
- RFC-0004 keeps the hidden set hash outside `task_version`, so the hidden set can rotate without a task change.

## Dissent

- **dissent** wants this before launch: "0.9 integrity (RFC-0014 trajectory scan and hidden siblings; RFC-0015
  contamination policy for the public prompt and the winning site)." Its reason: "The prompt is public and the
  winning viewer goes live at lmark.automagik.si, so later systems can see or copy the answer and task 1
  saturates."

## To be specified

How siblings are generated, the rotation schedule, the gap statistic, ship evidence and the comparability note.

## References

- Synthesis: Conditions, 1.x RFC-0035.
- Lenses: security (RFC-011 Hidden variants and contamination), architecture (RFC-0026), delivery (RFC-028),
  dissent (RFC-0014, RFC-0015).
- Prior art: §1a saturation and contamination; §3 ARC-AGI-3 splits; §5 row 12.
