"""Card energy (RFC-0006 section 5): trapezoid integral of nvidia-smi power.draw per card over [t0, t_end].
Card energy only: host CPU, memory, fans and PSU losses are not measured."""

SCOPE = ("GPU cards only: trapezoid integral of nvidia-smi power.draw per card over t0..t_end; host CPU, "
         "memory, fans and PSU losses are not measured")
MAX_GAP_S = 10.0
MAX_EDGE_S = 3.0


def _interp(p0, p1, t):
    (ta, wa), (tb, wb) = p0, p1
    if tb == ta:
        return wa
    return wa + (wb - wa) * (t - ta) / (tb - ta)


def integrate(points, t0, t_end):
    """points: [(t, watts)] sorted, watts not None. Returns (joules, info) or (None, reason)."""
    pts = [(t, w) for t, w in points if w is not None]
    if len(pts) < 2:
        return None, "fewer than 2 power samples"
    if pts[0][0] - t0 > MAX_EDGE_S or t_end - pts[-1][0] > MAX_EDGE_S:
        return None, "power samples cover %.1f..%.1f s of the window, not its ends" % (pts[0][0] - t0,
                                                                                     pts[-1][0] - t0)
    # Window edges: interpolate between neighbours, or hold the nearest sample when the edge is outside them.
    inside = [p for p in pts if t0 < p[0] < t_end]
    before = [p for p in pts if p[0] <= t0]
    after = [p for p in pts if p[0] >= t_end]
    first_in = inside[0] if inside else (after[0] if after else pts[-1])
    last_in = inside[-1] if inside else (before[-1] if before else pts[0])
    w0 = _interp(before[-1], first_in, t0) if before else pts[0][1]
    w1 = _interp(last_in, after[0], t_end) if after else pts[-1][1]
    seq = [(t0, w0)] + inside + [(t_end, w1)]
    j = 0.0
    gap = 0.0
    for (ta, wa), (tb, wb) in zip(seq, seq[1:]):
        j += (tb - ta) * (wa + wb) / 2.0
        gap = max(gap, tb - ta)
    if gap > MAX_GAP_S:
        return None, "a %.1f s gap in the power samples (more than %.0f s)" % (gap, MAX_GAP_S)
    return j, {"samples": len(inside), "max_gap_s": round(gap, 3)}


def mean_power(points):
    w = [x for _, x in points if x is not None]
    return sum(w) / len(w) if w else None
