"""Wall-time split, classifier version "1" (RFC-0006 section 2).

The window [t0, t_end] is cut into 100 ms ticks (the last one is shorter, so the ticks cover wall_s exactly). Each
tick takes the class active at its centre, in priority order decode > prefill > tool > idle:
- decode: a request of this run is between its first token and its end;
- prefill: a request of this run is between its start and its first token (engine queue time and prompt
  rendering count as prefill: the request is waiting on the engine);
- tool: a tool call is open in session.jsonl (start event to tool result);
- idle: none of these.
Centre sampling is unbiased: each class boundary moves a class total by at most half a tick, and the four totals
sum to wall_s. `busy_s` is, per class, the wall time during which at least one interval of that class was open,
ignoring priority (subagents can overlap). `exact()` computes the same prioritised split without ticks, as the
check of the tick resolution.
"""
import math

from . import util

VERSION = "1"
TICK_S = 0.1
CLASSES = ("decode", "prefill", "tool")


def intervals_from_requests(requests, t_end):
    """requests: [{start, first_token, end}] host epoch -> {"prefill": [...], "decode": [...]} raw intervals.
    A request with no first token is prefill until its end; one with no end runs to t_end."""
    pre, dec = [], []
    for rq in requests:
        a = rq.get("start")
        if a is None:
            continue
        e = rq.get("end")
        e = t_end if e is None else e
        ft = rq.get("first_token")
        if ft is None or ft > e:
            pre.append((a, e))
        else:
            pre.append((a, max(a, ft)))
            dec.append((ft, e))
    return {"prefill": pre, "decode": dec}


def classify(t0, t_end, intervals, tick=TICK_S):
    """intervals: {"decode": [(a, b)], "prefill": [...], "tool": [...]} in host epoch seconds."""
    wall = t_end - t0
    merged = {c: util.merge(util.clip(intervals.get(c, []), t0, t_end)) for c in CLASSES}
    totals = {"decode": 0.0, "prefill": 0.0, "tool": 0.0, "idle": 0.0}
    if wall <= 0:
        return totals, {c: 0.0 for c in CLASSES}
    n = max(1, math.ceil(wall / tick - 1e-9))
    ptr = {c: 0 for c in CLASSES}
    for i in range(n):
        a = t0 + i * tick
        b = t_end if i == n - 1 else min(t_end, a + tick)
        mid = (a + b) / 2
        cls = "idle"
        for c in CLASSES:
            iv = merged[c]
            k = ptr[c]
            while k < len(iv) and iv[k][1] <= mid:
                k += 1
            ptr[c] = k
            if k < len(iv) and iv[k][0] <= mid:
                cls = c
                break
        totals[cls] += b - a
    busy = {c: util.length(merged[c]) for c in CLASSES}
    return totals, busy


def exact(t0, t_end, intervals):
    """The prioritised split computed exactly (no ticks)."""
    merged = {c: util.merge(util.clip(intervals.get(c, []), t0, t_end)) for c in CLASSES}
    dec = merged["decode"]
    pre = util.subtract(merged["prefill"], dec)
    higher = util.merge(dec + merged["prefill"])
    tool = util.subtract(merged["tool"], higher)
    out = {"decode": util.length(dec), "prefill": util.length(pre), "tool": util.length(tool)}
    out["idle"] = max(0.0, (t_end - t0) - sum(out.values()))
    return out


def from_counter_deltas(series, t0, t_end, gen_key, prompt_key, running_key):
    """Engine-counter fallback, 1 s resolution: per scrape interval, decode when the generation counter rose,
    else prefill when the prompt counter rose or a request was running."""
    samples = series.samples_in(t0 - 2.0, t_end + 2.0)
    pre, dec = [], []
    for a, b in zip(samples, samples[1:]):
        g = series.increase(gen_key, a, b)
        p = series.increase(prompt_key, a, b)
        run = series.value(running_key, b) or series.value(running_key, a)
        if g:
            dec.append((a, b))
        elif p or run:
            pre.append((a, b))
    return {"prefill": pre, "decode": dec}
