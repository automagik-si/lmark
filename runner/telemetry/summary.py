"""summarize() and infra_evidence(): from the raw collector files to the RFC-0006 telemetry block.

Field names and shapes follow schemas/measurements-1.schema.json (feat/runner-core). Every null in the block gets a
missing entry {"field": "telemetry.<dotted path>", "reason"}; nulls inside list items use the index,
e.g. telemetry.requests.items[3].first_token. Extra detail that the schema has no place for goes to
artifacts/telemetry/telemetry-detail.json."""
import datetime as _dt
import re
from pathlib import Path

from . import config as _config
from . import energy, readers, remote, sessions, split, util

GRACE_S = 5.0  # infra evidence: events up to this long after t_end still count (collector cadence, clock offset)
ENGINE_WINDOW_PRE_S = 120.0

K_PROMPT = "vllm:prompt_tokens_total"
K_CACHED = "vllm:prompt_tokens_cached_total"
K_COMPUTED = "vllm:prompt_tokens_by_source_total{source=local_compute}"
K_GEN = "vllm:generation_tokens_total"
K_ITER = "vllm:iteration_tokens_total_sum"
K_PREEMPT = "vllm:num_preemptions_total"
K_KV = "vllm:kv_cache_usage_perc"
K_RUN = "vllm:num_requests_running"
K_WAIT = "vllm:num_requests_waiting"
K_HTTP = "http_requests_total"
K_SUCCESS = "vllm:request_success_total"
K_PSTART = "process_start_time_seconds"


# ------------------------------------------------------------------------------------------------ context

class Ctx:
    def __init__(self, run_dir):
        self.cfg = _config.load()
        self.run_dir = Path(run_dir)
        self.tdir = self.run_dir / "artifacts" / "telemetry"
        self.ldir = self.run_dir / "artifacts" / "logs"
        self.meta = util.read_json(self.tdir / "collectors.json", {}) or {}
        st = (self.meta.get("started") or {}).get("snapshot") or {}
        sp = ((self.meta.get("stopped") or {}).get("snapshot")) or {}
        offs = [x["clock"]["offset_s"] for x in (st, sp) if (x.get("clock") or {}).get("offset_s") is not None]
        self.clock_offset = sum(offs) / len(offs) if offs else 0.0
        self.utc_offset = ((st.get("info") or {}).get("utc_offset_s")) or 0
        self.sys_start = (st.get("info") or {}).get("systemd") or {}
        self.sys_stop = (sp.get("info") or {}).get("systemd") or {}
        self.snap_errors = [x.get("error") for x in (st, sp) if x.get("error")]
        self.series = readers.MetricsSeries.load(self.tdir / "vllm-metrics.jsonl", self.clock_offset)
        self.cards = readers.read_nvidia(self.tdir / "nvidia-smi.csv", self.utc_offset, self.clock_offset)
        self.relay = readers.RelayLog.load(self.ldir / "relay.log")
        self.relay_note = ((self.meta.get("stopped") or {}).get("relay") or {}).get("reason")
        self.baseline = util.read_json(self.tdir / "baseline.json")
        self._stream_year = None
        self._stream = None

    def stream(self, year):
        if self._stream_year != year:
            self._stream = readers.EngineStream.load(self.tdir / "engine-log-stream.txt", year, self.utc_offset,
                                                     self.clock_offset)
            self._stream_year = year
        return self._stream

    @property
    def collectors_ran(self):
        return bool(self.meta.get("started"))


def _year(t):
    return _dt.datetime.fromtimestamp(t, tz=_dt.timezone.utc).year


# ------------------------------------------------------------------------------------------------ detectors

def detect_restarts(ctx, ta, tb):
    """[(t, source text)] for engine (re)starts in [ta, tb], one per restart (signals within 120 s merged)."""
    sig = []
    for t, old, new in ctx.series.changes(K_PSTART, ta - 30, tb):
        if old is not None and new is not None and new != old:
            ts = new - ctx.clock_offset
            sig.append((ts if ta - 60 <= ts <= tb else t, "process_start_time_seconds %.0f -> %.0f" % (old, new)))
    st = ctx.stream(_year(ta))
    if st:
        for ln in st.window(ta, tb):
            if ln["src"] == "live" and readers.START_RE.search(ln["text"]):
                sig.append((ln["t"], "engine log: " + ln["text"][:120]))
            if ln["src"] == "live" and readers.TRUNC_RE.search(ln["text"]):
                sig.append((ln["t"], "engine log rewritten: " + ln["text"][:120]))
    a, b = ctx.sys_start, ctx.sys_stop
    if a and b and (a.get("InvocationID") != b.get("InvocationID") or a.get("ExecMainPID") != b.get("ExecMainPID")):
        te = util.parse_time(b.get("ActiveEnterTimestamp") or "") if b.get("ActiveEnterTimestamp") else None
        te = None if te is None else te - ctx.clock_offset
        if te is not None and ta - 60 <= te <= tb:
            sig.append((te, "systemd %s: pid %s -> %s, NRestarts %s -> %s" % (
                ctx.cfg.engine_unit, a.get("ExecMainPID"), b.get("ExecMainPID"), a.get("NRestarts"),
                b.get("NRestarts"))))
    sig.sort()
    out = []
    for t, why in sig:
        if out and t - out[-1][0] <= 120:
            out[-1][1].append(why)
        else:
            out.append((t, [why]))
    return [(t, "; ".join(w)) for t, w in out]


def detect_oom(ctx, ta, tb):
    """[(t, text)]: CUDA OOM in the engine log (repeats within 5 s merged), build-host kernel OOM kills, and the
    engine unit ending with Result=oom-kill. The inference host's kernel log is not readable from the container."""
    ev = []
    st = ctx.stream(_year(ta))
    if st:
        hits = [(ln["t"], ln["text"]) for ln in st.window(ta, tb) if readers.OOM_RE.search(ln["text"])]
        last = None
        for t, text in sorted(hits):
            if last is None or t - last > 5:
                ev.append((t, "engine log: " + text[:140]))
            last = t
    kills = readers.host_oom_kills(ctx.cfg, ta, tb)
    for t, pid, name in kills or ():
        ev.append((t, "build-host kernel OOM kill: pid %d (%s)" % (pid, name)))
    if (ctx.sys_stop or {}).get("Result") == "oom-kill":
        ev.append((tb, "systemd %s Result=oom-kill" % ctx.cfg.engine_unit))
    return sorted(ev), kills is not None


def scrape_failures(ctx, ta, tb):
    """Engine /metrics failures in [ta, tb] that count as a failed health check: connection refused or reset,
    or 3+ consecutive failed scrapes (each waits up to 5 s)."""
    errs = ctx.series.errors_in(ta, tb)
    if not errs:
        return []
    hard = [e for e in errs if re.search(r"Refused|Reset|RemoteDisconnected|BrokenPipe|HTTP 5", e[1])]
    allt = sorted([t for t, _ in errs] + ctx.series.samples_in(ta, tb))
    good = set(ctx.series.samples_in(ta, tb))
    run, best = 0, 0
    for t in allt:
        run = 0 if t in good else run + 1
        best = max(best, run)
    if hard or best >= 3:
        return errs
    return []


# ------------------------------------------------------------------------------------------------ infra evidence

def infra_evidence(run_dir, t_end_iso, window_s=120):
    """Evidence lines per RFC-0003 section 7 for [t_end - window_s, t_end + 5 s]; [] when none."""
    ctx = Ctx(run_dir)
    t_end = util.parse_time(t_end_iso)
    ta, tb = t_end - window_s, t_end + GRACE_S
    lines = []
    if not ctx.sys_stop:  # not stopped yet, or the stop snapshot failed: take one now
        snap = remote.snapshot(ctx.cfg)
        if snap.get("error"):
            lines.append("host failure: inference container unreachable at %s: %s" % (
                util.iso(snap["t"]), snap["error"][:160]))
        else:
            ctx.sys_stop = (snap.get("info") or {}).get("systemd") or {}
    for t, why in detect_restarts(ctx, ta, tb):
        lines.append("engine restarted at %s: %s" % (util.iso(t), why))
    if ctx.sys_stop and ctx.sys_stop.get("LoadState", "loaded") == "loaded" and \
            ctx.sys_stop.get("ActiveState") not in (None, "active"):
        lines.append("engine health check failed: unit %s is %s/%s (Result=%s)" % (
            ctx.cfg.engine_unit, ctx.sys_stop.get("ActiveState"), ctx.sys_stop.get("SubState"),
            ctx.sys_stop.get("Result")))
    fails = scrape_failures(ctx, ta, tb)
    if fails:
        lines.append("engine health check failed: %d failed /metrics scrapes from %s to %s, first: %s" % (
            len(fails), util.iso(fails[0][0]), util.iso(fails[-1][0]), fails[0][1][:120]))
    st = ctx.stream(_year(ta))
    if st:
        fatal = [ln for ln in st.window(ta, tb) if readers.FATAL_RE.search(ln["text"])]
        if fatal:
            lines.append("engine health check failed: engine log at %s: %s" % (util.iso(fatal[0]["t"]),
                                                                              fatal[0]["text"][:140]))
    if ctx.relay is not None:
        for e in ctx.relay.of("drop", ta, tb):
            rq = e.get("req") or {}
            lines.append("relay dropped a connection mid-stream at %s: conn %s, %s side (%s), request %s %s "
                         "started %s, %s response bytes" % (
                             util.iso(e["t"]), e.get("c"), e.get("side"), e.get("how"), rq.get("method"),
                             rq.get("path"), util.iso(rq.get("t_start")), rq.get("resp_body")))
        for e in ctx.relay.of("relay_start", ta, tb):
            lines.append("relay restarted at %s (pid %s, previous %s)" % (util.iso(e["t"]), e.get("pid"),
                                                                          e.get("prev")))
        for e in ctx.relay.of("relay_stopping", ta, tb):
            lines.append("relay stopped at %s with %s open connections" % (util.iso(e["t"]), e.get("active")))
    ooms, _ = detect_oom(ctx, ta, tb)
    for t, why in ooms:
        lines.append("host failure: out of memory at %s: %s" % (util.iso(t), why))
    return lines


# ------------------------------------------------------------------------------------------------ builder

class Block:
    def __init__(self):
        self.reasons = {}  # dotted path (or with [*]) -> reason
        self.sources = {}
        self.checks = []

    def why(self, path, reason):
        self.reasons.setdefault(path, reason)

    def src(self, path, source):
        self.sources[path] = source

    def check(self, field, values, note, chosen=None):
        vals = {k: v for k, v in values.items() if isinstance(v, (int, float))}
        if len(vals) < 2:
            return
        ks = list(vals)
        a = vals[chosen] if chosen in vals else vals[ks[0]]
        b = [vals[k] for k in ks if k != (chosen if chosen in vals else ks[0])][0]
        diff = a - b
        tag = "agree" if abs(diff) < 1e-9 else "disagree"
        self.checks.append({"field": field, "values": {k: _num(v) for k, v in vals.items()},
                            "difference": _num(diff), "note": "%s: %s" % (tag, note)})

    def missing(self, block):
        out = []

        def walk(obj, path, starpath):
            if obj is None:
                reason = self.reasons.get(path) or self.reasons.get(starpath) or "not measured"
                out.append({"field": "telemetry." + path, "reason": reason})
                return
            if isinstance(obj, dict):
                for k, v in obj.items():
                    if path == "" and k in ("sources", "cross_checks"):
                        continue
                    walk(v, (path + "." + k) if path else k, (starpath + "." + k) if starpath else k)
            elif isinstance(obj, list):
                for i, v in enumerate(obj):
                    walk(v, "%s[%d]" % (path, i), starpath + "[*]")

        walk(block, "", "")
        return out


def _num(v):
    if isinstance(v, float) and v == int(v) and abs(v) < 2 ** 53:
        return int(v)
    return round(v, 6) if isinstance(v, float) else v


def _int(v):
    return None if v is None else int(round(v))


# ------------------------------------------------------------------------------------------------ summarize

def summarize(run_dir, t0_iso, t_end_iso, session_paths):
    """The telemetry block (RFC-0006 sections 2-7) and its missing entries. Also writes
    artifacts/telemetry/session-summary.json, artifacts/telemetry/telemetry-detail.json and the engine log
    excerpt artifacts/logs/engine.log (t0 - 120 s to t_end)."""
    ctx = Ctx(run_dir)
    t0, t_end = util.parse_time(t0_iso), util.parse_time(t_end_iso)
    wall = t_end - t0
    B = Block()
    detail = {"version": 1, "window": {"t0": util.iso(t0), "t_end": util.iso(t_end), "wall_s": util.r(wall)},
              "clock_offset_s": ctx.clock_offset}

    # ---- sessions
    sess = sessions.load(session_paths or [])
    ssum = sessions.summary(sess, t0, t_end)
    util.write_json(ctx.tdir / "session-summary.json", ssum)
    run_reqs = []
    for s in sess:
        for rq in s["requests"]:
            if sessions.in_window(rq["start"], t0, t_end):
                run_reqs.append(dict(rq, session=s["key"]))
    run_reqs.sort(key=lambda x: x["start"])
    tools = [(tl["start"], tl["end"] if tl["end"] is not None else t_end) for s in sess for tl in s["tools"]
             if tl["start"] is not None and tl["start"] <= t_end and (tl["end"] is None or tl["end"] >= t0)]
    have_sessions = bool(sess) and any(s.get("sha256") for s in sess)

    # ---- engine window samples
    S = ctx.series
    base_t = S.sample_at_or_before(t0)
    end_t = S.sample_at_or_after(t_end + 1.0) or S.sample_at_or_after(t_end)
    eng_ok = base_t is not None and end_t is not None
    eng_reason = None
    if not ctx.collectors_ran:
        eng_reason = "telemetry collectors did not run (no collectors.json)"
    elif base_t is None:
        eng_reason = "no engine sample at or before t0"
    elif end_t is None:
        eng_reason = "no engine sample after t_end"
    detail["engine_window"] = {"base_sample": util.iso(base_t), "end_sample": util.iso(end_t),
                               "samples": len(S.samples_in(t0, t_end)), "errors": len(S.errors_in(t0, t_end)),
                               "headers": [h.get("info", {}).get("vllm:cache_config_info", {}).get(
                                   "kv_cache_size_tokens") for _, h in S.headers][:3]}

    # ---- exclusivity
    exclusive, ex_reason = None, None
    if eng_ok:
        E = S.sum_increase(K_HTTP, base_t, end_t, lambda k: "method=POST" in k)
        e_src = "http_requests_total{method=POST}"
        if E is None:
            E = S.sum_increase(K_SUCCESS, base_t, end_t)
            e_src = "vllm:request_success_total (aborted requests not counted)"
        run0 = (S.sum_value(K_RUN, base_t) or 0) + (S.sum_value(K_WAIT, base_t) or 0)
        n_sess = len(run_reqs)
        R = len(ctx.relay.requests(t0 - 1.0, t_end)) if ctx.relay is not None else None
        detail["exclusive_rule"] = {"engine_requests": _int(E), "engine_counter": e_src, "session_requests": n_sess,
                                    "relay_requests": R, "running_or_waiting_at_t0": _int(run0)}
        if E is None:
            ex_reason = "engine request counter not found in the scrape"
        elif not have_sessions:
            ex_reason = "no session file to compare the engine request count with"
        else:
            exclusive = (E <= n_sess) and not run0
            if not exclusive:
                ex_reason = "engine served %d requests in the window, the run's sessions made %d%s" % (
                    E, n_sess, "; %d running or waiting at t0" % run0 if run0 else "")
        B.check("requests.count", {"vllm": E, "omp": n_sess, "relay": R},
                "model requests in the window: engine %s, session.jsonl, relay POSTs" % e_src, chosen="vllm")
    else:
        ex_reason = eng_reason
    B.src("exclusive", "rule: engine POST requests in [t0, t_end] <= requests in the run's session files, and "
                       "none running or waiting at t0")
    if exclusive is None:
        B.why("exclusive", ex_reason or "not measured")
    eng_use = eng_ok and exclusive is True
    eng_null = eng_reason if not eng_ok else ("engine not exclusive during the run: %s" % ex_reason
                                              if exclusive is False else ex_reason)

    # ---- requests: relay, else session
    relay_ok = ctx.relay is not None and bool(ctx.relay.events)
    by_id = {rq["response_id"]: rq for rq in run_reqs if rq.get("response_id")}
    items, req_src = [], None
    if relay_ok:
        rel = ctx.relay.requests(t0 - 1.0, t_end)
        if exclusive is not True:
            rel = [x for x in rel if x.get("id") in by_id]
        if rel or not run_reqs:
            req_src = "relay"
            for x in rel:
                u = x.get("usage") or {}
                srq = by_id.get(x.get("id"))
                items.append({"start": x["t_start"], "first_token": x.get("t_first_body"),
                              "end": x.get("t_end"), "prompt_tokens": u.get("prompt_tokens"),
                              "cached_tokens": u.get("cached_tokens"),
                              "output_tokens": u.get("completion_tokens"),
                              "reasoning_tokens": u.get("reasoning_tokens"), "id": x.get("id"),
                              "session": srq["session"] if srq else None, "kind": srq["kind"] if srq else None,
                              "dropped": x.get("dropped"), "status": x.get("status")})
    if req_src is None and run_reqs:
        req_src = "session"
        for rq in run_reqs:
            pt = rq["input"] + rq["cache_read"] if rq["input"] is not None and rq["cache_read"] is not None else None
            items.append({"start": rq["start"], "first_token": rq["first_token"], "end": rq["end"],
                          "prompt_tokens": pt, "cached_tokens": rq["cache_read"], "output_tokens": rq["output"],
                          "reasoning_tokens": rq["reasoning"], "id": rq.get("response_id"),
                          "session": rq["session"], "kind": rq["kind"], "dropped": None, "status": None})
    req_why = {"relay": "relay log (request start, first body byte, end; token counts from the engine's usage "
                        "in the stream)",
               "session": "session.jsonl (message timestamp, ttft, completedAt, usage)"}
    if req_src:
        requests_block = {"count": len(items), "items": [
            {"start": util.iso(x["start"]), "first_token": util.iso(x["first_token"]), "end": util.iso(x["end"]),
             "prompt_tokens": x["prompt_tokens"], "output_tokens": x["output_tokens"]} for x in items]}
        B.src("requests", req_why[req_src])
        B.why("requests.items[*].first_token", "no first token: the request ended before its first byte")
        B.why("requests.items[*].end", "the request had not ended at t_end")
        B.why("requests.items[*].prompt_tokens", "no usage reported for this request (failed or aborted)")
        B.why("requests.items[*].output_tokens", "no usage reported for this request (failed or aborted)")
    else:
        requests_block = None
        B.why("requests", "no relay log and no session requests in the window")
    detail["requests"] = [dict(x, start=util.iso(x["start"]), first_token=util.iso(x["first_token"]),
                               end=util.iso(x["end"])) for x in items]

    # ---- wall split
    split_src, ivs = None, None
    if req_src:
        ivs = split.intervals_from_requests(items, t_end)
        split_src = req_src
    elif eng_use:
        ivs = split.from_counter_deltas(S, t0, t_end, K_GEN, K_PROMPT, K_RUN)
        split_src = "engine-counters"
    if ivs is not None and wall > 0:
        ivs["tool"] = tools
        ticks, busy = split.classify(t0, t_end, ivs)
        ex = split.exact(t0, t_end, ivs)
        wall_split = {k: util.r(ticks[k]) for k in ("prefill", "decode", "tool", "idle")}
        busy_block = {k: util.r(busy[k]) for k in ("prefill", "decode", "tool")}
        res = {"relay": "100 ms ticks; request phases from the relay stream (ms timestamps, first body byte "
                        "ends prefill)",
               "session": "100 ms ticks; request phases from session.jsonl (ms timestamps; ttft ends prefill)",
               "engine-counters": "100 ms ticks; request phases from 1 s engine counter deltas (1 s resolution)"}
        B.src("wall_split_s", "split_version 1, centre-of-tick, priority decode > prefill > tool > idle; " +
              res[split_src] + "; tool from session.jsonl")
        B.src("busy_s", "union per class without priority, same intervals as wall_split_s")
        B.check("wall_split_s.sum", {"ticks": sum(ticks.values()), "wall_s": wall},
                "the four classes sum to wall_s", chosen="ticks")
        for k in ("prefill", "decode", "tool", "idle"):
            B.check("wall_split_s." + k, {"ticks": ticks[k], "exact": ex[k]},
                    "100 ms tick split vs the same split computed without ticks", chosen="ticks")
        detail["split"] = {"source": split_src, "tick_s": split.TICK_S, "exact_s": {k: util.r(v) for k, v in
                                                                                     ex.items()}}
        if split_src != "engine-counters" and eng_use:
            alt = split.from_counter_deltas(S, t0, t_end, K_GEN, K_PROMPT, K_RUN)
            alt_busy = util.length(util.merge(util.clip(alt["decode"], t0, t_end)))
            B.check("busy_s.decode", {split_src: busy["decode"], "vllm": alt_busy},
                    "decode time vs seconds in which the engine generation counter rose (1 s resolution)",
                    chosen=split_src)
    else:
        wall_split, busy_block = None, None
        why = "wall_s <= 0" if wall <= 0 else "no request timing: no relay log, no session requests, no exclusive " \
                                              "engine samples"
        B.why("wall_split_s", why)
        B.why("busy_s", why)

    # ---- tokens
    ses_tot = sessions.totals(run_reqs)
    d = {}
    if eng_use:
        d["prompt"] = S.increase(K_PROMPT, base_t, end_t)
        d["cached"] = S.increase(K_CACHED, base_t, end_t)
        d["computed"] = S.increase(K_COMPUTED, base_t, end_t)
        if d["computed"] is None and d["prompt"] is not None and d["cached"] is not None:
            d["computed"] = d["prompt"] - d["cached"]
        d["gen"] = S.increase(K_GEN, base_t, end_t)
        d["iter"] = S.increase(K_ITER, base_t, end_t)
    tok = {}
    for field, ek, sk in (("input", "computed", "input"), ("cache_read", "cached", "cache_read"),
                          ("output", "gen", "output")):
        ev = d.get(ek)
        sv = ses_tot.get(sk) if have_sessions else None
        if ev is not None:
            tok[field] = _int(ev)
            B.src("tokens." + field, "vllm (%s delta over the window); session.jsonl as cross-check" % {
                "computed": K_COMPUTED, "cached": K_CACHED, "gen": K_GEN}[ek])
            B.check("tokens." + field, {"vllm": ev, "omp": sv}, "engine counter vs session.jsonl usage; engine wins",
                    chosen="vllm")
        elif sv is not None and have_sessions:
            tok[field] = int(sv)
            B.src("tokens." + field, "omp session.jsonl usage" + ("" if eng_ok else "; no engine samples")
                  + ("; engine not exclusive" if exclusive is False else ""))
        else:
            tok[field] = None
            B.why("tokens." + field, eng_null or "no session usage")
    if have_sessions and any((rq["cache_write"] or 0) > 0 for rq in run_reqs):
        tok["cache_write"] = int(ses_tot["cache_write"])
        B.src("tokens.cache_write", "omp session.jsonl usage")
    else:
        tok["cache_write"] = None
        B.why("tokens.cache_write", "not reported: the OpenAI-compatible API has no cache-write count (omp records "
                                    "0 for every request); vLLM's prefix cache stores computed tokens implicitly")
    rel_reason = [x.get("reasoning_tokens") for x in items] if req_src == "relay" else []
    if req_src == "relay" and items and all(v is not None for v in rel_reason):
        tok["reasoning"] = int(sum(rel_reason))
        B.src("tokens.reasoning", "vllm usage.completion_tokens_details.reasoning_tokens per request, read at the "
                                  "relay")
        B.check("tokens.reasoning", {"vllm": tok["reasoning"], "omp": ses_tot["reasoning"]},
                "engine usage at the relay vs session.jsonl reasoningTokens", chosen="vllm")
    elif ses_tot.get("reasoning") is not None:
        tok["reasoning"] = int(ses_tot["reasoning"])
        B.src("tokens.reasoning", "omp session.jsonl usage.reasoningTokens (absent on a message = 0)")
    else:
        tok["reasoning"] = None
        B.why("tokens.reasoning", "no request in the window reported reasoning tokens")
    tok["prefill_computed"] = _int(d.get("computed"))
    tok["prefill_cached"] = _int(d.get("cached"))
    B.src("tokens.prefill_computed", "vllm %s delta" % K_COMPUTED)
    B.src("tokens.prefill_cached", "vllm %s delta" % K_CACHED)
    if tok["prefill_computed"] is None:
        B.why("tokens.prefill_computed", eng_null or "engine counter missing")
    if tok["prefill_cached"] is None:
        B.why("tokens.prefill_cached", eng_null or "engine counter missing")
    if d.get("iter") is not None and d.get("gen") is not None and d.get("computed") is not None:
        B.check("tokens.prefill_computed", {"vllm": d["computed"], "vllm_iteration": d["iter"] - d["gen"]},
                "per-request computed prompt tokens vs all scheduled prefill tokens (iteration_tokens_total_sum - "
                "generation); a difference is prefill recomputed after preemption", chosen="vllm")
    if req_src == "relay" and eng_use:
        rp = [x["prompt_tokens"] for x in items]
        ro = [x["output_tokens"] for x in items]
        if items and all(v is not None for v in rp + ro):
            B.check("tokens.prompt_total", {"vllm": d.get("prompt"), "relay": sum(rp)},
                    "engine prompt counter vs sum of per-request usage seen at the relay", chosen="vllm")
            B.check("tokens.output_total", {"vllm": d.get("gen"), "relay": sum(ro)},
                    "engine generation counter vs sum of per-request usage seen at the relay", chosen="vllm")
    if tok["prefill_computed"] is not None and tok["prefill_cached"] is not None:
        den = tok["prefill_computed"] + tok["prefill_cached"]
        chr_ = util.r(tok["prefill_cached"] / den, 6) if den > 0 else None
        if chr_ is None:
            B.why("cache_hit_rate", "no prompt tokens in the window")
    else:
        chr_ = None
        B.why("cache_hit_rate", eng_null or "engine prompt counters missing")
    B.src("cache_hit_rate", "prefill_cached / (prefill_cached + prefill_computed), vllm")

    # ---- turns (assistant messages)
    by_id_items = {x["id"]: x for x in items if x.get("id")}
    turn_items = []
    for rq in run_reqs:
        if rq["kind"] != "assistant":
            continue
        x = by_id_items.get(rq.get("response_id")) if req_src == "relay" else None
        if x is not None:
            st, ft, en = x["start"], x["first_token"], x["end"]
            pt, ct, out = x["prompt_tokens"], x["cached_tokens"], x["output_tokens"]
        else:
            st, ft, en = rq["start"], rq["first_token"], rq["end"]
            pt = rq["input"] + rq["cache_read"] if rq["input"] is not None and rq["cache_read"] is not None else None
            ct, out = rq["cache_read"], rq["output"]
        dec = (en - ft) if en is not None and ft is not None else None
        turn_items.append({"ttft_s": util.r(ft - st) if ft is not None and st is not None else None,
                           "prefill_computed": pt - ct if pt is not None and ct is not None else None,
                           "prefill_cached": ct,
                           "decode_tok_s": util.r(out / dec, 2) if out is not None and dec and dec > 0.05 else None})
    if have_sessions:
        turns_block = {"count": len(turn_items), "items": turn_items}
        B.src("turns", "assistant messages in session.jsonl; timing and tokens from the relay record with the same "
                       "response id when present, else from session.jsonl")
        B.why("turns.items[*].ttft_s", "no first token recorded for this turn")
        B.why("turns.items[*].decode_tok_s", "no first token, no output count, or a decode phase under 50 ms")
        B.why("turns.items[*].prefill_computed", "no usage reported for this turn")
        B.why("turns.items[*].prefill_cached", "no usage reported for this turn")
    else:
        turns_block = None
        B.why("turns", "no session file")
    detail["turns_summary"] = {"ttft_s_p50": util.pct([t["ttft_s"] for t in turn_items], 50),
                               "ttft_s_max": max([t["ttft_s"] for t in turn_items if t["ttft_s"] is not None],
                                                 default=None),
                               "decode_tok_s_p50": util.pct([t["decode_tok_s"] for t in turn_items], 50)}

    # ---- peak context
    pts = [x["prompt_tokens"] for x in items if x.get("prompt_tokens") is not None]
    peak = max(pts) if pts else None
    if peak is None:
        B.why("peak_context_tokens", "no request reported its prompt size")
    B.src("peak_context_tokens", "largest prompt_tokens of any request, " + (req_why.get(req_src) or "-"))

    # ---- events from sessions
    comps = sorted(c["t"] for s in sess for c in s["compactions"] if sessions.in_window(c["t"], t0, t_end, 0.0))
    comp_block = {"count": len(comps), "timestamps": [util.iso(t) for t in comps]} if have_sessions else None
    if comp_block is None:
        B.why("compactions", "no session file")
    B.src("compactions", "compaction entries in session.jsonl (main and subagent sessions)")
    subs = []
    for s in sess:
        if s["kind"] != "subagent":
            continue
        rq = [r for r in s["requests"] if sessions.in_window(r["start"], t0, t_end)]
        if not rq and not sessions.in_window(s["first_t"], t0, t_end, 0.0):
            continue
        tt = sessions.totals(rq)
        subs.append({"role": s["role"] or s["key"], "start": util.iso(s["first_t"]), "end": util.iso(s["last_t"]),
                     "tokens": int(tt["input"] + tt["cache_read"] + tt["cache_write"] + tt["output"])})
    sub_block = {"count": len(subs), "items": subs} if have_sessions else None
    if sub_block is None:
        B.why("subagents", "no session file")
    B.src("subagents", "subagent sessions next to the main session (<session>/<AgentId>.jsonl); role from "
                       "session_init.agent; tokens = input + cache_read + cache_write + output")
    B.why("subagents.items[*].role", "the subagent session has no session_init entry")

    # ---- engine events
    pre = S.increase(K_PREEMPT, base_t, end_t) if eng_use else None
    if pre is None:
        B.why("preemptions", eng_null or "preemption counter not in the scrape")
    B.src("preemptions", "vllm %s delta" % K_PREEMPT)
    kv = S.max_in(K_KV, base_t, end_t) if eng_use else None
    if kv is None:
        B.why("kv_peak_fraction", eng_null or "KV gauge not in the scrape")
    B.src("kv_peak_fraction", "vllm %s, max of 1 s samples (a spike shorter than 1 s can be missed)" % K_KV)

    if ctx.collectors_ran:
        rs = detect_restarts(ctx, t0, t_end)
        restarts = {"count": len(rs), "timestamps": [util.iso(t) for t, _ in rs]}
        detail["engine_restarts"] = [{"t": util.iso(t), "why": w} for t, w in rs]
    else:
        restarts = None
        B.why("engine_restarts", "telemetry collectors did not run")
    B.src("engine_restarts", "process_start_time_seconds changes in the 1 s scrape, engine start lines in the "
                             "engine log, systemd %s InvocationID/ExecMainPID at start and stop" % ctx.cfg.engine_unit)
    if ctx.collectors_ran:
        ooms, host_ok = detect_oom(ctx, t0, t_end)
        oom = len(ooms)
        detail["oom_events"] = [{"t": util.iso(t), "why": w} for t, w in ooms]
    else:
        oom, host_ok = None, False
        B.why("oom_events", "telemetry collectors did not run")
    B.src("oom_events", "engine log (CUDA OOM), systemd unit Result, build-host kernel log%s; the inference host's "
                        "kernel log is not readable from the container (dmesg_restrict=1)" % (
                            "" if host_ok else " (not readable this run)"))
    if ctx.relay is not None:
        drops = ctx.relay.of("drop", t0, t_end)
        relay_drops = len(drops)
        detail["relay"] = {"drops": drops, "aborts": ctx.relay.of("abort", t0, t_end),
                           "connections_opened": len(ctx.relay.of("open", t0, t_end)),
                           "relay_starts": ctx.relay.of("relay_start", t0, t_end)}
        B.src("relay_drops", "relay log: connections closed with a response in flight by the server, pump or relay "
                             "side (client aborts are not drops)")
    else:
        relay_drops = None
        B.why("relay_drops", ctx.relay_note or "no relay log for this run")
        B.src("relay_drops", "relay log")

    # ---- energy
    energy_block = _energy(ctx, t0, t_end, exclusive, ex_reason, B, detail)

    # ---- engine log excerpt
    _excerpt(ctx, t0, t_end, detail)

    block = {
        "wall_split_s": wall_split, "busy_s": busy_block, "split_version": split.VERSION if wall_split else None,
        "tokens": tok, "cache_hit_rate": chr_, "requests": requests_block, "turns": turns_block,
        "peak_context_tokens": peak, "compactions": comp_block, "subagents": sub_block,
        "preemptions": _int(pre), "kv_peak_fraction": util.r(kv, 6) if kv is not None else None,
        "engine_restarts": restarts, "oom_events": oom, "relay_drops": relay_drops, "energy": energy_block,
        "exclusive": exclusive, "sources": None, "cross_checks": None,
    }
    if not wall_split:
        B.why("split_version", "no split computed")
    block["sources"] = dict(sorted(B.sources.items()))
    block["cross_checks"] = B.checks
    missing = B.missing(block)
    detail["missing"] = missing
    util.write_json(ctx.tdir / "telemetry-detail.json", detail)
    return block, missing


def _energy(ctx, t0, t_end, exclusive, ex_reason, B, detail):
    B.src("energy", "nvidia-smi power.draw sampled every %d ms on the inference host" % ctx.cfg.gpu_every_ms)
    idle = None
    if ctx.baseline and ctx.baseline.get("cards"):
        idle = [{"index": c["index"], "w": c["mean_w"]} for c in ctx.baseline["cards"]]
        B.src("energy.idle_w", "baseline.json: mean power.draw per card over %s s at the start of Prepare, engine "
                               "loaded and idle%s" % (ctx.baseline.get("duration_s"),
                                                      "" if ctx.baseline.get("idle") else
                                                      " (NOT idle: utilisation or engine activity seen)"))
        B.why("energy.idle_w[*].w", "no power samples for this card during the baseline")
    else:
        B.why("energy.idle_w", "no baseline.json (baseline() was not run)")
    if not ctx.cards:
        reason = "no GPU samples (nvidia-smi.csv missing or empty)"
        B.why("energy.card_j", reason)
        B.why("energy.card_kwh", reason)
        return {"card_j": None, "card_kwh": None, "idle_w": idle, "scope": energy.SCOPE}
    per, total, reasons = [], 0.0, []
    info = {}
    for idx in sorted(ctx.cards):
        j, inf = energy.integrate([(t, w) for t, w, _, _ in ctx.cards[idx]], t0, t_end)
        if j is None:
            reasons.append("card %d: %s" % (idx, inf))
            per.append({"index": idx, "j": None})
            total = None
        else:
            per.append({"index": idx, "j": util.r(j, 1)})
            info[idx] = inf
            if total is not None:
                total += j
    if exclusive is False:
        reason = "engine not exclusive during the run (%s): card energy includes another workload" % ex_reason
        B.why("energy.card_j", reason)
        B.why("energy.card_kwh", reason)
        detail["energy_if_exclusive"] = {"per_card": per, "total_j": total}
        return {"card_j": None, "card_kwh": None, "idle_w": idle, "scope": energy.SCOPE}
    for p in per:
        if p["j"] is None:
            B.why("energy.card_j.per_card[%d].j" % per.index(p), "; ".join(reasons))
    if total is None:
        B.why("energy.card_j.total", "; ".join(reasons))
        B.why("energy.card_kwh", "; ".join(reasons))
    B.src("energy.card_j", "trapezoid integral of power.draw per card over t0..t_end (edges interpolated)")
    kwh = util.r(total / 3.6e6, 9) if total is not None else None
    if total is not None and idle and all(c["w"] is not None for c in idle):
        above = total - sum(c["w"] for c in idle) * (t_end - t0)
        detail["energy"] = {"above_idle_j": util.r(above, 1), "samples": info}
    return {"card_j": {"total": util.r(total, 1) if total is not None else None, "per_card": per},
            "card_kwh": kwh, "idle_w": idle, "scope": energy.SCOPE}


def _excerpt(ctx, t0, t_end, detail):
    st = ctx.stream(_year(t0))
    dst = ctx.ldir / "engine.log"
    if st is None:
        detail["engine_log"] = "no engine-log-stream.txt"
        return
    lines = st.window(t0 - ENGINE_WINDOW_PRE_S, t_end + GRACE_S)
    with open(dst, "w", encoding="utf-8") as f:
        f.write("# engine log %s, %s - 120 s to t_end + 5 s; prefix = host receive time ('~' = backlog line, time "
                "from the last vLLM timestamp)\n" % (ctx.cfg.engine_log, util.iso(t0)))
        for ln in lines:
            mark = "~" if ln["src"] == "backlog" else " "
            f.write("%s%s %s\n" % (mark, util.iso(ln["t"]), ln["text"]))
    detail["engine_log"] = {"lines": len(lines), "live_from": util.iso(st.live_start()),
                            "stream_end": util.iso(st.stream_end())}
