# RFC-0007: Owner preview

- **Status:** Accepted (2026-11-28, lmark Lead under the owner's delegation; the owner can veto)
- **Version:** lmark/0.1 "First light"
- **Prerequisites:** RFC-0004, RFC-0005
- **Decision:** [2 · Private first-light preview](README.md#decisions-2026-11-28)

## Summary

The owner asked to run Inkling-2-Mini at 256k in omp on task 1 and see the result himself. This RFC starts the
output from its own `lmark.json` in a fresh sandbox and gives him one private URL to the running site and one to
the omp session export. It also defines the 0.1 ship test.

## Motivation

- The owner's first objective, recorded by the lenses: "run inkling 256k in a omp with that prompt and see the
  results myself" (dissent). All five lenses agree it ships first, as an internal, unscored 0.1 (synthesis,
  Consensus).
- The owner's rule "Usable results, not process" and his "STOP BUREAUCRATIZING ... deliver the running thing"
  (dissent, product).
- omp has `--export` (session to HTML) and `anonymize` (architecture, delivery). The preview needs no redaction
  because it is private; publication needs RFC-0018.
- The agent's `install` and `serve` commands are untrusted code. They must not run on the bare host or on the
  owner's Mac, and contestant outputs must never be served under `*.automagik.si`, the passkey identity domain
  (security).

## Specification

### 1. Command

`lmark preview <run-id>`:

1. Creates a fresh preview sandbox in the run’s RFC-0005 mode. For first light use bubblewrap on a fresh workspace copy.
2. Unpacks `artifacts/workspace-final.tar.zst` into `/work`.
3. Reads `/work/lmark.json`. It must parse and hold `install`, `build`, `test`, `serve`, `port` and `entry`
   (RFC-0004 form).
4. Runs `install` with registry access for the jail or through the official container’s npm proxy. Builds from the installed dependencies and serves the local output. The official sandbox restricts outbound connections. The jail records shared networking. `PORT` is set when `port` is 0.
5. Waits until `entry` answers on the port, with a 120 s start-up limit for the preview only. This limit belongs to
   the preview, not to the run: the run has already ended.
6. For the jail, forward its loopback preview to a private owner-accessible address. Use an Incus proxy device for the container. Keep the preview off the public domain.
7. Runs `omp --export <session.jsonl>` on the host and serves the HTML on the same private address under a
   different port, so the session page and the contestant's site do not share an origin.
8. Writes `preview.json` in the run directory and prints the two URLs.

`lmark preview --stop <run-id>` stops the preview and releases its sandbox. Otherwise the preview stays up until a newer run of
the same system replaces it, so the owner can come back to it.

### 2. preview.json

```json
{
  "run": "01-viewer/omp-19.2.1_inkling-2-mini_nvfp4_think-high/1",
  "lmark_json": {"present": true, "valid": true, "missing_keys": []},
  "install": {"exit": 0, "s": 0.0},
  "build": {"exit": 0, "s": 0.0},
  "serve": {"started": true, "entry_status": 200, "s": 0.0},
  "site_url": "http://<private address>:<port>/",
  "session_url": "http://<private address>:<port>/session.html",
  "first_owner_open": null,
  "logs": ["artifacts/preview/install.log", "artifacts/preview/build.log", "artifacts/preview/serve.log"]
}
```

`first_owner_open` is the timestamp of the first request to `site_url`, taken from the preview proxy's access log.

### 3. The 0.1 gate verdict

Conflict resolution 4 lets the app gate (RFC-0008) land in 0.1 or in 0.2. If it does not land in 0.1, the 0.1 gate
verdict is the preview check: `lmark_json.valid`, `install.exit == 0`, `build.exit == 0`, `serve.started`, and
`entry_status == 200`. It is written to `measurements.json` as
`gate = {"version": "preview-check/1", "passed": <bool>, "checks": {...}}`. It is not a score and it is not
RFC-0008's gate.

### 4. First-light label

Show **jailed, unofficial** on the private session page when the builder used bubblewrap. Previewing an output does not change its isolation record or publication eligibility.

### 5. Handing over

The runner prints the two URLs and writes them to `preview.json`. The owner opens a link; he runs no command.
Sending the link to him is the orchestrator's job, not this RFC's.

### 6. The 0.1 ship test

0.1 "First light" ships when all three hold (synthesis, 0.1):

1. A null-agent dry run (RFC-0003, section 12) gives a complete record that passes `lmark validate` and fails the
   gate.
2. One Inkling-2-Mini run of task 1 ends with a valid record: any end state, as long as the record is complete.
3. The owner has opened its output: `first_owner_open` is set, or he says he has.

## What ships it

The three items of section 6, plus `releases/lmark-0.1.md` (RFC-0001).

## Comparability note

0.1 publishes no score. Its completion times compare only under an identical record: task version, harness block,
serving block and hardware (the `time_key` of RFC-0001). The preview does not change the record except for the
`preview` and, in 0.1 only, the `gate` fields.

## Dissent

- **delivery** wants more evidence before 0.1 ships: "0.1 ships when: a null-agent dry run gives a complete record
  that fails the gate with 0; Inkling completes task 1 at least once with a valid record; one API system has run
  once." The synthesis adopts the null-agent run and leaves out the API-system run.
- **dissent** wants first light smaller and sooner: "v0.0 'first light' is Prepare + Build + Record only: Inkling
  on task 1, no score, shipped before any RFC beyond 0001-0003, and the owner opens the output himself." The
  synthesis says its 0.1 is that scope, but 0.1 here holds seven RFCs, including the sandbox, the telemetry and this
  preview.
- **product** names this RFC ("RFC-0008 'Owner preview'") and adds the review of a public winner, which is
  RFC-0034: "The owner reviews the winning viewer's code, brand and security before it goes public."

## Open questions

1. Does RFC-0008 land in 0.1? If yes, section 3 falls away.
2. Which private address the owner's devices use to reach the preview. Host names and addresses are not to appear
   in published files (owner decision 8 covers publication).
3. Whether the preview should also run the agent's `test` command and show its result. It costs little and the
   owner may want it; it is not in the council's scope for 0.1.
4. Whether one API-system run belongs in 0.1 (delivery) or later.

## References

- Synthesis: Consensus (owner's first objective); Conditions, 0.1 RFC-0007 and the 0.1 ship test; Conflict
  resolution 4 (gate placement); Dissent (delivery, dissent, product).
- Lenses: product (RFC-0008 Owner preview); delivery (0.1 ship test); dissent (v0.0 "first light"); security
  (untrusted-output serving, never on the Mac, never under `*.automagik.si`).
- Prior art: §5 row 6 (watchable layer); §5 row 13 (result browser, permalink per run).

## Clarifications (2026-11-29, lmark Lead, from the W3 build)

- **Open question 1** is answered no: RFC-0008 ships in 0.2, so section 3's `preview-check/1` is the 0.1 gate.
- **Open question 2:** the preview binds the build host's tailnet IPv4, read at run time from `tailscale ip -4`
  (`--addr` overrides it; loopback is the fallback). Only loopback, private and tailnet addresses are accepted, never
  a wildcard bind, and no address or host name is written to a repo file. Preview ports are 18100-18199.
- **Record rule.** `lmark preview` replaces only the `preview` and `gate` blocks of `measurements.json`, their
  null-rule entries and `manifest_sha256`; every measured value and comparability key stays as recorded. Preview
  logs go under `artifacts/preview/` and enter the manifest when they close; `preview.json` stays outside the
  manifest because `first_owner_open` is written into it on the first site request. This is the RFC-0002 additive
  path for these two fields only.
- **Network.** Install keeps the jail's shared network (registry access, section 1 step 4). Build and serve run in a
  private network namespace; a unix-socket bridge carries only the serve port to the host proxy, so a wildcard bind
  by the contestant's server stays inside its jail.
- **Lifetime.** One open preview per system: a new preview of the same system stops the previous one. A repeat of
  the same run moves its earlier preview logs under `superseded/`. The long-lived part runs as an hc terminal named
  `lmp-*`.
