# RFC-0018: Publication privacy scrub

- **Status:** Draft (stub)
- **Version:** lmark/0.4 "Record and privacy" (no score change)
- **Prerequisites:** RFC-0002
- **Decision:** [8 · Public host aliases](README.md#decisions-2026-11-28)

## Summary

Nothing leaves for a public page until a scan that fails closed has passed it.

## Scope (council)

"Fails closed (privacy-scan.sh exits 0 on findings; this must not); scans for home paths, host names, LAN and
tailnet addresses, terminal ids, the git identity, the private company name and secret-shaped strings; uses omp
anonymize." (Synthesis, 0.4.)

Lens detail to carry into the full RFC:

- Security: result.json records `"build": "bench-host"`, and session replays and time-lapses would show home paths, hc
  terminal ids, LAN addresses and the git identity. The company name may appear only on one line of a privacy page.
- Replace internal hostnames with stable role aliases such as `build-01` and `inference-01`. Release the reproducible hardware and software configuration. Keep the alias map private.
- Architecture: agents run as the owner's user and the profile loads host skills, so replays can expose private
  context.
- Scope covers session replays, time-lapses, screenshots, videos and the public result files.
- Require RFC-0005 official container eligibility for any published number. Reject jailed and legacy bare-host runs. Verify brand clearance for external media under RFC-0004.

## Dissent

- **security** placed it at 0.6 (its RFC-006), after the judge and arena. The synthesis moves it to 0.4, before
  anything public.

## To be specified

The pattern list, alias substitution and checks for leaked private names in media, the exit codes, how `omp
anonymize` is applied, ship evidence and the comparability note.

## References

- Synthesis: Conditions, 0.4 RFC-0018; owner decision 8.
- Lenses: security (RFC-006 Publication privacy scrub; Key evidence on published names), architecture (Risks on
  public replays), delivery (Key evidence on `omp anonymize`).
