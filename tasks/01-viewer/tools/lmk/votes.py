"""Arena votes (fixtures/arena/votes.json) drawn from latent run strengths.

Voters come in three kinds: careful (most), quick (noisier) and random clickers (fail quality
checks and get purged). About one pair in four is a quality check with a strong-consensus answer.
A Bradley-Terry fit over the counted votes recovers the latent order.
"""

import datetime as dt
import hashlib
import math

from . import config as C
from .data import iso, parse, rng_for


def _sig(x):
    return 1.0 / (1.0 + math.exp(-x))


def _outcome(rng, kind, ta, tb):
    if kind == "random":
        x = rng.random()
        return "tie" if x < 0.05 else ("A" if x < 0.525 else "B")
    d = (ta - tb) * (0.6 if kind == "quick" else 1.0)
    p_tie = 0.12 * math.exp(-abs(ta - tb) / 1.2)
    if ta < -0.7 and tb < -0.7:
        p_bb = 0.22
    elif min(ta, tb) < -0.7:
        p_bb = 0.04
    else:
        p_bb = 0.012
    x = rng.random()
    if x < p_bb:
        return "both_bad"
    if x < p_bb + p_tie:
        return "tie"
    return "A" if rng.random() < _sig(d) else "B"


def make_votes(set_name, results, latents, attempt=0):
    cfg = C.SETS[set_name]
    rng = rng_for(f"votes|{set_name}|{attempt}")
    w0, w1 = parse(cfg["vote_window"][0]), parse(cfg["vote_window"][1])
    span = (w1 - w0).total_seconds()
    pool = {}
    for r in results:
        if not r["gate"]["passed"]:
            continue
        lat = latents[r["run"]]
        avail = parse(r["times"]["scored_at"]) + dt.timedelta(hours=2)
        pool.setdefault(r["task"], []).append({"run": r["run"], "system": r["system"]["id"], "avail": avail,
                                               "theta": lat["arena"], "late": lat["late"]})
    voters = []
    for i in range(cfg["voters"]):
        x = rng.random()
        kind = "careful" if x < 0.84 else ("quick" if x < 0.95 else "random")
        h = hashlib.sha256(f"lmark-arena-salt:{set_name}:{i}:{rng.random()}".encode()).hexdigest()
        voters.append({"hash": "sha256:" + h, "kind": kind, "weight": rng.uniform(0.3, 2.0), "seen": set()})

    counted = {t: 0 for t in cfg["votes_target"]}
    per_run = {e["run"]: 0 for t in pool for e in pool[t]}
    sessions, votes = [], []
    guard = 0
    while any(counted[t] < cfg["votes_target"][t] for t in counted) and guard < 5000:
        guard += 1
        voter = rng.choices(voters, weights=[v["weight"] for v in voters])[0]
        # more traffic later in the window
        t = w0 + dt.timedelta(seconds=span * (rng.random() ** 0.5))
        open_tasks = [tk for tk in counted if counted[tk] < cfg["votes_target"][tk]
                      and len({e["system"] for e in pool.get(tk, []) if e["avail"] <= t}) >= 2]
        if not open_tasks:
            continue
        task = rng.choices(open_tasks, weights=[cfg["votes_target"][tk] - counted[tk] for tk in open_tasks])[0]
        sid = f"s{len(sessions) + 1:03d}"
        n_votes = rng.randint(3, 9)
        device = rng.choices(["desktop", "phone"], weights=[0.7, 0.3])[0]
        sess = {"id": sid, "voter": voter["hash"], "started": iso(t), "ended": None, "device": device,
                "votes": 0, "qc_total": 0, "qc_failed": 0, "purged": False, "purge_reason": None}
        session_votes = []
        need = C.MIN_VIEW_MS[task]
        for _ in range(n_votes):
            avail = [e for e in pool[task] if e["avail"] <= t]
            if len({e["system"] for e in avail}) < 2:
                break
            qc = rng.random() < 0.25
            if qc:
                srt = sorted(avail, key=lambda e: e["theta"])
                lo = rng.choice(srt[:max(1, len(srt) // 3)])
                hi = rng.choice(srt[-max(1, len(srt) // 3):])
                if lo["system"] == hi["system"] or hi["theta"] - lo["theta"] < 1.0:
                    qc = False
                pair = [lo, hi]
            if not qc:
                wts = [1.0 / (1 + per_run[e["run"]]) ** 3.0 * (0.25 if e["late"] else 1.0) for e in avail]
                a = rng.choices(avail, weights=wts)[0]
                others = [e for e in avail if e["system"] != a["system"]]
                wts2 = [1.0 / (1 + per_run[e["run"]]) ** 3.0 * (0.25 if e["late"] else 1.0) for e in others]
                b = rng.choices(others, weights=wts2)[0]
                pair = [a, b]
            rng.shuffle(pair)
            A, B = pair
            key = tuple(sorted((A["run"], B["run"])))
            dup = key in voter["seen"]
            if dup and rng.random() < 0.93:
                continue
            voter["seen"].add(key)
            outcome = _outcome(rng, voter["kind"], A["theta"], B["theta"])
            if voter["kind"] == "careful":
                va, vb = need + rng.expovariate(1 / 21000), need + rng.expovariate(1 / 21000)
            elif voter["kind"] == "quick":
                va, vb = need + rng.expovariate(1 / 4000), need + rng.expovariate(1 / 4000)
            else:
                va, vb = need * rng.uniform(1.0, 1.04), need * rng.uniform(1.0, 1.04)
            if rng.random() < 0.03:  # the tab was hidden during playback: the client-side timer stopped early
                va = need * rng.uniform(0.35, 0.9)
            expected = None
            passed = None
            if qc:
                expected = "A" if A["theta"] > B["theta"] else "B"
                passed = outcome == expected
                sess["qc_total"] += 1
                sess["qc_failed"] += 0 if passed else 1
            t = t + dt.timedelta(seconds=max(va, vb) / 1000 + rng.uniform(4, 40))
            v = {"id": None, "task": task, "session": sid, "voter": voter["hash"], "time": iso(t),
                 "a": A["run"], "b": B["run"], "a_side": rng.choice(["left", "right"]), "outcome": outcome,
                 "view_ms": {"a": int(va), "b": int(vb)}, "qc": qc, "qc_expected": expected, "qc_passed": passed,
                 "duplicate": dup}
            session_votes.append(v)
        if not session_votes:
            continue
        sess["votes"] = len(session_votes)
        sess["ended"] = session_votes[-1]["time"]
        if sess["qc_failed"] >= 2:
            sess.update(purged=True, purge_reason=f"failed {sess['qc_failed']} of {sess['qc_total']} quality checks")
        elif voter["kind"] == "random" and len(session_votes) >= 4:
            sess.update(purged=True, purge_reason="automated timing: every vote cast within 2 s of the minimum "
                                                  "view time")
        sessions.append(sess)
        for v in session_votes:
            votes.append(v)
            if not sess["purged"] and not v["duplicate"] and v["view_ms"]["a"] >= need and v["view_ms"]["b"] >= need:
                counted[v["task"]] += 1
                per_run[v["a"]] += 1
                per_run[v["b"]] += 1
    votes.sort(key=lambda v: v["time"])
    for i, v in enumerate(votes):
        v["id"] = f"v{i + 1:04d}"
    sessions.sort(key=lambda s: s["started"])
    anchor_runs = {r["task"]: r["run"] for r in results if r["is_reference"]}
    return {
        "synthetic": True,
        "spec": C.SPEC,
        "as_of": cfg["as_of"],
        "rules": {
            "min_view_ms": dict(C.MIN_VIEW_MS),
            "min_votes_run": C.MIN_VOTES_RUN,
            "anchor_system": C.ANCHOR_SYSTEM,
            "anchor_runs": anchor_runs,
            "values": {"A": 1, "B": 0, "tie": 0.5, "both_bad": 0.5},
            "counted_when": ["the session is not purged",
                             "the vote is not a duplicate (one vote per person per pair)",
                             "both outputs were watched for at least min_view_ms of their task"],
            "pairs": "Two gate-passing runs of the same task from different systems. About one pair in four is a "
                     "quality check with a strong-consensus answer (qc_expected).",
            "purge": "A session that fails two quality checks, or shows automated timing, loses all its votes.",
            "sides": "a is the run labelled A; a_side says where A was shown (left on a wide screen, top on a phone "
                     "maps to left). Identity is revealed only after the vote.",
            "fit": "Bradley-Terry maximum likelihood over counted votes, tie and both_bad as half a win each; run "
                   "level per task with the task's reference run at 1000, system level with anchor_system at 1000; "
                   "95% intervals from the sandwich (robust) covariance.",
        },
        "sessions": sessions,
        "votes": votes,
    }
