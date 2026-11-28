# W3 RFC-0007 owner preview

Branch `feat/preview-go`, 2026-11-28. Worker used Codex `gpt-6.2-sol` with high effort and the default service tier. The turn metadata identifies the model and effort, and the Codex configuration selects the default tier.

## Implementation

- `lmark preview [--addr IP] <run-id>` validates a completed record, opens a fresh Bubblewrap workspace from `artifacts/workspace-final.tar.zst`, and parses all six RFC-0004 keys. It runs install, build and serve in order and checks the configured entry within a 120-second startup budget. `port: 0` sets `PORT` in the jailed serve command.
- An independent `lmp-*` Herdr terminal owns the site proxy, session server and jailed process. The host listens on the requested private IP or runtime Tailscale IPv4, with a loopback fallback, and holds free listeners in the 18100–18199 range. The site and session use separate ports. A stopped preview releases both listeners and its fresh jail. A later preview start in the same system stops its predecessor.
- The worker exports the recorded main OMP session on the host using `omp --export <absolute-input> <absolute-output>` and adds a visible **jailed, unofficial** label. Null runs record `session_url: null` and the reason.
- `preview.json` contains the terminal, probe results, URLs, log paths and first owner-open timestamp. The first row in the site proxy's access log supplies that timestamp. Readiness requests go directly to the jailed loopback bridge. The session endpoint uses its own handler.
- The preview verdict populates the `preview-check/1` gate and preview result in `measurements.json`. The updated schema accepts those objects and the legacy null fields.

## Verification

`CGO_ENABLED=0 go build -o bin/ ./cmd/...`, `gofmt -l .` (empty), `go vet ./...`, `go test -count=1 ./...`, `go test -race -count=1 ./internal/preview` and `git diff --check` all exited 0. Unit tests cover config validation, every gate predicate, the private address and port rules, and the first-open timestamp.

### Recorded null run

```text
$ bin/lmark validate 01-viewer/null/5
check 1 schema: ok
check 2 manifest: ok
check 3 keys: ok
check 4 null rule: ok
check 5 first-light label: ok
check 6 official rule: ok

$ bin/lmark preview 01-viewer/null/5
Session: null agent has no omp session
lmark: preview gate failed: workspace has no lmark.json
```

The preview exited 1. Repeating `bin/lmark validate 01-viewer/null/5` exited 0 with all six checks passing. The persisted config result had `present: false` and `valid: false`. The persisted `preview-check/1` gate had `passed: false`, and `session_url` and `first_owner_open` were null. `bin/lmark preview --stop 01-viewer/null/5` exited 0.

### Synthetic static workspace

Used a separate temporary run store and jail root. The hand-made archive for `00-smoke/w3-preview-fixture/1` contained a source HTML file and `lmark.json`. Install wrote a marker, build read it and produced `index.html`, and Python's static server bound jailed loopback using `PORT`. The required `test` command deliberately exited 99 if called. The fixture used read-only metadata copied from an existing smoke record and a synthetic OMP JSONL session, with a new manifest for the fixture artifacts.

```text
$ bin/lmark preview --addr 127.0.0.1 00-smoke/w3-preview-fixture/1
Site: http://127.0.0.1:18100/
Session: http://127.0.0.1:18101/session.html

$ jq -e '.gate.passed' "$run/measurements.json"
true
$ jq -e '.first_owner_open == null' "$run/preview.json"
true
$ curl --noproxy '*' -fsS "$session"
[HTML contained the visible jailed, unofficial label]
$ jq -e '.first_owner_open == null' "$run/preview.json"
true
$ curl --noproxy '*' -fsS "$site"
<!doctype html><title>W3 preview</title><h1>W3 preview works</h1>
$ jq -e --slurpfile access "$run/artifacts/preview/access.log" '.first_owner_open == $access[0].time and .first_owner_open != null' "$run/preview.json"
true

$ bin/lmark preview --stop 00-smoke/w3-preview-fixture/1
$ hc get "$terminal" --json | jq '{state,exit_code}'
{
  "state": "finished",
  "exit_code": 0
}
$ jq -r '.files[] | select(.kind == "preview-log").path' "$run/manifest.json"
artifacts/preview/install.log
artifacts/preview/build.log
artifacts/preview/serve.log
artifacts/preview/access.log
```

`bin/lmark validate 00-smoke/w3-preview-fixture/1` exited 0 with six passes before preview, while live and after stop. Both URLs returned curl exit 7 after stop, and the temporary jail root was empty. The access log recorded a `GET /` with status 200 as its first row. The test harness exited 0.

A follow-up opened fixture `/1` again, then started `bin/lmark preview 00-smoke/w3-preview-fixture/2` with no address flag. Herdr reported the first worker finished with exit 0. The second URL used the default address and served its configured `/index.html` with a fixed inner port and an unset `PORT`. Stopping `/1` left `/2` serving. Stopping `/2` emptied the fixture jail root, and both records validated.

## RFC disagreements and implementation choices

1. RFC-0002 calls measurements immutable, while RFC-0007 directs preview and gate additions after recording. Preview replaces those blocks, their null-rule entries and the manifest digest. The remaining measured values and comparability keys stay intact. Immutable preview logs enter the manifest when the preview starts. The active serve and access logs enter when the terminal closes them. This keeps validation meaningful while those files are growing. The mutable `preview.json` lives beside the manifest. The measurement snapshot captures the first-open timestamp at shutdown, while `preview.json` updates on the first logged site request.
2. The preview retains the shared first-light network for install. Build and serve use separate Bubblewrap network namespaces. A Unix-socket bridge forwards only the inner TCP loopback port to the host reverse proxy. This keeps a contestant server's wildcard bind inside its jail and lets build run offline. The recorded build-time isolation fields are preserved.
3. The registry keeps one open preview per system. A new start for that system closes the previous preview before preparing a fresh workspace. A repeat of the same run moves its previous logs under `superseded/`.

## Open issues

- This covers the first-light Bubblewrap mode. The future Incus mode will need its own lifecycle and proxy device.
- A forced kill can leave the transient jail directory behind and leave the live logs unsealed. Normal stop, replacement and graceful exit seal the logs and remove the jail.
- The RFC's real Inkling task run and owner-open ship evidence sit outside W3. This worker ran both preview checks using existing metadata and a synthetic session, without calling inference. The task's `test` phase remains outside the preview.
