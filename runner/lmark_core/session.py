"""Reading omp's session.jsonl files (main session and subagent sessions) for the run record.

omp 19.2.1 writes one JSON object per line. The shapes used here, as seen in real sessions:
  {"type": "session", "id", "timestamp", "cwd", "parentSession"?}      header; parentSession marks a subagent
  {"type": "message", "timestamp", "message": {"role": "user"|"assistant"|"toolResult", "content": [...],
     "model", "usage": {input, output, cacheRead, cacheWrite, reasoningTokens, cost: {total}}, "stopReason"}}
  {"type": "model_usage", "purpose": "title"|..., "model", "usage": {...}}   omp's own model calls
  {"type": "compaction", ...}
  {"type": "custom", "customType": "tool_execution_start" | "session_exit" | ...}
Subagent sessions live in <main-session-id>/<AgentName>.jsonl; <id>/changes.jsonl is the file-change log.
"""
import calendar
import json
import time
from pathlib import Path


def parse_ts(ts):
    """ISO 8601 (Z) or epoch milliseconds -> epoch seconds (float)."""
    if ts is None:
        return None
    if isinstance(ts, (int, float)):
        return ts / 1000.0 if ts > 1e11 else float(ts)
    s = str(ts)
    try:
        base = calendar.timegm(time.strptime(s[:19], "%Y-%m-%dT%H:%M:%S"))
    except ValueError:
        return None
    frac = 0.0
    if len(s) > 19 and s[19] == ".":
        digits = ""
        for ch in s[20:]:
            if ch.isdigit():
                digits += ch
            else:
                break
        frac = float("0." + digits) if digits else 0.0
    return base + frac


def iso(t):
    if t is None:
        return None
    ms = int(round((t - int(t)) * 1000))
    sec = int(t)
    if ms == 1000:
        sec, ms = sec + 1, 0
    return time.strftime("%Y-%m-%dT%H:%M:%S", time.gmtime(sec)) + f".{ms:03d}Z"


def read_events(path):
    out = []
    try:
        with open(path, "rb") as f:
            for line in f:
                try:
                    out.append(json.loads(line))
                except (json.JSONDecodeError, UnicodeDecodeError):
                    continue
    except OSError:
        pass
    return out


def session_files(session_dir):
    """{"main": [paths], "subagents": [paths]} under a --session-dir."""
    d = Path(session_dir)
    main, subs = [], []
    if not d.is_dir():
        return {"main": main, "subagents": subs}
    for p in sorted(d.rglob("*.jsonl")):
        if p.name == "changes.jsonl" or p.name.startswith("."):
            continue
        head = read_events(p)[:3]
        hdr = next((e for e in head if e.get("type") == "session"), {})
        (subs if hdr.get("parentSession") else main).append(p)
    return {"main": main, "subagents": subs}


def message_text(msg):
    """The text of a message, its text parts joined with no separator (no normalisation)."""
    c = msg.get("content")
    if isinstance(c, str):
        return c
    parts = []
    for item in c or []:
        if isinstance(item, dict) and item.get("type") == "text" and isinstance(item.get("text"), str):
            parts.append(item["text"])
    return "".join(parts)


def first_user_message(paths):
    """(text, epoch seconds) of the first user message across the main session files, or (None, None)."""
    best = None
    for p in paths:
        for e in read_events(p):
            m = e.get("message")
            if e.get("type") == "message" and isinstance(m, dict) and m.get("role") == "user":
                t = parse_ts(e.get("timestamp")) or parse_ts(m.get("timestamp"))
                if best is None or (t is not None and best[1] is not None and t < best[1]):
                    best = (message_text(m), t)
                break
    return best or (None, None)


def _usage_tokens(u):
    u = u or {}
    return {"input": u.get("input"), "cache_read": u.get("cacheRead"), "cache_write": u.get("cacheWrite"),
            "output": u.get("output"), "reasoning": u.get("reasoningTokens")}


def _add(acc, toks):
    for k, v in toks.items():
        if v is None:
            acc.setdefault("_none", set()).add(k)
        else:
            acc[k] = acc.get(k, 0) + v


def summarize(files, t_from=None, t_to=None):
    """Usage over the given session files, counting only events with t_from <= ts <= t_to when given.

    Returns a dict with totals, per-model and auxiliary (model_usage purposes) usage, turns, tool calls,
    compactions, subagent count and the session's last assistant timestamp.
    """
    main, subs = files["main"], files["subagents"]
    tot, per_model, aux = {}, {}, {}
    out = {"turns": 0, "tool_calls": 0, "compactions": 0, "subagents": len(subs), "requests": 0,
           "cost_total": 0.0, "cost_seen": False, "errors": 0, "last_assistant": None, "first_event": None,
           "last_event": None, "stop_reason": None, "models": {}}

    def inside(t):
        return (t_from is None or t is None or t >= t_from - 1e-3) and (t_to is None or t is None or t <= t_to + 1e-3)

    for p in list(main) + list(subs):
        for e in read_events(p):
            t = parse_ts(e.get("timestamp"))
            if t is not None:
                out["first_event"] = t if out["first_event"] is None else min(out["first_event"], t)
                out["last_event"] = t if out["last_event"] is None else max(out["last_event"], t)
            if not inside(t):
                continue
            typ = e.get("type")
            if typ == "compaction":
                out["compactions"] += 1
            elif typ == "model_usage":
                key = e.get("purpose") or "unknown"
                a = aux.setdefault(key, {"purpose": key, "model": e.get("model"), "requests": 0})
                a["requests"] += 1
                _add(a, _usage_tokens(e.get("usage")))
                c = ((e.get("usage") or {}).get("cost") or {}).get("total")
                if c is not None:
                    out["cost_total"] += c
                    out["cost_seen"] = True
            elif typ == "message":
                m = e.get("message") or {}
                if m.get("role") != "assistant":
                    continue
                out["requests"] += 1
                if p in main:
                    out["turns"] += 1
                toks = _usage_tokens(m.get("usage"))
                _add(tot, toks)
                model = m.get("model") or "unknown"
                pm = per_model.setdefault(model, {"model": model, "requests": 0})
                pm["requests"] += 1
                _add(pm, toks)
                c = ((m.get("usage") or {}).get("cost") or {}).get("total")
                if c is not None:
                    out["cost_total"] += c
                    out["cost_seen"] = True
                for item in m.get("content") or []:
                    if isinstance(item, dict) and item.get("type") in ("toolCall", "tool_use", "toolUse"):
                        out["tool_calls"] += 1
                if m.get("errorMessage") or m.get("stopReason") == "error":
                    out["errors"] += 1
                if p in main:
                    out["last_assistant"] = max(out["last_assistant"] or 0, parse_ts(m.get("completedAt")) or t or 0)
                    out["stop_reason"] = m.get("stopReason")
    out["totals"] = tot
    out["per_model"] = list(per_model.values())
    out["auxiliary"] = list(aux.values())
    return out


def count_requests(files):
    """Model requests (assistant messages plus omp's own model_usage calls) with timestamps, for prepare_usage."""
    reqs = []
    for p in list(files["main"]) + list(files["subagents"]):
        for e in read_events(p):
            if e.get("type") == "model_usage":
                reqs.append({"ts": parse_ts(e.get("timestamp")), "purpose": e.get("purpose") or "unknown",
                             "usage": _usage_tokens(e.get("usage"))})
            elif e.get("type") == "message" and (e.get("message") or {}).get("role") == "assistant":
                reqs.append({"ts": parse_ts(e.get("timestamp")), "purpose": "turn",
                             "usage": _usage_tokens((e.get("message") or {}).get("usage"))})
    return reqs


def progress_signature(session_dir):
    """A cheap fingerprint of everything under the session dir (events, tool output logs, change logs)."""
    total, newest, count = 0, 0.0, 0
    d = Path(session_dir)
    if d.is_dir():
        for p in d.rglob("*"):
            try:
                st = p.stat()
            except OSError:
                continue
            if p.is_file():
                total += st.st_size
                count += 1
                newest = max(newest, st.st_mtime)
    return (count, total, newest)


def skills_and_context_files(files):
    """Skills and context files omp reports as loaded, from session events (best effort)."""
    skills, ctx = set(), set()
    for p in files["main"]:
        for e in read_events(p):
            if e.get("type") != "custom":
                continue
            ct = str(e.get("customType") or "")
            data = e.get("data")
            if "skill" in ct and isinstance(data, dict) and data.get("name"):
                skills.add(str(data["name"]))
            if "context" in ct and "file" in ct and isinstance(data, dict) and data.get("path"):
                ctx.add(str(data["path"]))
    return sorted(skills), sorted(ctx)
