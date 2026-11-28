"""Collector commands that run where the engine lives (inside the gpu-workbench container through `incus exec`).

Every long-running command reads its stdin and exits when stdin closes, so a collector never outlives the host
process that owns its pipe, and nothing is left behind in the container: no files, no units, no processes.
The scripts use only the Python 3 standard library of the container (3.12)."""
import json
import subprocess
import threading
import time

# Prometheus text parser shared by the scraper and the probe. Keeps every `vllm:` series except histogram buckets
# and `_created` stamps, plus http_requests_total and process_start_time_seconds. Labels `engine` and `model_name`
# are dropped (values summed), the rest stay in the key: `vllm:request_success_total{finished_reason=stop}`.
PARSE = r'''
import re
LINE = re.compile(r'^([a-zA-Z_:][a-zA-Z0-9_:]*)(?:\{(.*)\})?\s+(\S+)')
LBL = re.compile(r'([a-zA-Z_][a-zA-Z0-9_]*)="((?:[^"\\]|\\.)*)"')
DROP = ("engine", "model_name")
OTHER = ("http_requests_total", "process_start_time_seconds")
def parse(text):
    vals, info, models, engines = {}, {}, set(), set()
    for line in text.splitlines():
        if not line or line[0] == "#":
            continue
        m = LINE.match(line)
        if not m:
            continue
        name, lbl, val = m.group(1), m.group(2) or "", m.group(3)
        if name.endswith("_bucket") or name.endswith("_created"):
            continue
        if not (name.startswith("vllm:") or name in OTHER):
            continue
        labels = dict(LBL.findall(lbl))
        if "model_name" in labels:
            models.add(labels["model_name"])
        if "engine" in labels:
            engines.add(labels["engine"])
        if name.endswith("_info"):
            info[name] = labels
            continue
        try:
            v = float(val)
        except ValueError:
            continue
        keep = sorted((k, x) for k, x in labels.items() if k not in DROP)
        key = name + ("{" + ",".join("%s=%s" % kv for kv in keep) + "}" if keep else "")
        vals[key] = vals.get(key, 0.0) + v
    return vals, info, sorted(models), sorted(engines)
def num(v):
    if v == v and v not in (float("inf"), float("-inf")) and v == int(v) and abs(v) < 2 ** 53:
        return int(v)
    return v
'''

# 1 s engine scraper. One kept-alive HTTP connection to the engine; one JSON line per scrape on stdout:
#   {"kind":"header", "t", "info": {<*_info series labels>}, "models", "engines", "every"}  (first, and on change)
#   {"t", "d": ms, "full": true, "v": {...every series...}}   every FULL-th sample and after any error
#   {"t", "d": ms, "v": {...only series that changed...}, "gone": [...]?}
#   {"t", "err": "..."}                                       scrape failed after one reconnect
# `t` is the container clock (time.time()) at the start of the scrape.
SCRAPER = PARSE + r'''
import http.client, json, os, sys, threading, time
HOST, PORT, EVERY, FULL = sys.argv[1], int(sys.argv[2]), float(sys.argv[3]), int(sys.argv[4])
def watch_stdin():
    try:
        while os.read(0, 4096):
            pass
    except OSError:
        pass
    os._exit(0)
threading.Thread(target=watch_stdin, daemon=True).start()
def out(rec):
    try:
        sys.stdout.write(json.dumps(rec, separators=(",", ":")) + "\n")
        sys.stdout.flush()
    except (OSError, ValueError):
        os._exit(0)
conn = None
last, last_info, n = {}, None, 0
def fetch():
    global conn
    reused = conn is not None
    try:
        if conn is None:
            conn = http.client.HTTPConnection(HOST, PORT, timeout=5)
        conn.request("GET", "/metrics")
        r = conn.getresponse()
        body = r.read()
        if r.status != 200:
            raise RuntimeError("HTTP %d" % r.status)
        return body
    except Exception:
        try:
            conn.close()
        except Exception:
            pass
        conn = None
        if reused:  # a kept-alive connection the server closed: one fresh try before calling it a failure
            return fetch()
        raise
nxt = time.monotonic()
while True:
    t, tm = time.time(), time.monotonic()
    try:
        body = fetch()
        vals, info, models, engines = parse(body.decode("utf-8", "replace"))
        d = round((time.monotonic() - tm) * 1000, 1)
        if info != last_info:
            out({"kind": "header", "t": round(t, 3), "info": info, "models": models, "engines": engines,
                 "every": EVERY})
            last_info, last = info, {}
        full = n % FULL == 0 or not last
        rec = {"t": round(t, 3), "d": d}
        if full:
            rec["full"] = True
            rec["v"] = {k: num(v) for k, v in vals.items()}
        else:
            rec["v"] = {k: num(v) for k, v in vals.items() if last.get(k) != v}
            gone = [k for k in last if k not in vals]
            if gone:
                rec["gone"] = gone
        out(rec)
        last = vals
        n += 1
    except Exception as e:
        out({"t": round(t, 3), "err": (type(e).__name__ + ": " + str(e))[:160]})
        last, n = {}, 0
    nxt += EVERY
    now = time.monotonic()
    if nxt <= now:
        nxt = now + EVERY - ((now - nxt) % EVERY)
    time.sleep(max(0.0, nxt - time.monotonic()))
'''

# Probe: answers "ping" with the container clock, "info" with the engine unit state, "scrape" with one metrics
# sample; exits on "quit" or stdin EOF. Used for clock offset, systemd snapshots and the baseline idle check.
PROBE = PARSE + r'''
import json, os, socket, subprocess, sys, time, http.client
UNIT, HOST, PORT = sys.argv[1], sys.argv[2], int(sys.argv[3])
PROPS = "NRestarts,ExecMainPID,MainPID,InvocationID,ActiveState,SubState,Result,ExecMainStartTimestamp," \
        "ActiveEnterTimestamp,ExecMainCode,ExecMainStatus,LoadState"
def info():
    d = {"hostname": socket.gethostname(), "utc_offset_s": time.localtime().tm_gmtoff}
    try:
        p = subprocess.run(["systemctl", "show", UNIT, "--timestamp=unix", "-p", PROPS], capture_output=True,
                           text=True, timeout=10)
        d["systemd"] = dict(l.split("=", 1) for l in p.stdout.splitlines() if "=" in l)
        if p.returncode:
            d["systemd_err"] = p.stderr.strip()[:200]
    except Exception as e:
        d["systemd_err"] = repr(e)[:200]
    return d
def scrape():
    try:
        c = http.client.HTTPConnection(HOST, PORT, timeout=5)
        c.request("GET", "/metrics")
        r = c.getresponse()
        body = r.read()
        c.close()
        vals = parse(body.decode("utf-8", "replace"))[0]
        return {"t": time.time(), "v": {k: num(v) for k, v in vals.items()}}
    except Exception as e:
        return {"t": time.time(), "err": repr(e)[:200]}
for line in sys.stdin:
    cmd = line.strip()
    if cmd == "ping":
        out = repr(time.time())
    elif cmd == "info":
        out = json.dumps(info())
    elif cmd == "scrape":
        out = json.dumps(scrape())
    else:
        break
    sys.stdout.write(out + "\n")
    sys.stdout.flush()
'''

# Engine log watcher: the last 64 KiB before start (backlog), a marker, then the live log from the size at start
# on (tail -F, so a truncated or replaced log is followed and tail's notice is in the stream).
ENGINE_LOG = r'''F="$1"
S=$(stat -c %s "$F" 2>/dev/null || echo 0)
B=$((S > 65536 ? S - 65536 : 0))
echo "##lmark backlog size=$S from=$B"
if [ "$S" -gt 0 ]; then tail -c +$((B + 1)) "$F" | head -c $((S - B)); echo; fi
echo "##lmark live from=$S"
tail -c +$((S + 1)) -F "$F" 2>&1 &
p=$!
cat >/dev/null
kill $p 2>/dev/null
wait $p 2>/dev/null
'''

GPU_QUERY = "timestamp,index,power.draw,memory.used,utilization.gpu"

# GPU sampler: nvidia-smi's own loop at a fixed cadence; stops when stdin closes.
GPU_SAMPLER = r'''"$@" &
p=$!
cat >/dev/null
kill $p 2>/dev/null
wait $p 2>/dev/null
'''


def scraper_argv(cfg):
    return cfg.remote([cfg.remote_python, "-u", "-c", SCRAPER, cfg.engine_host, str(cfg.engine_port),
                       str(cfg.scrape_every_s), str(cfg.scrape_full_every)])


def gpu_argv(cfg):
    return cfg.remote(["sh", "-c", GPU_SAMPLER, "sh", cfg.nvidia_smi, "--query-gpu=" + GPU_QUERY, "--format=csv",
                       "-lms", str(cfg.gpu_every_ms)])


def engine_log_argv(cfg):
    return cfg.remote(["sh", "-c", ENGINE_LOG, "sh", cfg.engine_log])


def probe_argv(cfg):
    return cfg.remote([cfg.remote_python, "-u", "-c", PROBE, cfg.engine_unit, cfg.engine_host, str(cfg.engine_port)])


class Probe:
    """One short-lived probe session. Clock offset from the fastest of several pings over the same channel."""

    def __init__(self, cfg, timeout=20):
        self.timeout = timeout
        self.p = subprocess.Popen(probe_argv(cfg), stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                                  stderr=subprocess.PIPE, text=True, bufsize=1)
        # Hard bound on the whole session: a hung exec is killed, and the pending read then fails.
        self.timer = threading.Timer(timeout, self.p.kill)
        self.timer.daemon = True
        self.timer.start()

    def ask(self, cmd):
        self.p.stdin.write(cmd + "\n")
        self.p.stdin.flush()
        line = self.p.stdout.readline()
        if not line:
            raise RuntimeError("probe ended: " + (self.p.stderr.read() or "")[:200])
        return line.strip()

    def clock(self, pings=6):
        best = None
        for _ in range(pings):
            a = time.time()
            remote = float(self.ask("ping"))
            b = time.time()
            rtt = b - a
            if best is None or rtt < best["rtt_s"]:
                best = {"offset_s": round(remote - (a + b) / 2, 6), "rtt_s": round(rtt, 6), "host_t": round(b, 3)}
        best["note"] = "offset = container clock - host clock, from the fastest of %d pings" % pings
        return best

    def info(self):
        return json.loads(self.ask("info"))

    def scrape(self):
        return json.loads(self.ask("scrape"))

    def close(self):
        self.timer.cancel()
        try:
            self.p.stdin.write("quit\n")
            self.p.stdin.close()
        except (OSError, ValueError):
            pass
        try:
            self.p.wait(timeout=10)
        except subprocess.TimeoutExpired:
            self.p.kill()
            self.p.wait()
        for f in (self.p.stdout, self.p.stderr):
            try:
                f.close()
            except OSError:
                pass

    def __enter__(self):
        return self

    def __exit__(self, *exc):
        self.close()


def snapshot(cfg, scrape=False):
    """Clock offset, engine unit state and optionally one metrics sample, in one exec. Never raises."""
    t = time.time()
    try:
        with Probe(cfg) as p:
            out = {"t": round(t, 3), "clock": p.clock(), "info": p.info()}
            if scrape:
                out["scrape"] = p.scrape()
            return out
    except Exception as e:  # noqa: BLE001
        return {"t": round(t, 3), "error": repr(e)[:300]}
