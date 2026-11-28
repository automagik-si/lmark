# serving/

`inkling-relay.py` is the relay that omp's jail uses to reach the engine. It listens on 127.0.0.1:18000 on bench-host
and forwards to 127.0.0.1:8000 inside the gpu-workbench container, through one `incus exec` pump per connection.

It is a copy of `gpu-workbench/inkling-relay.py` with the same byte path, plus the telemetry that RFC-0006 needs:

- a JSONL log with one line per event: relay start and stop, connection open and close, and one record per HTTP
  request (start, first response byte, first body byte, end, body bytes, status, response id, and the engine's
  usage numbers from the stream);
- `drop` and `abort` events for connections that closed with a response in flight. It is a `drop` when the server,
  the pump or the relay ended the connection, and an `abort` when the client did;
- a 128-byte memory-mapped stats file with connections, requests, drops, aborts, bytes each way and last activity,
  which `telemetry.progress()` reads;
- on SIGTERM, a logged shutdown, with every open connection closed and logged. A restarted relay records the
  previous instance's counters in its `relay_start` line.

Request and response bodies are never logged. The relay scans only the first 1 KiB of each response, for the
response id, and the last 4 KiB, for the usage numbers.

```
inkling-relay.py [listen_port] [target_port] [--log PATH] [--stats PATH] [--upstream-tcp HOST:PORT]
```

| Option | Environment | Default |
|---|---|---|
| `--log` | `INKLING_RELAY_LOG` | `$XDG_STATE_HOME/inkling-relay/relay.jsonl` (`-` disables) |
| `--stats` | `INKLING_RELAY_STATS` | `relay.stats` next to the log (`-` disables) |
| `--upstream-tcp` | `INKLING_RELAY_UPSTREAM_TCP` | none: incus exec. Set it to connect straight to HOST:PORT, for tests. |

The log grows by about 400 bytes per model request. Nothing rotates it. telemetry copies only the part written
during a run, so the log can be moved aside between runs.

## Switching the `inkling-relay` unit

The running unit is a transient `systemd-run` unit that runs the old relay. Switch it between runs, never during
one: stopping the relay ends omp's open connection.

```sh
systemctl --user stop inkling-relay
systemd-run --user --unit=inkling-relay -p Restart=on-failure \
  /usr/bin/python3 ~/lmark/serving/inkling-relay.py 18000 8000 \
  --log /home/user/.local/state/inkling-relay/relay.jsonl \
  --stats /home/user/.local/state/inkling-relay/relay.stats
```

The path assumes feat/telemetry is merged into the main checkout. Before the merge, use the worktree's copy at
`.claude/worktrees/feat-telemetry/serving/inkling-relay.py`.

If `systemd-run` reports that the unit already exists, run `systemctl --user reset-failed inkling-relay` and retry.

To go back, run the same two commands with the old path and no options.

To check the switch, run `curl -s 127.0.0.1:18000/v1/models`. A `relay_start` line then appears at the top of the
log, and an `open`/`req`/`close` set follows it.
