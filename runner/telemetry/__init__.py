"""lmark process and serving telemetry (RFC-0006). Interface used by the runner (README.md has the details):

    baseline(run_dir) -> None
    start(run_dir, run_id) -> Handle
    progress(h) -> dict
    stop(h) -> None
    infra_evidence(run_dir, t_end_iso, window_s=120) -> list[str]
    summarize(run_dir, t0_iso, t_end_iso, session_paths) -> (block, missing)

Collectors run outside the agent's sandbox: the engine scraper, GPU sampler and engine log watcher are
`incus exec` processes into the inference container whose stdout streams into the run directory; the relay log is
written by serving/inkling-relay.py on the build host and copied at stop. Standard library only.
"""
import json
import os
import struct
import subprocess
import sys
import time
from pathlib import Path

from . import config as _config
from . import readers, remote, util
from .summary import infra_evidence, summarize  # noqa: F401  (public API)

__all__ = ["baseline", "start", "progress", "stop", "infra_evidence", "summarize", "Handle"]

STAMP = Path(__file__).with_name("stamp.py")


def _dirs(run_dir):
    run_dir = Path(run_dir)
    tdir = run_dir / "artifacts" / "telemetry"
    ldir = run_dir / "artifacts" / "logs"
    tdir.mkdir(parents=True, exist_ok=True)
    ldir.mkdir(parents=True, exist_ok=True)
    return run_dir, tdir, ldir


def _append_probe_sample(path, snap, src):
    """Write a probe's one-shot scrape as a full sample line, so the series has a sample before the scraper's
    first one (start) and after its last one (stop)."""
    sc = (snap or {}).get("scrape") or {}
    if "v" not in sc:
        return False
    with open(path, "a", encoding="utf-8") as f:
        f.write(json.dumps({"t": round(sc["t"], 3), "d": None, "full": True, "src": src, "v": sc["v"]},
                           separators=(",", ":")) + "\n")
    return True


# ------------------------------------------------------------------------------------------------ baseline

def baseline(run_dir):
    """Idle card power for cfg.baseline_s (60 s) at the start of Prepare -> artifacts/telemetry/baseline.json.
    Blocks for about a minute (a bounded run of nvidia-smi's own loop), then returns."""
    cfg = _config.load()
    run_dir, tdir, _ = _dirs(run_dir)
    before = remote.snapshot(cfg, scrape=True)
    gpus = []
    try:
        p = subprocess.run(cfg.remote([cfg.nvidia_smi, "--query-gpu=index,name,driver_version,power.limit,"
                                       "memory.total", "--format=csv,noheader"]),
                           capture_output=True, text=True, timeout=30)
        for line in p.stdout.splitlines():
            f = [x.strip() for x in line.split(",")]
            if len(f) >= 5:
                gpus.append({"index": int(f[0]), "name": f[1], "driver": f[2], "power_limit": f[3],
                             "memory_total": f[4]})
    except (OSError, subprocess.TimeoutExpired, ValueError):
        pass
    secs = cfg.baseline_s
    csv_path = tdir / "baseline-nvidia-smi.csv"
    t_a = time.time()
    try:
        p = subprocess.run(cfg.remote(["timeout", "%.0f" % (secs + 0.5), cfg.nvidia_smi,
                                       "--query-gpu=" + remote.GPU_QUERY, "--format=csv", "-lms",
                                       str(cfg.gpu_every_ms)]),
                           capture_output=True, text=True, timeout=secs + 60)
        out, err = p.stdout, p.stderr
    except (OSError, subprocess.TimeoutExpired) as e:
        out, err = "", repr(e)
    t_b = time.time()
    csv_path.write_text(out)
    after = remote.snapshot(cfg, scrape=True)
    off = ((before.get("clock") or {}).get("offset_s") or 0.0)
    utc = ((before.get("info") or {}).get("utc_offset_s") or 0)
    cards = readers.read_nvidia(csv_path, utc, off)
    per = []
    for idx in sorted(cards):
        pts = [(t, w) for t, w, _, _ in cards[idx] if w is not None]
        utilv = [u for *_, u in cards[idx] if u is not None]
        per.append({"index": idx, "mean_w": util.r(sum(w for _, w in pts) / len(pts), 3) if pts else None,
                    "min_w": min((w for _, w in pts), default=None), "max_w": max((w for _, w in pts), default=None),
                    "samples": len(pts), "max_util_pct": max(utilv, default=None)})
    eng = {}
    sb, sa = (before.get("scrape") or {}).get("v"), (after.get("scrape") or {}).get("v")
    if sb and sa:
        def tot(v, name):
            return sum(x for k, x in v.items() if k == name or k.startswith(name + "{"))
        eng = {"generation_tokens_delta": tot(sa, "vllm:generation_tokens_total") -
               tot(sb, "vllm:generation_tokens_total"),
               "prompt_tokens_delta": tot(sa, "vllm:prompt_tokens_total") - tot(sb, "vllm:prompt_tokens_total"),
               "requests_running": [tot(sb, "vllm:num_requests_running"), tot(sa, "vllm:num_requests_running")]}
    idle = bool(per) and all((c["max_util_pct"] or 0) <= 10 for c in per) and (
        not eng or (eng["generation_tokens_delta"] == 0 and eng["prompt_tokens_delta"] == 0
                    and not any(eng["requests_running"])))
    util.write_json(tdir / "baseline.json", {
        "version": 1, "t_start": util.iso(t_a), "t_end": util.iso(t_b), "duration_s": util.r(t_b - t_a),
        "command": "nvidia-smi --query-gpu=%s --format=csv -lms %d" % (remote.GPU_QUERY, cfg.gpu_every_ms),
        "cards": per, "gpus": gpus, "engine": eng, "idle": idle,
        "idle_rule": "every card <= 10% utilisation and no engine tokens or running requests during the window",
        "note": "engine loaded and idle (weights and KV cache in card memory); card power only",
        "clock": before.get("clock"), "stderr": err[-500:] if err else None,
        "probe_errors": [x.get("error") for x in (before, after) if x.get("error")] or None})


# ------------------------------------------------------------------------------------------------ start / stop

class _Mono:
    """Keeps a counter monotonic across resets (engine or relay restart)."""

    def __init__(self):
        self.base = 0.0
        self.last = None

    def __call__(self, v):
        if v is None:
            return None if self.last is None else int(self.base + self.last)
        if self.last is not None and v < self.last:
            self.base += self.last
        self.last = v
        return int(self.base + v)


class Handle:
    def __init__(self, run_dir, run_id, cfg):
        self.run_dir = Path(run_dir)
        self.run_id = run_id
        self.cfg = cfg
        _, self.tdir, self.ldir = _dirs(run_dir)
        self.procs = {}
        self.files = []
        self.meta_path = self.tdir / "collectors.json"
        self.meta = {}
        self.metrics_path = self.tdir / "vllm-metrics.jsonl"
        self._series = None
        self._offset = 0
        self._mono = {k: _Mono() for k in ("prompt", "gen", "relay")}
        self._relay_pid = None
        self.stopped = False

    def _save(self):
        util.write_json(self.meta_path, self.meta)


def _relay_stats(path):
    try:
        with open(path, "rb") as f:
            raw = f.read(128)
    except OSError:
        return None
    if len(raw) < 128 or raw[:8] != b"IRLYSTA1":
        return None
    names = ("pid", "start_ms", "conns_total", "conns_active", "reqs_total", "drops_total", "aborts_total",
             "bytes_up", "bytes_down", "last_up_ms", "last_down_ms", "updated_ms")
    return dict(zip(names, struct.unpack_from("<12Q", raw, 8)))


def _relay_state(cfg):
    st = {"log": str(cfg.relay_log), "stats": str(cfg.relay_stats)}
    try:
        s = os.stat(cfg.relay_log)
        st.update(size=s.st_size, inode=s.st_ino)
    except OSError:
        st.update(size=None, inode=None)
    st["stats_values"] = _relay_stats(cfg.relay_stats)
    return st


def start(run_dir, run_id):
    """Right before prompt delivery: start the collectors as background processes owned by the Handle."""
    cfg = _config.load()
    h = Handle(run_dir, run_id, cfg)
    t = time.time()
    snap = remote.snapshot(cfg, scrape=True)
    _append_probe_sample(h.metrics_path, snap, "start-probe")
    h.meta = {"version": 1, "run_id": run_id, "config": cfg.describe(), "started": {
        "t": util.iso(t), "snapshot": snap, "relay": _relay_state(cfg)}, "procs": {}, "stopped": None}
    err = open(h.tdir / "collectors.log", "ab")
    h.files.append(err)

    def spawn(name, argv, stdout_path=None):
        out = open(stdout_path, "ab") if stdout_path else subprocess.DEVNULL
        if stdout_path:
            h.files.append(out)
        try:
            p = subprocess.Popen(argv, stdin=subprocess.PIPE, stdout=out, stderr=err, start_new_session=True)
        except OSError as e:
            h.meta["procs"][name] = {"error": repr(e)[:200]}
            return
        h.procs[name] = p
        h.meta["procs"][name] = {"pid": p.pid, "argv0": argv[:8], "t_start": util.iso(time.time()),
                                 "output": str(stdout_path.relative_to(h.run_dir)) if stdout_path else None}

    spawn("engine_scraper", remote.scraper_argv(cfg), h.metrics_path)
    spawn("gpu_sampler", remote.gpu_argv(cfg), h.tdir / "nvidia-smi.csv")
    stream = h.tdir / "engine-log-stream.txt"
    spawn("engine_log", [sys.executable, str(STAMP), str(stream), "--"] + remote.engine_log_argv(cfg))
    h.meta["procs"]["engine_log"]["output"] = str(stream.relative_to(h.run_dir))
    h._save()
    return h


def progress(h):
    """Cheap, non-blocking counters for the stall watchdog. Values only go up (resets are folded in); None when
    the source is not available. Reads only what the collectors appended since the last call."""
    if h._series is None:
        off = (((h.meta.get("started") or {}).get("snapshot") or {}).get("clock") or {}).get("offset_s") or 0.0
        h._series = readers.MetricsSeries(off)
    try:
        with open(h.metrics_path, "rb") as f:
            f.seek(h._offset)
            data = f.read()
        h._offset += len(data)
        h._series.feed(data)
    except OSError:
        pass
    s = h._series
    last_t = s.samples[-1] if s.samples else None

    def tot(name):
        vals = [s.latest(k) for k in s.keys(name)]
        vals = [v for v in vals if v is not None]
        return sum(vals) if vals else None

    run, wait = tot("vllm:num_requests_running"), tot("vllm:num_requests_waiting")
    kv = tot("vllm:kv_cache_usage_perc")
    rs = _relay_stats(h.cfg.relay_stats)
    relay_bytes = None
    if rs:
        if h._relay_pid is not None and rs["pid"] != h._relay_pid:
            h._mono["relay"].base += h._mono["relay"].last or 0
            h._mono["relay"].last = 0
        h._relay_pid = rs["pid"]
        relay_bytes = h._mono["relay"](rs["bytes_up"] + rs["bytes_down"])
    now = time.time()
    return {"engine_prompt_tokens": h._mono["prompt"](tot("vllm:prompt_tokens_total")),
            "engine_generation_tokens": h._mono["gen"](tot("vllm:generation_tokens_total")),
            "engine_requests_running": None if run is None else int(run),
            "engine_requests_waiting": None if wait is None else int(wait),
            # Not monotonic: KV in use (0..1). It rises while a long prompt is prefilled in chunks, when no token
            # counter of this vLLM build moves (prompt tokens are counted at the first output token).
            "engine_kv_usage": None if kv is None else round(kv, 6),
            "engine_sample_age_s": None if last_t is None else round(now - last_t, 3),
            "relay_bytes": relay_bytes,
            "relay_requests": rs["reqs_total"] if rs else None,
            "t": round(now, 3)}


def _end(p, timeout):
    try:
        if p.stdin:
            p.stdin.close()
    except OSError:
        pass
    try:
        return p.wait(timeout=timeout)
    except subprocess.TimeoutExpired:
        pass
    try:
        os.killpg(p.pid, 15)
    except OSError:
        p.terminate()
    try:
        return p.wait(timeout=3)
    except subprocess.TimeoutExpired:
        try:
            os.killpg(p.pid, 9)
        except OSError:
            p.kill()
        return p.wait()


def stop(h):
    """Right after t_end: stop the collectors, take the closing snapshot, copy the relay log. Accepts a Handle,
    or a run directory when the process that called start() is gone (its collectors ended with its pipes)."""
    if not isinstance(h, Handle):
        h = _reattach(h)
    if h.stopped:
        return
    t = time.time()
    deadline = time.monotonic() + 8
    codes = {}
    for name, p in h.procs.items():
        codes[name] = _end(p, max(0.5, deadline - time.monotonic()))
    snap = remote.snapshot(h.cfg, scrape=True)
    _append_probe_sample(h.metrics_path, snap, "stop-probe")
    for f in h.files:
        try:
            f.close()
        except OSError:
            pass
    relay = _copy_relay(h)
    h.meta["stopped"] = {"t": util.iso(t), "t_done": util.iso(time.time()), "exit_codes": codes,
                         "snapshot": snap, "relay": relay}
    h._save()
    h.stopped = True


def _copy_relay(h):
    cfg = h.cfg
    start = (h.meta.get("started") or {}).get("relay") or {}
    st = _relay_state(cfg)
    dst = h.ldir / "relay.log"
    out = {"state": st, "copied": False}
    if st.get("size") is None:
        out["reason"] = "no relay log at %s (the running relay does not log; see serving/README.md)" % cfg.relay_log
        return out
    off = start.get("size") or 0
    if start.get("inode") not in (None, st.get("inode")) or (st["size"] or 0) < off:
        off = 0
        out["note"] = "relay log replaced or truncated during the run; copied from its start"
    if start.get("size") is None:
        out["note"] = "relay log appeared during the run; copied from its start"
        off = 0
    with open(cfg.relay_log, "rb") as src, open(dst, "wb") as d:
        src.seek(off)
        while True:
            b = src.read(1 << 20)
            if not b:
                break
            d.write(b)
    out.update(copied=True, from_offset=off, bytes=dst.stat().st_size)
    return out


def _reattach(run_dir):
    cfg = _config.load()
    h = Handle(run_dir, None, cfg)
    h.meta = util.read_json(h.meta_path, {}) or {}
    h.run_id = h.meta.get("run_id")
    if h.meta.get("stopped"):
        h.stopped = True
    return h
