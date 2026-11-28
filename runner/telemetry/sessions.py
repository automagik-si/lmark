"""omp session.jsonl parser (omp 19.2.1, session format version 3).

What a session file gives, per entry type (checked against real inkling sessions and the omp 18.16 source,
src/session/session-entries.ts and src/session/sub-sessions.ts):
- `message` with role `assistant`: one model request. `message.timestamp` (ms epoch) is the request start,
  `ttft` and `duration` are ms, `completedAt` (ms epoch) the end; `usage` = {input, output, cacheRead, cacheWrite,
  totalTokens, reasoningTokens (only when non-zero), cost}; `stopReason`, `errorMessage`, `responseId` (the engine's
  response id, `chatcmpl-...`); `contextSnapshot.promptTokens`.
- `model_usage`: a model call outside the transcript (title, memory...). Entry `timestamp` is its end; `duration`,
  `ttft` ms; `purpose`; `usage`.
- `custom` / `tool_execution_start` {toolCallId, toolName, startedAt} and `message` role `toolResult`
  {toolCallId, timestamp ms, isError}: one tool call.
- `compaction` {tokensBefore, tokensAfter}: one compaction.
- `session_init` {agent, modelRole, task}: written by subagent sessions.
- Subagent sessions live next to the parent: `<dir>/<name>.jsonl` keeps its children at `<dir>/<name>/<AgentId>.jsonl`,
  nested the same way; `__advisor*.jsonl` there are advisor transcripts, `*.bak` and files with no `session`
  header (changes.jsonl) are not sessions.
"""
import hashlib
import json
from pathlib import Path

from . import util


def _sha256_file(path):
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for b in iter(lambda: f.read(1 << 20), b""):
            h.update(b)
    return h.hexdigest()


def _header(path):
    try:
        with open(path, encoding="utf-8", errors="replace") as f:
            for i, line in enumerate(f):
                if i > 5:
                    break
                try:
                    d = json.loads(line)
                except ValueError:
                    continue
                if isinstance(d, dict) and d.get("type") == "session":
                    return d
    except OSError:
        pass
    return None


def discover(session_paths):
    """Given paths (main sessions, optionally subagent sessions too), return
    [{"path", "key", "kind": main|subagent|advisor, "parent"}], subagent sessions found next to each path."""
    out, seen = [], set()

    def add(p, key, kind, parent):
        rp = Path(p).resolve()
        if rp in seen:
            return
        seen.add(rp)
        out.append({"path": rp, "key": key, "kind": kind, "parent": parent})

    def walk(dir_, parent_key):
        try:
            names = sorted(x.name for x in dir_.iterdir() if x.is_file())
        except OSError:
            return
        for name in names:
            if not name.endswith(".jsonl") or ".bak" in name:
                continue
            p = dir_ / name
            if _header(p) is None:
                continue
            stem = name[:-6]
            key = stem if parent_key == "main" else f"{parent_key}/{stem}"
            kind = "advisor" if stem.startswith("__advisor") else "subagent"
            add(p, key, kind, parent_key)
            sub = dir_ / stem
            if sub.is_dir() and not sub.is_symlink():
                walk(sub, key)

    paths = [Path(p).resolve() for p in session_paths]
    dirs = [str(q)[:-6] + "/" for q in paths if str(q).endswith(".jsonl")]
    n_main = 0
    for rp in paths:
        # A given path inside another given session's folder is a subagent of it; the walk below finds it.
        if any(str(rp).startswith(d) for d in dirs if not d.startswith(str(rp)[:-6] + "/")):
            continue
        if rp in seen:
            continue
        key = "main" if n_main == 0 else rp.stem
        n_main += 1
        add(rp, key, "main", None)
        if str(rp).endswith(".jsonl"):
            walk(Path(str(rp)[:-6]), key)
    for rp in paths:  # given but not reached (a subagent file whose folder walk skipped it)
        if rp not in seen:
            add(rp, rp.stem, "subagent", None)
    return out


def _usage(u):
    u = u or {}

    def g(k):
        v = u.get(k)
        return int(v) if isinstance(v, (int, float)) else None

    cost = u.get("cost")
    return {"input": g("input"), "cache_read": g("cacheRead"), "cache_write": g("cacheWrite"), "output": g("output"),
            "reasoning": g("reasoningTokens"), "has_reasoning_field": "reasoningTokens" in u,
            "cost": float(cost["total"]) if isinstance(cost, dict) and isinstance(cost.get("total"), (int, float))
            else None}


def parse_session(path, key="main", kind="main", parent=None):
    s = {"path": str(path), "key": key, "kind": kind, "parent": parent, "id": None, "cwd": None, "role": None,
         "parent_session": None, "first_user": None, "first_t": None, "last_t": None, "requests": [], "tools": [],
         "compactions": [], "exit": None, "malformed_lines": 0, "sha256": None, "bytes": None}
    try:
        s["sha256"] = _sha256_file(path)
        s["bytes"] = Path(path).stat().st_size
        f = open(path, encoding="utf-8", errors="replace")
    except OSError as e:
        s["error"] = repr(e)[:200]
        return s
    tool_start = {}
    with f:
        for line in f:
            try:
                d = json.loads(line)
            except ValueError:
                s["malformed_lines"] += 1
                continue
            if not isinstance(d, dict):
                continue
            typ = d.get("type")
            et = util.parse_time(d.get("timestamp")) if isinstance(d.get("timestamp"), str) else None
            if et is not None:
                s["first_t"] = et if s["first_t"] is None else min(s["first_t"], et)
                s["last_t"] = et if s["last_t"] is None else max(s["last_t"], et)
            if typ == "session":
                s["id"] = d.get("id")
                s["cwd"] = d.get("cwd")
                s["parent_session"] = d.get("parentSession")
            elif typ == "session_init":
                s["role"] = d.get("agent") or d.get("modelRole")
            elif typ == "compaction":
                s["compactions"].append({"t": et, "tokens_before": d.get("tokensBefore"),
                                         "tokens_after": d.get("tokensAfter"), "method": d.get("method")})
            elif typ == "custom" and d.get("customType") == "tool_execution_start":
                data = d.get("data") or {}
                tid = data.get("toolCallId")
                tool_start[tid] = {"id": tid, "name": data.get("toolName"),
                                   "start": util.parse_time(data.get("startedAt")) or et, "end": None, "error": None}
                s["tools"].append(tool_start[tid])
            elif typ == "custom" and d.get("customType") == "session_exit":
                s["exit"] = (d.get("data") or {}).get("reason")
            elif typ == "model_usage":
                dur = d.get("duration")
                end = et
                start = end - dur / 1000.0 if isinstance(dur, (int, float)) and end is not None else end
                ttft = d.get("ttft")
                s["requests"].append({
                    "kind": "model_usage", "purpose": d.get("purpose"), "start": start,
                    "first_token": start + ttft / 1000.0 if isinstance(ttft, (int, float)) and start else None,
                    "end": end, "stop": d.get("stopReason"), "error": d.get("errorMessage"), "response_id": None,
                    "model": d.get("model"), "prompt_tokens_snapshot": None, **_usage(d.get("usage"))})
            elif typ == "message":
                m = d.get("message") or {}
                role = m.get("role")
                if role == "user" and s["first_user"] is None:
                    text = "".join(c.get("text", "") for c in m.get("content") or [] if isinstance(c, dict)
                                   and c.get("type") == "text") if isinstance(m.get("content"), list) else (
                        m.get("content") if isinstance(m.get("content"), str) else "")
                    s["first_user"] = {"t": util.parse_time(m.get("timestamp")) or et,
                                       "entry_t": et, "text_sha256": hashlib.sha256(text.encode()).hexdigest(),
                                       "text_bytes": len(text.encode())}
                elif role == "assistant":
                    start = util.parse_time(m.get("timestamp"))
                    ttft, dur = m.get("ttft"), m.get("duration")
                    end = util.parse_time(m.get("completedAt"))
                    if end is None and start is not None and isinstance(dur, (int, float)):
                        end = start + dur / 1000.0
                    if end is None:
                        end = et
                    snap = m.get("contextSnapshot") or {}
                    s["requests"].append({
                        "kind": "assistant", "purpose": None, "start": start if start is not None else et,
                        "first_token": start + ttft / 1000.0 if isinstance(ttft, (int, float)) and start else None,
                        "end": end, "stop": m.get("stopReason"), "error": m.get("errorMessage"),
                        "response_id": m.get("responseId"), "model": m.get("model"),
                        "prompt_tokens_snapshot": snap.get("promptTokens"), **_usage(m.get("usage"))})
                elif role == "toolResult":
                    tid = m.get("toolCallId")
                    t = util.parse_time(m.get("timestamp")) or et
                    rec = tool_start.get(tid)
                    if rec is None:
                        rec = {"id": tid, "name": m.get("toolName"), "start": None, "end": None, "error": None}
                        s["tools"].append(rec)
                    rec["end"] = t
                    rec["error"] = bool(m.get("isError"))
    # Tool calls without a start event (older builds): start at the end of the request that asked for them.
    for tl in s["tools"]:
        if tl["start"] is None:
            prior = [r["end"] for r in s["requests"] if r["end"] is not None and tl["end"] is not None
                     and r["end"] <= tl["end"]]
            tl["start"] = max(prior) if prior else tl["end"]
    return s


def load(session_paths):
    return [parse_session(d["path"], d["key"], d["kind"], d["parent"]) for d in discover(session_paths)]


TOKEN_KEYS = ("input", "cache_read", "cache_write", "output", "reasoning")


def totals(requests):
    out = {k: 0 for k in TOKEN_KEYS}
    any_reasoning = False
    for r in requests:
        for k in ("input", "cache_read", "cache_write", "output"):
            out[k] += r.get(k) or 0
        if r.get("has_reasoning_field"):
            any_reasoning = True
            out["reasoning"] += r.get("reasoning") or 0
    if not any_reasoning:
        out["reasoning"] = None
    out["cost"] = sum(r["cost"] for r in requests if r.get("cost") is not None) if any(
        r.get("cost") is not None for r in requests) else None
    out["requests"] = len(requests)
    return out


def in_window(t, t0, t_end, before=1.0, after=0.0):
    return t is not None and t0 - before <= t <= t_end + after


def summary(sessions, t0, t_end):
    """session-summary.json content: per session and in total, run requests (start in [t0 - 1 s, t_end]) apart
    from requests before t0 (warm-up)."""
    out = {"version": 1, "window": {"t0": util.iso(t0), "t_end": util.iso(t_end)}, "sessions": []}
    run_all, pre_all = [], []
    for s in sessions:
        run = [r for r in s["requests"] if in_window(r["start"], t0, t_end)]
        pre = [r for r in s["requests"] if r["start"] is not None and r["start"] < t0 - 1.0]
        run_all += run
        pre_all += pre
        tools = [t for t in s["tools"] if in_window(t["start"], t0, t_end)]
        comp = [c for c in s["compactions"] if in_window(c["t"], t0, t_end, before=0.0)]
        out["sessions"].append({
            "path": s["path"], "sha256": s["sha256"], "bytes": s["bytes"], "key": s["key"], "kind": s["kind"],
            "parent": s["parent"], "id": s["id"], "role": s["role"], "cwd": s["cwd"],
            "first_user": {**s["first_user"], "t": util.iso(s["first_user"]["t"]),
                           "entry_t": util.iso(s["first_user"]["entry_t"])} if s["first_user"] else None,
            "first_t": util.iso(s["first_t"]), "last_t": util.iso(s["last_t"]), "exit": s["exit"],
            "malformed_lines": s["malformed_lines"],
            "run": {**totals(run), "assistant": sum(r["kind"] == "assistant" for r in run),
                    "model_usage": sum(r["kind"] == "model_usage" for r in run),
                    "errors": sum(bool(r["error"]) or r["stop"] in ("error", "aborted") for r in run),
                    "stop_reasons": _count(r["stop"] for r in run),
                    "tool_calls": len(tools), "tool_errors": sum(bool(t["error"]) for t in tools),
                    "compactions": len(comp)},
            "before_t0": totals(pre),
        })
    out["run_totals"] = totals(run_all)
    out["before_t0_totals"] = totals(pre_all)
    return out


def _count(items):
    c = {}
    for x in items:
        c[str(x)] = c.get(str(x), 0) + 1
    return c
