# RFC-0029: Supply chain

- **Status:** Draft (stub)
- **Version:** lmark/0.9 "Repeats, roster, composite"
- **Prerequisites:** RFC-0005

## Summary

The agent picks its own npm packages. Their install scripts and names are a risk to the hosts and to the score, so
installs go through a logging proxy, a lockfile is required, and risky packages are flagged.

## Scope (council)

"npm through the logging proxy; lockfile required; the scoring rebuild runs only in the sandbox; packages with
install scripts or very recent first releases get a soft flag." (Synthesis, 0.9.)

Lens detail to carry into the full RFC:

- Security: install scripts run on the build host today; a weak model can pick a hallucinated name that someone has
  registered (slopsquatting); the scoring rebuild runs the agent's install, build and serve commands a second time.
- The logging npm proxy itself is already needed from 0.1 (RFC-0005) and the network policy from the prompt fixes
  (RFC-0004). This RFC adds the policy and the flags.

## Dissent

No lens disagreed with this scope.

## To be specified

The proxy and its log format, the lockfile rule, the "very recent first release" threshold, how flags reach RFC-0015
and the judge, ship evidence and the comparability note.

## References

- Synthesis: Conditions, 0.9 RFC-0029.
- Lenses: security (RFC-009 Supply chain and spending caps; Risks on the supply chain).
