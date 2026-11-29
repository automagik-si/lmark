# cmd/lmark-relay: the logging relay

`lmark-relay` is the Go port of `ops-notes/gpu-workbench/inkling-relay.py`. It listens on the same address, 127.0.0.1:18000. For every connection it starts the same pump (`incus exec -T gpu-host-os:gpu-workbench --project arcak-svc -- python3 -u -c <PUMP>`), and the PUMP string inside the container is byte for byte the Python relay's. It adds two things:

- a JSONL log;
- a 128-byte stats file that `internal/telemetry` reads for `Progress()`.

By default the relay forwards each chunk as it arrives, writes the event log from a separate goroutine and retains no body blobs. Only the first 1 KiB and the last 4 KiB of each response body are scanned, for the response id, the usage numbers and the finish reason.

```
lmark-relay [listen_port] [target_port] [--log PATH] [--stats PATH] [--upstream-tcp HOST:PORT]
            [--incus-target REMOTE:INSTANCE] [--incus-project PROJECT]
```

| Option | Default |
|---|---|
| `listen_port` | 18000, always on 127.0.0.1 (0 picks a free port) |
| `target_port` | 8000, the engine port inside the container |
| `--log`, `LMARK_RELAY_LOG` | `$XDG_STATE_HOME/inkling-relay/relay.jsonl` (`~/.local/state/…`); `-` disables |
| `--stats`, `LMARK_RELAY_STATS` | `relay.stats` next to the log; `-` disables |
| `--upstream-tcp`, `LMARK_RELAY_UPSTREAM_TCP` | unset (incus exec); `HOST:PORT` connects straight to a server (tests) |
| `--incus-target`, `--incus-project` | `gpu-host-os:gpu-workbench`, `arcak-svc` |

On SIGTERM or SIGINT the relay:

1. logs `relay_stopping` and stops accepting;
2. closes every open connection, logging a response still in flight as a relay-side drop;
3. gives the connections up to 3 s to log their close;
4. logs `relay_stop` and exits 0.

If the log file is moved aside, the relay reopens the path within a second.

## Private per-run capture

`lmark prepare --record` and `lmark go --record` pass `--record-root DIR --record-run RUN` to the run's relay. The relay retains the HTTP entity bytes and allowlisted metadata in the private run store. Capture uses synchronous body writes and durable producer receipts, so it changes the timing protocol. The metadata log and stats remain available to their existing readers.

## Log events

Every line starts with `"ev"` and `"t"`: epoch seconds on the build host, 4 decimals.

| `ev` | Fields |
|---|---|
| `relay_start` | `pid`, `version` (`go-1`), `listen`, `target`, `prev`. `prev` comes from the previous relay's stats file: `pid`, `alive`, `conns_active`, `drops_total`, `reqs_total`, `last_down_ms`; null the first time. |
| `open` | `c` (connection number), `peer` (client port), `active` |
| `req` | One HTTP request, logged when its response ends. Fields: `c`, `n`, `method`, `path`, `status`, and the times `t_start` (first request byte), `t_sent` (last request byte), `t_resp` (response head), `t_first_body` (first response body byte), `t_end`. Then `req_body`, `resp_body` (body bytes), `complete`, and when present `id`, `usage{prompt_tokens, completion_tokens, cached_tokens, reasoning_tokens, total_tokens}`, `finish_reason`, `sse_done`. |
| `close` | `c`, `how`, `side`, `mid_response`, `reqs`, `up`, `down` (bytes), `dur_s`, `pump_rc`, `active`, `unparsed` |
| `drop` / `abort` | A connection closed with a response in flight. Fields: `c`, `side`, `how`, `pump_rc`, and `req` (the partial request record). It is a `drop` when the server, the pump or the relay ended the connection, and an `abort` when the client did. |
| `unparsed` | `c`, `dir` (`req` or `resp`), `why`. The framer gave up on a direction; bytes keep flowing. |
| `pump_error` | `c`, `err`. The pump or the TCP upstream could not start. |
| `relay_stopping`, `relay_stop` | `active` |

`how` names what ended the connection first: `up-eof` or `client-error` (side client), `down-eof`, `server-error` or `pump-failed` (side server), or `relay-shutdown` (side relay). `pump_rc` is the pump's exit status, minus the signal number when it was killed, and null with `--upstream-tcp`.

This vLLM build sends the response head when a request arrives, before prefill. So `t_first_body`, the first SSE chunk, is the end of prefill, and `t_resp` is not. The telemetry split uses `t_first_body`.

## Stats file

The stats file holds 16 little-endian uint64 slots, magic `LMRELAY1`, as laid out in `internal/telemetry/relaystats.go`: pid, start, connections total and active, requests, drops, aborts, bytes up and down, last-activity times, and the update time. The relay maps it shared and updates it with atomic adds. Readers use `telemetry.ReadRelayStats`.

## Switching the `inkling-relay` unit (the lead, between runs)

Stopping the relay ends any open connection, so do this only when no run is going.

```sh
cd ~/lmark && CGO_ENABLED=0 go build -o bin/lmark-relay ./cmd/lmark-relay
systemctl --user stop inkling-relay
systemctl --user reset-failed inkling-relay 2>/dev/null || true
systemd-run --user --unit=inkling-relay -p Restart=on-failure -p KillMode=mixed \
  ~/lmark/bin/lmark-relay 18000 8000 \
  --log /home/user/.local/state/inkling-relay/relay.jsonl \
  --stats /home/user/.local/state/inkling-relay/relay.stats
curl -s 127.0.0.1:18000/v1/models   # then: a relay_start line with "version":"go-1", then open/req/close
```

`KillMode=mixed` sends SIGTERM to the relay alone, so the relay ends its connections itself and logs them as relay-side. With the default `control-group`, the pumps would get SIGTERM at the same moment, and responses in flight would be logged as server drops.

To roll back:

```sh
systemctl --user stop inkling-relay
systemctl --user reset-failed inkling-relay 2>/dev/null || true
systemd-run --user --unit=inkling-relay -p Restart=on-failure \
  /usr/bin/python3 ~/ops-notes/gpu-workbench/inkling-relay.py 18000 8000
```
