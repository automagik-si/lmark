# RFC-0034: Public-site adoption

- **Status:** Draft (stub)
- **Version:** lmark/1.0 "Public launch"
- **Prerequisites:** RFC-0021, RFC-0031

## Summary

Task 1 is the lmark viewer, and the public site is `lmark.automagik.si` (both owner decisions). This RFC sets the
checks a winning viewer passes before it replaces the bootstrap site there.

## Scope (council)

"Before the winning viewer goes public, a human reviews its code, dependencies, CSP and brand fidelity; it carries no
contestant sign-in or arena logic, shows no bias toward its own family, and is correct on the real result set."
(Synthesis, 1.0.)

Lens detail to carry into the full RFC:

- The adopted viewer reads the public result schema `lmark-result/1` (RFC-0004 section 2). Architecture: an adopted
  site frozen to one schema either breaks or must be maintained as the schema grows, so it needs a
  schema-compatibility contract.
- Security: "nothing we do not control should live under automagik.si" (from the owner's identity direction, as the
  security lens cites it). Arena and sign-in stay on lmark's own code (RFC-0021, RFC-0022).
- Fixture data is never shown as results (product).

## Dissent

- **dissent**: "Putting the winning viewer live at lmark.automagik.si lets later systems copy it." (Contamination is
  RFC-0035.)
- **product** names who reviews: "The owner reviews the winning viewer's code, brand and security before it goes
  public."

## To be specified

The review checklist, who signs it off, the family-bias check, the schema-compatibility contract, how a newer
winner replaces the site, ship evidence and the comparability note.

## References

- Synthesis: Consensus, item (j); Conditions, 1.0 RFC-0034; Dissent (dissent, product).
- Lenses: security (RFC-010 Public-site adoption), product (RFC-0091), delivery (RFC-016 Site adoption),
  architecture (Risks on coupling).
