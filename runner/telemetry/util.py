"""Small shared helpers: time parsing and formatting, JSON writing, interval arithmetic."""
import calendar
import datetime as _dt
import json
import os
import statistics
from pathlib import Path


def parse_time(x):
    """ISO 8601 string, epoch seconds, or epoch milliseconds -> epoch seconds (float). None stays None."""
    if x is None:
        return None
    if isinstance(x, (int, float)):
        v = float(x)
        return v / 1000.0 if v > 1e11 else v
    s = str(x).strip()
    if not s:
        return None
    if s.startswith("@"):
        return float(s[1:])
    try:
        return float(s)
    except ValueError:
        pass
    if s.endswith("Z"):
        s = s[:-1] + "+00:00"
    d = _dt.datetime.fromisoformat(s)
    if d.tzinfo is None:
        d = d.replace(tzinfo=_dt.timezone.utc)
    return d.timestamp()


def iso(t, ms=True):
    """epoch seconds -> '2026-11-28T18:00:00.123Z'."""
    if t is None:
        return None
    d = _dt.datetime.fromtimestamp(t, tz=_dt.timezone.utc)
    if ms:
        return d.strftime("%Y-%m-%dT%H:%M:%S.") + "%03dZ" % (d.microsecond // 1000)
    return d.strftime("%Y-%m-%dT%H:%M:%SZ")


def naive_to_epoch(text, fmt, utc_offset_s=0.0):
    """Parse a naive local timestamp written with UTC offset `utc_offset_s` into epoch seconds."""
    d = _dt.datetime.strptime(text, fmt)
    return calendar.timegm(d.timetuple()) + d.microsecond / 1e6 - utc_offset_s


def write_json(path, obj):
    path = Path(path)
    path.parent.mkdir(parents=True, exist_ok=True)
    tmp = path.with_name(path.name + ".tmp")
    with open(tmp, "w", encoding="utf-8") as f:
        json.dump(obj, f, indent=1, sort_keys=False)
        f.write("\n")
    os.replace(tmp, path)


def read_json(path, default=None):
    try:
        with open(path, encoding="utf-8") as f:
            return json.load(f)
    except (OSError, ValueError):
        return default


def r(x, nd=3):
    return None if x is None else round(float(x), nd)


def merge(intervals):
    """Sorted, non-overlapping union of (a, b) intervals; empty or inverted ones dropped."""
    out = []
    for a, b in sorted((a, b) for a, b in intervals if a is not None and b is not None and b > a):
        if out and a <= out[-1][1]:
            if b > out[-1][1]:
                out[-1][1] = b
        else:
            out.append([a, b])
    return [(a, b) for a, b in out]


def clip(intervals, lo, hi):
    return [(max(a, lo), min(b, hi)) for a, b in intervals if b > lo and a < hi]


def length(intervals):
    return sum(b - a for a, b in intervals)


def subtract(base, minus):
    """Parts of the merged intervals `base` not covered by the merged intervals `minus`."""
    out = []
    j = 0
    for a, b in base:
        cur = a
        while j < len(minus) and minus[j][1] <= cur:
            j += 1
        k = j
        while k < len(minus) and minus[k][0] < b:
            ma, mb = minus[k]
            if ma > cur:
                out.append((cur, ma))
            cur = max(cur, mb)
            k += 1
        if cur < b:
            out.append((cur, b))
    return out


def pct(values, q):
    vals = sorted(v for v in values if v is not None)
    if not vals:
        return None
    if len(vals) == 1:
        return vals[0]
    return statistics.quantiles(vals, n=100, method="inclusive")[q - 1] if 0 < q < 100 else (
        vals[0] if q <= 0 else vals[-1])
