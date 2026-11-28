#!/usr/bin/env python3
"""TCP-over-stdio relay with telemetry: 127.0.0.1:18000 on bench-host -> 127.0.0.1:8000 inside the gpu-workbench container.

Copy of gpu-workbench/inkling-relay.py (2026-11-28) with logging added for lmark (RFC-0006). The byte path is the
same: each accepted connection starts `incus exec -T gpu-host-os:gpu-workbench --project arcak-svc -- python3 -c <PUMP>`
and pumps bytes both ways through its stdin/stdout, every chunk written and drained as it arrives, either side
closing closes the other.

Added, none of it on the byte path's critical section beyond counting:
- A JSONL log (one line per event): relay start and stop, connection open and close, one record per HTTP request
  (start, first response byte, first body byte, end, bytes each way, status, response id, usage numbers the engine
  put in the response), and every connection that closed while a response was still in flight: `drop` when the
  server, the pump or the relay ended it, `abort` when the client did. Request and response bodies are never logged.
- A 128-byte stats file (memory-mapped, little-endian uint64 slots, layout in STATS_FIELDS) that a reader can
  pread at any time: connections, requests, drops, aborts, bytes up and down, last activity.

Usage: inkling-relay.py [listen_port] [target_port] [--log PATH] [--stats PATH] [--upstream-tcp HOST:PORT]
  --log / INKLING_RELAY_LOG      JSONL log path (default $XDG_STATE_HOME/inkling-relay/relay.jsonl); "-" disables it
  --stats / INKLING_RELAY_STATS  stats file path (default next to the log, relay.stats); "-" disables it
  --upstream-tcp HOST:PORT       connect straight to HOST:PORT instead of incus exec (tests and local use)
"""
import asyncio
import json
import mmap
import os
import re
import signal
import socket
import struct
import sys
import time

RELAY_VERSION = "2"

# Runs inside the container: connect to the server, copy stdin -> socket and socket -> stdout, unbuffered.
PUMP = r'''
import os, socket, sys, threading
s = socket.create_connection(("127.0.0.1", %d))
s.setsockopt(socket.IPPROTO_TCP, socket.TCP_NODELAY, 1)
def up():
    try:
        while True:
            b = os.read(0, 65536)
            if not b:
                break
            s.sendall(b)
    except OSError:
        pass
    try:
        s.shutdown(socket.SHUT_WR)
    except OSError:
        pass
t = threading.Thread(target=up, daemon=True)
t.start()
try:
    while True:
        b = s.recv(65536)
        if not b:
            break
        os.write(1, b)
except OSError:
    pass
os._exit(0)
'''

STATS_MAGIC = b"IRLYSTA1"
STATS_FIELDS = ("magic", "pid", "start_ms", "conns_total", "conns_active", "reqs_total", "drops_total",
                "aborts_total", "bytes_up", "bytes_down", "last_up_ms", "last_down_ms", "updated_ms",
                "reserved13", "reserved14", "reserved15")
STATS_SIZE = 8 * len(STATS_FIELDS)
SLOT = {name: i * 8 for i, name in enumerate(STATS_FIELDS)}


def parse_args(argv):
    pos, opts = [], {}
    i = 0
    while i < len(argv):
        a = argv[i]
        if a in ("--log", "--stats", "--upstream-tcp"):
            if i + 1 >= len(argv):
                sys.exit(f"{a} needs a value")
            opts[a[2:]] = argv[i + 1]
            i += 2
            continue
        if a.startswith("--") and "=" in a:
            k, v = a[2:].split("=", 1)
            opts[k] = v
            i += 1
            continue
        pos.append(a)
        i += 1
    listen = int(pos[0]) if len(pos) > 0 else 18000
    target = int(pos[1]) if len(pos) > 1 else 8000
    state = os.environ.get("XDG_STATE_HOME") or os.path.join(os.path.expanduser("~"), ".local", "state")
    log = opts.get("log") or os.environ.get("INKLING_RELAY_LOG") or os.path.join(state, "inkling-relay", "relay.jsonl")
    stats_default = os.path.join(os.path.dirname(log) if log != "-" else os.path.join(state, "inkling-relay"),
                                 "relay.stats")
    stats = opts.get("stats") or os.environ.get("INKLING_RELAY_STATS") or stats_default
    upstream = opts.get("upstream-tcp") or os.environ.get("INKLING_RELAY_UPSTREAM_TCP") or None
    return listen, target, (None if log == "-" else log), (None if stats == "-" else stats), upstream


def now_ms():
    return int(time.time() * 1000)


class Stats:
    """Counters in a small mmap'd file; a reader preads 128 bytes. Silent no-op when disabled or on error."""

    def __init__(self, path):
        self.mm = None
        self.prev = None
        if not path:
            return
        try:
            os.makedirs(os.path.dirname(path) or ".", exist_ok=True)
            if os.path.exists(path) and os.path.getsize(path) >= STATS_SIZE:
                with open(path, "rb") as f:
                    self.prev = decode_stats(f.read(STATS_SIZE))
            fd = os.open(path, os.O_RDWR | os.O_CREAT, 0o644)
            try:
                os.ftruncate(fd, STATS_SIZE)
                self.mm = mmap.mmap(fd, STATS_SIZE)
            finally:
                os.close(fd)
            self.mm[0:STATS_SIZE] = bytes(STATS_SIZE)
            self.mm[0:8] = STATS_MAGIC
            self.set("pid", os.getpid())
            self.set("start_ms", now_ms())
        except OSError:
            self.mm = None

    def set(self, name, value):
        if self.mm is not None:
            struct.pack_into("<Q", self.mm, SLOT[name], max(0, int(value)))

    def add(self, name, delta):
        if self.mm is not None:
            off = SLOT[name]
            struct.pack_into("<Q", self.mm, off, struct.unpack_from("<Q", self.mm, off)[0] + delta)


def decode_stats(raw):
    if len(raw) < STATS_SIZE or raw[0:8] != STATS_MAGIC:
        return None
    vals = struct.unpack_from("<%dQ" % (len(STATS_FIELDS) - 1), raw, 8)
    return dict(zip(STATS_FIELDS[1:], vals))


class Log:
    def __init__(self, path):
        self.f = None
        if not path:
            return
        try:
            os.makedirs(os.path.dirname(path) or ".", exist_ok=True)
            self.f = open(path, "a", buffering=1, encoding="utf-8")
        except OSError:
            self.f = None

    def write(self, ev, **fields):
        if self.f is None:
            return
        rec = {"ev": ev, "t": round(time.time(), 4)}
        rec.update(fields)
        try:
            self.f.write(json.dumps(rec, separators=(",", ":")) + "\n")
        except (OSError, ValueError):
            pass


# ---- incremental HTTP/1.x framing (one direction); never raises into the pump ----

class Framer:
    """Splits one direction of an HTTP/1.x byte stream into messages. Calls back into the connection:
    on_start(kind, now), on_head(kind, start_line, headers, now) -> framing, on_body(kind, data, i, j, now),
    on_done(kind, now). Anything it cannot parse marks it broken; bytes keep flowing and only the counts remain."""

    HEAD_LIMIT = 1 << 16

    def __init__(self, conn, kind):
        self.conn = conn
        self.kind = kind  # "req" or "resp"
        self.state = "head"
        self.buf = bytearray()
        self.remaining = 0
        self.broken = False
        self.in_message = False

    def feed(self, data, now):
        if self.broken or not data:
            return
        try:
            self._feed(data, now)
        except Exception as e:  # noqa: BLE001 - parsing must never break relaying
            self.broken = True
            self.conn.note_broken(self.kind, repr(e)[:120])

    def _feed(self, data, now):
        i, n = 0, len(data)
        while i < n:
            st = self.state
            if st == "head":
                if not self.in_message:
                    self.in_message = True
                    self.conn.on_start(self.kind, now)
                scan_from = max(0, len(self.buf) - 3)
                self.buf += data[i:]
                i = n
                idx = self.buf.find(b"\r\n\r\n", scan_from)
                if idx < 0:
                    if len(self.buf) > self.HEAD_LIMIT:
                        raise ValueError("head too large")
                    return
                head = bytes(self.buf[:idx])
                data = bytes(self.buf[idx + 4:])
                self.buf.clear()
                i, n = 0, len(data)
                lines = head.split(b"\r\n")
                start_line = lines[0].decode("latin-1")
                headers = {}
                for ln in lines[1:]:
                    k, _, v = ln.partition(b":")
                    headers[k.strip().lower().decode("latin-1")] = v.strip().decode("latin-1")
                framing = self.conn.on_head(self.kind, start_line, headers, now)
                if framing == "none":
                    self._done(now)
                elif framing == "interim":
                    self.state = "head"  # 1xx: the final response head follows
                elif framing == "chunked":
                    self.state = "csize"
                elif framing == "close":
                    self.state = "close"
                else:
                    self.remaining = int(framing)
                    self.state = "len"
                    if self.remaining == 0:
                        self._done(now)
            elif st == "len" or st == "cdata":
                take = min(self.remaining, n - i)
                self.conn.on_body(self.kind, data, i, i + take, now)
                i += take
                self.remaining -= take
                if self.remaining == 0:
                    if st == "len":
                        self._done(now)
                    else:
                        self.remaining = 2
                        self.state = "ccrlf"
            elif st == "ccrlf":
                take = min(self.remaining, n - i)
                i += take
                self.remaining -= take
                if self.remaining == 0:
                    self.state = "csize"
            elif st == "csize" or st == "trailer":
                j = data.find(b"\n", i)
                if j < 0:
                    self.buf += data[i:]
                    i = n
                    if len(self.buf) > self.HEAD_LIMIT:
                        raise ValueError("line too long")
                    return
                self.buf += data[i:j + 1]
                i = j + 1
                line = bytes(self.buf).strip()
                self.buf.clear()
                if st == "trailer":
                    if not line:
                        self._done(now)
                    continue
                size = int(line.split(b";", 1)[0], 16)
                if size == 0:
                    self.state = "trailer"
                else:
                    self.remaining = size
                    self.state = "cdata"
            elif st == "close":
                self.conn.on_body(self.kind, data, i, n, now)
                i = n
            else:
                raise ValueError("bad state " + st)

    def _done(self, now):
        self.state = "head"
        self.in_message = False
        self.conn.on_done(self.kind, now)

    def eof(self, now):
        """The stream ended. A body framed by connection close completes here."""
        if not self.broken and self.state == "close":
            self._done(now)


ID_RE = re.compile(rb'"id"\s*:\s*"([^"]{1,120})"')
NUM_RES = {k: re.compile(rb'"' + k.encode() + rb'"\s*:\s*(\d+)') for k in
           ("prompt_tokens", "completion_tokens", "cached_tokens", "reasoning_tokens", "total_tokens")}
FINISH_RE = re.compile(rb'"finish_reason"\s*:\s*"([a-z_]{1,40})"')


def r4(x):
    return None if x is None else round(x, 4)


class Request:
    __slots__ = ("n", "method", "path", "t_start", "t_sent", "t_resp", "t_body", "t_end", "req_body", "resp_body",
                 "status", "head", "tail", "done")

    def __init__(self, n, now):
        self.n = n
        self.method = None
        self.path = None
        self.t_start = now
        self.t_sent = None
        self.t_resp = None
        self.t_body = None
        self.t_end = None
        self.req_body = 0
        self.resp_body = 0
        self.status = None
        self.head = bytearray()
        self.tail = bytearray()
        self.done = False

    def record(self):
        rec = {"n": self.n, "method": self.method, "path": self.path, "status": self.status,
               "t_start": r4(self.t_start), "t_sent": r4(self.t_sent), "t_resp": r4(self.t_resp),
               "t_first_body": r4(self.t_body), "t_end": r4(self.t_end), "req_body": self.req_body,
               "resp_body": self.resp_body, "complete": self.done}
        m = ID_RE.search(self.head)
        if m:
            rec["id"] = m.group(1).decode("latin-1")
        usage = {}
        for k, rx in NUM_RES.items():
            found = rx.findall(self.tail)
            if found:
                usage[k] = int(found[-1])
        if usage:
            rec["usage"] = usage
        fin = FINISH_RE.findall(self.tail)
        if fin:
            rec["finish_reason"] = fin[-1].decode("latin-1")
        if b"[DONE]" in self.tail:
            rec["sse_done"] = True
        return rec


class Conn:
    HEAD_KEEP = 1024
    TAIL_KEEP = 4096

    def __init__(self, relay, cid, peer):
        self.relay = relay
        self.cid = cid
        self.peer = peer
        self.t_open = time.time()
        self.up_bytes = 0
        self.down_bytes = 0
        self.reqs = 0
        self.pending = []  # requests whose response is not complete, oldest first (HTTP/1.1 answers in order)
        self.uploading = None
        self.first_end = None
        self.broken = []
        self.proc = None
        self.up_w = None
        self.up_f = Framer(self, "req")
        self.down_f = Framer(self, "resp")

    def target(self):
        return self.pending[0] if self.pending else None

    # framer callbacks
    def on_start(self, kind, now):
        if kind == "req":
            self.reqs += 1
            r = Request(self.reqs, now)
            self.uploading = r
            self.pending.append(r)
        else:
            r = self.target()
            if r is not None and r.t_resp is None:
                r.t_resp = now

    def on_head(self, kind, start_line, headers, now):
        parts = start_line.split(" ")
        chunked = "chunked" in headers.get("transfer-encoding", "").lower()
        if kind == "req":
            r = self.uploading
            if r is not None:
                r.method = parts[0] if parts else None
                r.path = parts[1] if len(parts) > 1 else None
            if chunked:
                return "chunked"
            cl = headers.get("content-length", "0").strip()
            return cl if cl.isdigit() else "0"
        r = self.target()
        status = int(parts[1]) if len(parts) > 1 and parts[1].isdigit() else None
        if status is not None and 100 <= status < 200:
            return "interim"
        if r is not None:
            r.status = status
        if (r is not None and r.method == "HEAD") or status in (204, 304):
            return "none"
        if chunked:
            return "chunked"
        cl = headers.get("content-length")
        if cl is not None and cl.strip().isdigit():
            return cl.strip()
        return "close"

    def on_body(self, kind, data, i, j, now):
        if kind == "req":
            if self.uploading is not None:
                self.uploading.req_body += j - i
            return
        r = self.target()
        if r is None or j <= i:
            return
        if r.t_body is None:
            r.t_body = now
        r.resp_body += j - i
        if len(r.head) < self.HEAD_KEEP:
            r.head += data[i:min(j, i + self.HEAD_KEEP - len(r.head))]
        r.tail += data[max(i, j - self.TAIL_KEEP):j]
        if len(r.tail) > 2 * self.TAIL_KEEP:
            del r.tail[:-self.TAIL_KEEP]

    def on_done(self, kind, now):
        if kind == "req":
            if self.uploading is not None:
                self.uploading.t_sent = now
            self.uploading = None
            return
        r = self.target()
        if r is None:
            return
        r.t_end = now
        r.done = True
        self.pending.pop(0)
        if len(r.tail) > self.TAIL_KEEP:
            del r.tail[:-self.TAIL_KEEP]
        self.relay.stats.add("reqs_total", 1)
        self.relay.log.write("req", c=self.cid, **r.record())

    def note_broken(self, kind, why):
        self.broken.append(kind)
        self.relay.log.write("unparsed", c=self.cid, dir=kind, why=why)

    def count(self, direction, n, now):
        ms = int(now * 1000)
        if direction == "up":
            self.up_bytes += n
            self.relay.stats.add("bytes_up", n)
            self.relay.stats.set("last_up_ms", ms)
        else:
            self.down_bytes += n
            self.relay.stats.add("bytes_down", n)
            self.relay.stats.set("last_down_ms", ms)
        self.relay.stats.set("updated_ms", ms)

    def mark_end(self, how):
        if self.first_end is None:
            self.first_end = how


# How the connection ended first -> which side ended it. A connection that ends with a response still in flight is
# a `drop` when the server side, the pump or the relay ended it, and an `abort` when the client did.
SIDE = {"up-eof": "client", "client-error": "client", "down-eof": "server", "server-error": "server",
        "pump-failed": "server", "relay-shutdown": "relay"}


class Relay:
    def __init__(self, listen, target, log_path, stats_path, upstream_tcp):
        self.listen = listen
        self.target = target
        self.log = Log(log_path)
        self.stats = Stats(stats_path)
        self.upstream_tcp = upstream_tcp
        self.cmd = ["incus", "exec", "-T", "gpu-host-os:gpu-workbench", "--project", "arcak-svc", "--",
                    "python3", "-u", "-c", PUMP % target]
        self.active = {}
        self.total = 0
        self.shutting_down = False
        self.drained = None
        self.stop = None
        self.port = None

    async def open_upstream(self):
        if self.upstream_tcp:
            host, _, port = self.upstream_tcp.rpartition(":")
            r, w = await asyncio.open_connection(host or "127.0.0.1", int(port), limit=1 << 20)
            return r, w, None
        proc = await asyncio.create_subprocess_exec(*self.cmd, stdin=asyncio.subprocess.PIPE,
                                                    stdout=asyncio.subprocess.PIPE,
                                                    stderr=asyncio.subprocess.DEVNULL)
        return proc.stdout, proc.stdin, proc

    async def pump(self, reader, writer, conn, direction):
        framer = conn.up_f if direction == "up" else conn.down_f
        try:
            while True:
                try:
                    data = await reader.read(65536)
                except (ConnectionError, OSError):
                    conn.mark_end("client-error" if direction == "up" else "server-error")
                    break
                now = time.time()
                if not data:
                    conn.mark_end("up-eof" if direction == "up" else "down-eof")
                    framer.eof(now)
                    break
                conn.count(direction, len(data), now)
                framer.feed(data, now)
                try:
                    writer.write(data)
                    await writer.drain()
                except (ConnectionError, OSError, RuntimeError):
                    conn.mark_end("server-error" if direction == "up" else "client-error")
                    break
        except asyncio.CancelledError:
            pass
        finally:
            try:
                if hasattr(writer, "can_write_eof") and writer.can_write_eof():
                    writer.write_eof()
                else:
                    writer.close()
            except (OSError, RuntimeError, AttributeError):
                pass

    async def handle(self, client_r, client_w):
        self.total += 1
        cid = self.total
        peer = client_w.get_extra_info("peername")
        conn = Conn(self, cid, peer[1] if isinstance(peer, tuple) and len(peer) > 1 else None)
        self.active[cid] = (conn, client_w)
        self.drained.clear()
        self.stats.add("conns_total", 1)
        self.stats.set("conns_active", len(self.active))
        self.log.write("open", c=cid, peer=conn.peer, active=len(self.active))
        proc = None
        up_w = None
        try:
            sock = client_w.get_extra_info("socket")
            if sock is not None:
                sock.setsockopt(socket.IPPROTO_TCP, socket.TCP_NODELAY, 1)
            try:
                up_r, up_w, proc = await self.open_upstream()
                conn.proc, conn.up_w = proc, up_w
            except (OSError, ValueError) as e:
                conn.mark_end("pump-failed")
                self.log.write("pump_error", c=cid, err=repr(e)[:160])
                return
            down = asyncio.create_task(self.pump(up_r, client_w, conn, "down"))
            up = asyncio.create_task(self.pump(client_r, up_w, conn, "up"))
            # The response side ending (server closed) ends the connection; the client closing its side ends the
            # request stream but the response may still be flowing, so wait for the down direction.
            await down
            up.cancel()
        finally:
            try:
                client_w.close()
            except OSError:
                pass
            rc = None
            if proc is not None:
                if proc.returncode is None:
                    try:
                        proc.stdin.close()
                    except (OSError, AttributeError):
                        pass
                    try:
                        await asyncio.wait_for(proc.wait(), 3)
                    except asyncio.TimeoutError:
                        proc.kill()
                        await proc.wait()
                rc = proc.returncode
            elif up_w is not None:
                try:
                    up_w.close()
                except OSError:
                    pass
            self.finish(conn, rc)

    def finish(self, conn, rc):
        self.active.pop(conn.cid, None)
        self.stats.set("conns_active", len(self.active))
        if self.shutting_down and conn.first_end in (None, "client-error", "server-error"):
            conn.first_end = "relay-shutdown"
        how = conn.first_end or "unknown"
        side = SIDE.get(how, "relay")
        mid = bool(conn.pending)
        now = time.time()
        self.log.write("close", c=conn.cid, how=how, side=side, mid_response=mid, reqs=conn.reqs,
                       up=conn.up_bytes, down=conn.down_bytes, dur_s=round(now - conn.t_open, 3), pump_rc=rc,
                       active=len(self.active), unparsed=conn.broken or None)
        if mid:
            r = conn.pending[0]
            ev = "abort" if side == "client" else "drop"
            self.stats.add("aborts_total" if ev == "abort" else "drops_total", 1)
            self.log.write(ev, c=conn.cid, side=side, how=how, pump_rc=rc, req=r.record())
        if not self.active:
            self.drained.set()

    async def run(self):
        self.drained = asyncio.Event()
        self.drained.set()
        prev = self.stats.prev
        prev_info = None
        if prev and prev.get("pid") and prev["pid"] != os.getpid():
            prev_info = {"pid": prev["pid"], "alive": os.path.exists(f"/proc/{prev['pid']}"),
                         "conns_active": prev.get("conns_active"), "drops_total": prev.get("drops_total"),
                         "reqs_total": prev.get("reqs_total"), "last_down_ms": prev.get("last_down_ms")}
        server = await asyncio.start_server(self.handle, "127.0.0.1", self.listen, limit=1 << 20)
        self.port = server.sockets[0].getsockname()[1]
        self.stop = asyncio.Event()
        self.log.write("relay_start", pid=os.getpid(), version=RELAY_VERSION, listen=self.port,
                       target=self.upstream_tcp or f"incus:gpu-workbench:{self.target}", prev=prev_info)
        print(f"relay 127.0.0.1:{self.port} -> {self.upstream_tcp or 'gpu-workbench 127.0.0.1:%d' % self.target}"
              f", log {self.log.f.name if self.log.f else 'off'}", flush=True)
        loop = asyncio.get_running_loop()
        for sig in (signal.SIGTERM, signal.SIGINT):
            try:
                loop.add_signal_handler(sig, self.stop.set)
            except (NotImplementedError, RuntimeError, ValueError):
                pass
        await self.stop.wait()
        # Shutdown: stop accepting, end open connections (an in-flight response is logged as a relay-side drop),
        # give them up to 3 s to log their close, then exit.
        self.shutting_down = True
        self.log.write("relay_stopping", active=len(self.active))
        server.close()
        for conn, w in list(self.active.values()):
            conn.mark_end("relay-shutdown")
            try:
                w.close()
                if conn.proc is not None and conn.proc.returncode is None:
                    conn.proc.kill()
                elif conn.up_w is not None:
                    conn.up_w.close()
            except (OSError, ProcessLookupError):
                pass
        try:
            await asyncio.wait_for(self.drained.wait(), 3)
        except asyncio.TimeoutError:
            pass
        self.log.write("relay_stop", active=len(self.active))


def main():
    listen, target, log_path, stats_path, upstream = parse_args(sys.argv[1:])
    relay = Relay(listen, target, log_path, stats_path, upstream)
    asyncio.run(relay.run())


if __name__ == "__main__":
    main()
