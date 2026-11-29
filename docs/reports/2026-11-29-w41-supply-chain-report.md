# W41 supply-chain build and relay timing

Implemented on `feat/supply-chain` from `052b465`. Implementation and test commits are `7274a0a`, `0e49de3`, `21f1425` and `392ada4`. W41 ran Codex `gpt-6.2-sol`, high effort, fast tier.

## Runner and verifier

- `lmark go --supply-chain` and `lmark prepare --supply-chain` opt into the private agent network and audit collection. The flag defaults to false. `lmark run` reads the prepared run's policy. Bubblewrap provides private loopback with two run-owned forwarders for the model relay and npm proxy. The controller reads the worker's kernel namespace and route table before releasing the worker. The flag adds the network policy to the time key.
- The proxy allows package metadata and tarball GET and HEAD requests to the pinned npm registry over verified TLS. It checks each redirect and refuses credentials, tunnels, writes and arbitrary destinations. It keeps private sequenced JSONL with explicit outcomes, byte counts, digests, redirect links and observer totals alongside the existing disposition log. Verified tarballs and full metadata used for provenance remain private and are bound by the run manifest or a checksummed derived verifier bundle.
- The verifier starts with a fresh npm cache and removes submitted dependency trees before install. It checks npm v2/v3 lock sources, hashes, required dependency edges, installed identities and the strongest observed SRI digest. It accepts a verified empty graph with zero fetches. Yarn, pnpm and Bun locks produce a named unverified result. The installer stops before the public and swapped builds clone its post-install tree. The controller verifies each phase's network namespace before releasing the command.
- Provenance records package-level 404s, verified lifecycle declarations and names first published from zero to strictly less than 30 days before `t0`. A version or tarball 404 needs a contemporaneous package-level check. The verifier records observed npm shell executions matched to the verified manifest and script digest. Integrity retains the private evidence, and the judge view projects the three soft rules to neutral side-local handles.

## Host evidence

The baseline and both branch null runs exited with code 0, were charged to the system, and passed all six record checks. The branch flag-off record matched pinned main's shared-network mode, system key and config key. The toolchain digest includes the runner binary, so time keys across the main and branch builds differ. The branch flag-on record selected the private network cohort. Both shared-network checks used a loopback registry ping fixture. The temporary baseline build at `052b465` had only the fixture URL override added to its sandbox check.

The flag-on null retained a verified host-side network receipt with only `lo`, zero IPv4 routes, local IPv6 routes and zero abstract sockets. The sandbox check observed the documentation address as unreachable and an unapproved loopback port as refused. The registry observer closed complete with zero agent requests, and the syscall observer reported zero tree, file and network drops.

Go tests covered denied credentials and redirects, incomplete provenance, package and version 404s, upstream outages and the exact 30-day boundary. Host Bubblewrap tests ran `npm ci` against the TLS fixture, matched an observed `postinstall` exec to its verified tarball manifest, and built two offline copies with their respective fixtures and the same installed tree. The empty graph produced zero registry rows, a changed lock and bad integrity produced measured failures, and a registry outage produced an unverified install. Unit tests also cover unsupported locks, the soft-only integrity verdict and the side-local judge projection.

Private evidence is under `/tmp/lmark-w41-null.fh5NN6/` in `base-host.log`, `null-host.log`, `null-comparison.json`, `final-off/runs/`, `final-on/runs/` and `verifier-host.log`.

## Relay and repository checks

`TestSSEStream` releases the upstream response in stages as the client reads the headers and each event. It checks telemetry against those release boundaries with event-log rounding. All 20 repetitions passed with `nice -n 15 go test -v -count=20 -run '^TestSSEStream$' ./cmd/lmark-relay`; one-minute host load was 20.37. A temporary relay variant that held the response until upstream EOF failed at the client's read deadline. See `sse-20.log` and `mutant.log` in the private evidence directory.

Go 1.26.9 ran with `GOTOOLCHAIN=local`, `GOPROXY=off` and `GOSUMDB=off`. The static `CGO_ENABLED=0 go build -o bin/ ./cmd/...`, `go vet ./...` and `go test -count=1 ./...` all exited 0 under `nice -n 15`. `gofmt -l .` printed no paths and `git diff --check 052b465 HEAD` passed. Go emitted a nonfatal read-only module stat-cache warning. Full output is in `go-final.log`.

## Remaining acceptance evidence

RFC-0029's timed-jail acceptance still needs the agreed smoke run with the real harness, relay and npm registry. Production smoke should verify the actual registry route and refusal evidence, lifecycle attribution, and the complete public and swapped fixture build, serve and browser pass. Observed lifecycle matching currently covers verifier-side npm shell execution; timed lifecycle execution attribution still needs evidence. The controller ordering and pinned TLS route were exercised with local fixtures. A live mirror would require an explicitly approved registry and redirect pin plus a trusted certificate chain.

Official qualification still needs equivalent disposable-container evidence and an RFC-0018-cleared derivative. The narrow fixture proof and null records are jailed, unofficial and private. No scope or policy disagreement with RFC-0029 arose; the remaining smoke and container evidence are release criteria.
