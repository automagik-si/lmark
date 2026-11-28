"""Readers for the raw collector files. All times come out as host epoch seconds (the clock of t0 and t_end)."""
import bisect
import json
import re
import subprocess
from pathlib import Path

from . import util

# ---------------------------------------------------------------- engine metrics (vllm-metrics.jsonl)


class MetricsSeries:
    """The scraper's JSONL, reconstructed into per-series change points. Delta lines carry only changed series,
    a full line every N samples and after every error; a series' value at a sample is its last change point."""

    def __init__(self, clock_offset_s=0.0):
        self.off = clock_offset_s or 0.0
        self.points = {}  # key -> ([t...], [v...]) change points, host time
        self.samples = []  # host times of good samples
        self.errors = []  # (host t, message)
        self.headers = []  # (host t, header dict)
        self.bad_lines = 0
        self._state = {}
        self._buf = b""

    @classmethod
    def load(cls, path, clock_offset_s=0.0):
        s = cls(clock_offset_s)
        try:
            with open(path, "rb") as f:
                s.feed(f.read())
        except OSError:
            pass
        return s

    def feed(self, data):
        """Incremental: feed new bytes (complete lines are parsed; a partial last line waits)."""
        data = self._buf + data
        lines = data.split(b"\n")
        self._buf = lines.pop()
        for line in lines:
            if line.strip():
                self._line(line)

    def _line(self, line):
        try:
            rec = json.loads(line)
        except ValueError:
            self.bad_lines += 1
            return
        t = rec.get("t")
        if not isinstance(t, (int, float)):
            self.bad_lines += 1
            return
        th = t - self.off
        if rec.get("kind") == "header":
            self.headers.append((th, rec))
            return
        if "err" in rec:
            self.errors.append((th, rec["err"]))
            return
        vals = rec.get("v") or {}
        if rec.get("full"):
            for k in list(self._state):
                if k not in vals:
                    self._set(k, th, None)
        for k in rec.get("gone") or ():
            self._set(k, th, None)
        for k, v in vals.items():
            self._set(k, th, v)
        self.samples.append(th)

    def _set(self, key, t, v):
        if self._state.get(key, "absent") == v:
            return
        self._state[key] = v
        ts, vs = self.points.setdefault(key, ([], []))
        ts.append(t)
        vs.append(v)

    # ---- queries
    def keys(self, prefix):
        return [k for k in self.points if k == prefix or k.startswith(prefix + "{")]

    def sample_at_or_before(self, t):
        i = bisect.bisect_right(self.samples, t)
        return self.samples[i - 1] if i else None

    def sample_at_or_after(self, t):
        i = bisect.bisect_left(self.samples, t)
        return self.samples[i] if i < len(self.samples) else None

    def value(self, key, t):
        """Value of `key` as of host time t (last change point <= t)."""
        pts = self.points.get(key)
        if not pts:
            return None
        i = bisect.bisect_right(pts[0], t)
        return pts[1][i - 1] if i else None

    def latest(self, key):
        return self._state.get(key)

    def sum_value(self, prefix, t, label_filter=None):
        tot, seen = 0.0, False
        for k in self.keys(prefix):
            if label_filter and not label_filter(k):
                continue
            v = self.value(k, t)
            if v is not None:
                tot += v
                seen = True
        return tot if seen else None

    def increase(self, key, ta, tb):
        """Counter increase over (ta, tb], Prometheus-style: a drop is a reset and counts from 0."""
        pts = self.points.get(key)
        if not pts:
            return None
        ts, vs = pts
        i = bisect.bisect_right(ts, ta)
        j = bisect.bisect_right(ts, tb)
        prev = vs[i - 1] if i else None
        seen = prev is not None
        inc = 0.0
        for v in vs[i:j]:
            if v is None:  # series gone for a while (engine down); keep the last value as the reference
                continue
            seen = True
            if prev is None:  # no value as of ta: count from the first one seen
                prev = v
                continue
            inc += v - prev if v >= prev else v  # a drop is a counter reset (engine restart)
            prev = v
        return inc if seen else None

    def sum_increase(self, prefix, ta, tb, label_filter=None):
        tot, seen = 0.0, False
        for k in self.keys(prefix):
            if label_filter and not label_filter(k):
                continue
            v = self.increase(k, ta, tb)
            if v is not None:
                tot += v
                seen = True
        return tot if seen else None

    def max_in(self, key, ta, tb):
        pts = self.points.get(key)
        if not pts:
            return None
        ts, vs = pts
        cands = [self.value(key, ta)]
        i = bisect.bisect_right(ts, ta)
        j = bisect.bisect_right(ts, tb)
        cands += vs[i:j]
        cands = [v for v in cands if v is not None]
        return max(cands) if cands else None

    def changes(self, key, ta, tb):
        """[(t, old, new)] for change points in (ta, tb]."""
        pts = self.points.get(key)
        if not pts:
            return []
        ts, vs = pts
        out = []
        i = bisect.bisect_right(ts, ta)
        j = bisect.bisect_right(ts, tb)
        prev = vs[i - 1] if i else None
        for k in range(i, j):
            out.append((ts[k], prev, vs[k]))
            prev = vs[k]
        return out

    def errors_in(self, ta, tb):
        return [(t, m) for t, m in self.errors if ta <= t <= tb]

    def samples_in(self, ta, tb):
        i = bisect.bisect_left(self.samples, ta)
        j = bisect.bisect_right(self.samples, tb)
        return self.samples[i:j]


# ---------------------------------------------------------------- GPU sampler (nvidia-smi.csv)

def read_nvidia(path, utc_offset_s=0.0, clock_offset_s=0.0):
    """{index: [(host t, power W or None, memory MiB or None, util % or None)]} sorted by time."""
    cards = {}
    try:
        f = open(path, encoding="utf-8", errors="replace")
    except OSError:
        return cards
    with f:
        for line in f:
            parts = [p.strip() for p in line.split(",")]
            if len(parts) < 5 or parts[0].startswith("timestamp") or not parts[0][:1].isdigit():
                continue
            try:
                t = util.naive_to_epoch(parts[0], "%Y/%m/%d %H:%M:%S.%f", utc_offset_s) - (clock_offset_s or 0.0)
                idx = int(parts[1])
            except ValueError:
                continue
            cards.setdefault(idx, []).append((t, _num(parts[2]), _num(parts[3]), _num(parts[4])))
    for v in cards.values():
        v.sort()
    return cards


def _num(text):
    m = re.match(r"^\s*([-+]?\d+(?:\.\d+)?)", text)
    return float(m.group(1)) if m else None


# ---------------------------------------------------------------- relay log (relay.log, JSONL from serving/inkling-relay.py)

class RelayLog:
    def __init__(self, events):
        self.events = events

    @classmethod
    def load(cls, path):
        ev = []
        try:
            with open(path, encoding="utf-8", errors="replace") as f:
                for line in f:
                    try:
                        rec = json.loads(line)
                    except ValueError:
                        continue
                    if isinstance(rec, dict) and isinstance(rec.get("t"), (int, float)):
                        ev.append(rec)
        except OSError:
            return None
        return cls(ev)

    def of(self, kind, ta=None, tb=None):
        return [e for e in self.events if e.get("ev") == kind and (ta is None or e["t"] >= ta)
                and (tb is None or e["t"] <= tb)]

    def requests(self, ta, tb):
        """Model requests (POST) that started in [ta, tb], completed or not (drops and aborts included)."""
        out = []
        for e in self.events:
            if e.get("ev") == "req":
                rec = e
            elif e.get("ev") in ("drop", "abort") and e.get("req"):
                rec = dict(e["req"], dropped=e["ev"])
            else:
                continue
            ts = rec.get("t_start")
            if rec.get("method") == "POST" and ts is not None and ta <= ts <= tb:
                out.append(rec)
        out.sort(key=lambda x: x["t_start"])
        return out


# ---------------------------------------------------------------- engine log stream (engine-log-stream.txt)

VLLM_TS = re.compile(r"\b(?:DEBUG|INFO|WARNING|ERROR|CRITICAL) (\d\d)-(\d\d) (\d\d):(\d\d):(\d\d)\b")


def vllm_time(line, year, utc_offset_s=0.0, clock_offset_s=0.0):
    m = VLLM_TS.search(line)
    if not m:
        return None
    mo, d, h, mi, s = m.groups()
    try:
        return util.naive_to_epoch(f"{year}-{mo}-{d} {h}:{mi}:{s}", "%Y-%m-%d %H:%M:%S", utc_offset_s) - (
            clock_offset_s or 0.0)
    except ValueError:
        return None


class EngineStream:
    """Lines of the engine log as captured: backlog lines (before start) get the time of the last vLLM timestamp
    seen (`t_host` None, `t_est` from the log); live lines carry the host receive time."""

    def __init__(self):
        self.lines = []  # dicts: {"t": float|None, "src": "backlog"|"live"|"meta", "text": str}

    @classmethod
    def load(cls, path, year, utc_offset_s=0.0, clock_offset_s=0.0):
        s = cls()
        try:
            f = open(path, "rb")
        except OSError:
            return None
        mode = "pre"
        last_ts = None
        first_partial = True
        with f:
            for raw in f:
                line = raw.decode("utf-8", "replace").rstrip("\n")
                host_t, _, text = line.partition(" ")
                try:
                    host_t = float(host_t)
                except ValueError:
                    host_t, text = None, line
                if text.startswith("##lmark backlog"):
                    mode = "backlog"
                    first_partial = "from=0" not in text
                    s.lines.append({"t": host_t, "src": "meta", "text": text})
                    continue
                if text.startswith("##lmark live") or text.startswith("##lmark stream-end"):
                    mode = "live" if "live" in text else mode
                    s.lines.append({"t": host_t, "src": "meta", "text": text})
                    continue
                if mode == "backlog":
                    if first_partial:  # the backlog starts mid-line
                        first_partial = False
                        continue
                    if not text:
                        continue
                    vt = vllm_time(text, year, utc_offset_s, clock_offset_s)
                    if vt is not None:
                        last_ts = vt
                    s.lines.append({"t": last_ts, "src": "backlog", "text": text})
                else:
                    s.lines.append({"t": host_t, "src": "live", "text": text})
        return s

    def window(self, ta, tb):
        return [ln for ln in self.lines if ln["src"] != "meta" and ln["t"] is not None and ta <= ln["t"] <= tb]

    def live_start(self):
        for ln in self.lines:
            if ln["src"] == "meta" and ln["text"].startswith("##lmark live"):
                return ln["t"]
        return None

    def stream_end(self):
        for ln in reversed(self.lines):
            if ln["src"] == "meta" and ln["text"].startswith("##lmark stream-end"):
                return ln["t"]
        return None


START_RE = re.compile(r"non-default args:|vLLM API server version")
OOM_RE = re.compile(r"CUDA out of memory|OutOfMemoryError|CUBLAS_STATUS_ALLOC_FAILED|cudaErrorMemoryAllocation|"
                    r"\bout of memory\b", re.IGNORECASE)
FATAL_RE = re.compile(r"EngineDeadError|Engine core .*(?:died|failed)|EngineCore.*(?:died|exited unexpectedly)|"
                      r"Engine process failed to start|AsyncLLM output_handler failed", re.IGNORECASE)
TRUNC_RE = re.compile(r"^tail: .*(?:file truncated|has been replaced|has become inaccessible)")


def dedupe_times(times, gap_s):
    out = []
    for t in sorted(times):
        if not out or t - out[-1] > gap_s:
            out.append(t)
    return out


# ---------------------------------------------------------------- build-host kernel log (OOM kills)

OOM_KILL_RE = re.compile(r"Out of memory: Killed process (\d+) \(([^)]*)\)|oom-kill:.*task=([^,]+),pid=(\d+)|"
                         r"Memory cgroup out of memory: Killed process (\d+) \(([^)]*)\)")


def host_oom_kills(cfg, ta, tb):
    """[(t, pid, name)] from the build host's kernel log in [ta, tb]; None when it cannot be read."""
    if cfg.host_kernel_log in ("", "off", "none"):
        return None
    try:
        p = subprocess.run(["journalctl", "-k", "--since", "@%d" % int(ta), "--until", "@%d" % int(tb + 1),
                            "-o", "short-unix", "--no-pager", "-q"], capture_output=True, text=True, timeout=20)
    except (OSError, subprocess.TimeoutExpired):
        return None
    if p.returncode not in (0, 1):
        return None
    seen, out = set(), []
    for line in p.stdout.splitlines():
        m = OOM_KILL_RE.search(line)
        if not m:
            continue
        try:
            t = float(line.split(" ", 1)[0])
        except ValueError:
            continue
        g = m.groups()
        pid = g[0] or g[3] or g[4]
        name = g[1] or g[2] or g[5]
        if pid in seen:
            continue
        seen.add(pid)
        out.append((t, int(pid), name))
    return out


def relay_log_path(run_dir):
    return Path(run_dir) / "artifacts" / "logs" / "relay.log"
