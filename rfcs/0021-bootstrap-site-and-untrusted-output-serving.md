# RFC-0021: Bootstrap site and untrusted-output serving

- **Status:** Draft (stub)
- **Version:** lmark/0.6 "Arena alpha"
- **Prerequisites:** RFC-0018

## Summary

A minimal site that lmark owns hosts the arena, so the arena no longer depends on a task-1 output. Contestant
outputs are served from their own domain, sandboxed, never under `*.automagik.si`.

## Scope (council)

"A minimal lmark-owned page hosts the arena; contestant outputs live on their own registrable domain in sandboxed
iframes (no allow-same-origin) with a strict CSP, never under *.automagik.si." (Synthesis, 0.6.)

It removes the circularity in DESIGN.md (synthesis, item j): "the arena is a task-1 deliverable, and the winning
viewer becomes the site that hosts the arena."

Lens detail to carry into the full RFC:

- The owner's decision that the public site is `lmark.automagik.si` is fixed. This RFC concerns what runs there
  before a viewer is adopted (RFC-0034), and where contestant outputs are served.
- Security: the passkey rp id is `automagik.si` for every Automagik sign-in, and "nothing we do not control should
  live under automagik.si". Outputs go in `iframe sandbox="allow-scripts"` without `allow-same-origin`.
- Security: lmark builds outputs in the sandbox and serves only the static result with its own server.
- Architecture: an adoption rule and a schema-compatibility contract for the adopted viewer (RFC-0004 section 2,
  RFC-0034).

## Dissent

- **architecture** wanted the bootstrap site two versions earlier: "0.4, blind judge and first public site ...
  RFC-0016 Bootstrap site: lmark.automagik.si serves a minimal lmark-made page until a task-1 output is adopted, with
  an adoption rule and a schema-compatibility contract for the adopted viewer". The synthesis lists "a bootstrap
  lmark-made site in 0.4 before the arena" as architecture's dissent.
- **product** leaves hosting to the owner: "Hosting is an owner decision: a minimal page made by the team, or the
  leading viewer."
- **dissent**: "hosted on a minimal lmark-owned viewer, never a contestant's output".

## To be specified

The bootstrap page's scope, the output domain and its registration, the iframe and CSP policy, the static server,
ship evidence and the comparability note.

## References

- Synthesis: Consensus, item (j); Conditions, 0.6 RFC-0021; Dissent (architecture); Conflict resolution 6.
- Lenses: security (RFC-003 Untrusted-output serving and reference-machine isolation), architecture (RFC-0016),
  product (RFC-0070 hosting), dissent (0.6 arena).
