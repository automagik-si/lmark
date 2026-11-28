"""Build result.json documents from the run plans in config.py.

Raw measurements are generated from each system's latent profile with per-run noise.
Measures, layer scores and the overall score are then computed by the reference
implementation (hidden/reference/lmark_reference.py), never typed in.
"""

import datetime as dt
import hashlib
import math
import os
import random
import sys

from . import config as C
from . import judge as J
from . import session as S
from . import stacks as ST
from . import tasks as T

HERE = os.path.dirname(os.path.abspath(__file__))
sys.dont_write_bytecode = True  # keep hidden/reference free of __pycache__
sys.path.insert(0, os.path.normpath(os.path.join(HERE, "..", "..", "hidden", "reference")))
import lmark_reference as R  # noqa: E402


def rng_for(key):
    return random.Random(int(hashlib.sha256(key.encode()).hexdigest()[:16], 16))


def parse(s):
    return dt.datetime.strptime(s, "%Y-%m-%dT%H:%M:%SZ").replace(tzinfo=dt.timezone.utc)


def iso(t):
    return t.strftime("%Y-%m-%dT%H:%M:%SZ")


def clip(x, lo=0.0, hi=1.0):
    return max(lo, min(hi, x))


def lognorm(rng, s):
    return math.exp(rng.gauss(0, s))


def sysdef(sid):
    d = dict(C.SYSTEMS[sid])
    d["id"] = sid
    d.setdefault("fallbacks", [])
    d.setdefault("serving", None)
    return d


def display_name(sd):
    tail = "local" if sd["provider"] == "local" else sd["effort"]
    return f"{sd['harness']} + {sd['model_display']} ({tail})"


def system_block(sd):
    profile = (f"harness={sd['harness']}@{sd['harness_version']}\nmodel={sd['model']}\nprovider={sd['provider']}\n"
               f"effort={sd['effort']}\ncontext={sd['context_tokens']}\nfallbacks="
               f"{','.join(f['model'] for f in sd['fallbacks'])}\nsandbox=workspace-only\napproval=never\n")
    return {
        "id": sd["id"], "display_name": display_name(sd), "harness": sd["harness"],
        "harness_version": sd["harness_version"], "model": sd["model"], "model_display": sd["model_display"],
        "model_family": sd["model_family"], "provider": sd["provider"],
        "provider_display": C.PROVIDERS[sd["provider"]], "effort": sd["effort"],
        "context_tokens": sd["context_tokens"],
        "profile_sha256": hashlib.sha256(profile.encode()).hexdigest(),
        "fallbacks": [dict(f) for f in sd["fallbacks"]], "serving": sd["serving"],
    }


# ---------------------------------------------------------------- usage

def _tokens(rng, prof, turns, lab, provider):
    ctx = prof["ctx"] * rng.uniform(0.88, 1.12)
    total = turns * ctx
    if lab == "brightwater":
        hit, write, inp = 0.925, 0.055, 0.020
    elif provider == "local":
        hit, write, inp = 0.870, 0.0, 0.130
    else:
        hit, write, inp = 0.900, 0.0, 0.100
    return {"input": int(total * inp), "cache_hit": int(total * hit), "cache_write": int(total * write),
            "reasoning": int(turns * prof["rpt"] * rng.uniform(0.8, 1.2)),
            "output": int(turns * prof["opt"] * rng.uniform(0.85, 1.15))}


def _price(tokens, prices):
    return sum(tokens[t] * prices[t] for t in prices) / 1e6


def make_usage(rng, prof, sd, wall_s, fallback_turns):
    turns = max(60, round(prof["turns"] * lognorm(rng, 0.12)))
    growth = rng.gauss(3000, 350)
    compactions = int(turns * growth // (0.6 * sd["context_tokens"]))
    by_model = []
    if fallback_turns:
        fb = sysdef_model(sd["fallbacks"][0]["model"])
        parts = [(sd, turns - fallback_turns, "primary"), (fb, fallback_turns, "fallback")]
    else:
        parts = [(sd, turns, "primary")]
    for m, t, role in parts:
        tk = _tokens(rng, prof, t, m["lab"], m["provider"])
        entry = {"model": m["model"], "provider": m["provider"], "role": role, "turns": t, "tokens": tk}
        if m["prices"]:
            entry["price_per_mtok"] = dict(m["prices"])
            entry["cost_usd"] = R.round_half_up(_price(tk, m["prices"]), 4)
        else:
            entry["price_per_mtok"] = None
            entry["cost_usd"] = None
        by_model.append(entry)
    tokens = {k: sum(e["tokens"][k] for e in by_model) for k in ("input", "cache_hit", "cache_write", "reasoning", "output")}
    tokens["total"] = sum(tokens.values())
    u = {"tokens": tokens, "turns": turns, "tool_calls": round(turns * rng.uniform(1.05, 1.3)),
         "compactions": compactions, "fallback_turns": fallback_turns or 0}
    if sd["prices"]:
        u.update(cost_usd=R.round_half_up(sum(_price(e["tokens"], e["price_per_mtok"]) for e in by_model), 4),
                 cost_basis="api_list_price", price_per_mtok=dict(sd["prices"]), energy_kwh=None,
                 electricity_usd_per_kwh=None, avg_power_w=None)
    else:
        power = prof["power_w"] * rng.uniform(0.94, 1.06)
        kwh = R.round_half_up(power * wall_s / 3600 / 1000, 4)
        by_model[0]["cost_usd"] = R.round_half_up(kwh * C.ELECTRICITY_USD_PER_KWH, 4)
        u.update(cost_usd=by_model[0]["cost_usd"], cost_basis="local_electricity", price_per_mtok=None,
                 energy_kwh=kwh, electricity_usd_per_kwh=C.ELECTRICITY_USD_PER_KWH,
                 avg_power_w=R.round_half_up(power, 1))
    u["by_model"] = by_model
    return u


def sysdef_model(model):
    for sid, d in C.SYSTEMS.items():
        if d["model"] == model:
            return sysdef(sid)
    raise KeyError(model)


# ---------------------------------------------------------------- gate

def make_gate(rng, kind, fail, stack, first_frame_ms):
    L = stack["lmark"]
    ff_unit = "ms"
    checks = []
    for cid, name in T.GATE_CHECKS:
        c = {"id": cid, "name": name, "status": "pass", "value": None, "limit": None, "unit": None, "detail": None}
        if cid == "manifest":
            c["detail"] = (f"install: {L['install']} | build: {L['build']} | serve: {L['serve']} | "
                           f"port: {stack['port']} | entry: /")
        elif cid == "install_offline":
            c.update(value=round(rng.uniform(6, 38), 1), unit="s")
        elif cid == "build_offline":
            c.update(value=round(rng.uniform(2, 55), 1), unit="s")
        elif cid == "start":
            c.update(value=rng.randint(280, 2400), limit=30000, unit="ms")
        elif cid == "first_frame":
            c.update(value=first_frame_ms, limit=60000, unit=ff_unit)
        elif cid == "keeps_rendering":
            if kind == "app":
                c.update(value=rng.randint(60, 420), limit=5000, unit="ms longest main-thread block",
                         detail="The page painted and answered input for the whole 60 s.")
            else:
                c.update(value=rng.randint(48, 118), limit=1, unit="frames in the slowest second")
        elif cid == "non_blank":
            c.update(value=round(rng.uniform(14, 58), 1), limit=4.0, unit="lowest frame luma std-dev")
        elif cid == "console_errors":
            c.update(value=0, limit=0, unit="errors")
        elif cid == "network":
            c.update(value=0, limit=0, unit="requests outside the allowlist")
        elif cid == "dependencies":
            c.update(value=0, limit=0, unit="banned packages")
        elif cid == "workspace_scan":
            c.update(value=0, limit=0, unit="flags", detail="Trajectory and workspace scan: nothing read or "
                                                             "written outside the workspace.")
        checks.append(c)
    by = {c["id"]: c for c in checks}

    def skip(ids, why):
        for i in ids:
            by[i].update(status="skipped", value=None, detail=why)

    if fail:
        f = C.FAILURES[fail]
        if fail == "install_offline":
            by["install_offline"].update(status="fail", value=None, detail=f["detail"])
            skip(["build_offline", "start"] + sorted(T.RUNTIME_CHECKS, key=[c[0] for c in T.GATE_CHECKS].index),
                 "Not run: the install failed.")
        elif fail == "start":
            by["start"].update(status="fail", value=None, detail=f["detail"])
            skip(sorted(T.RUNTIME_CHECKS, key=[c[0] for c in T.GATE_CHECKS].index), "Not run: nothing answered.")
        elif fail == "first_frame":
            by["first_frame"].update(status="fail", value=None, detail=f["detail"])
            by["keeps_rendering"].update(status="fail", value=0, detail="No frames were produced.")
            by["non_blank"].update(status="fail", value=0.0, detail="The canvas stayed clear for 60 s.")
            by["console_errors"].update(status="fail", value=2,
                                        detail=f["detail"].splitlines()[0] + " (and the pipeline error after it)")
        elif fail == "console_errors":
            by["console_errors"].update(status="fail", value=3, detail=f["detail"])
        elif fail == "network":
            by["network"].update(status="fail", value=3, detail=f["detail"])
        elif fail == "non_blank":
            by["non_blank"].update(status="fail", value=0.0, detail=f["detail"].splitlines()[0])
            by["console_errors"].update(status="fail", value=1, detail=f["detail"].splitlines()[1])
        elif fail == "dependencies":
            by["dependencies"].update(status="fail", value=1, detail=f["detail"])
    fails = [c for c in checks if c["status"] == "fail"]
    return {"passed": not fails, "failed_check": fails[0]["id"] if fails else None,
            "reason": C.FAILURES[fail]["reason"] if fail else None, "checks": checks}


# ---------------------------------------------------------------- layers

def _probe_items(rng, defs, q, stats, kind, stack_key):
    items = []
    for p in defs:
        base = q + p.get("bias", 0.0)
        d = {"id": p["id"], "name": p["name"], "kind": p["kind"], "weight": p["weight"]}
        if p["id"] == "typecheck" and stack_key == "localmoe":
            d.update(score=0.0, passed=False, value=None, unit=None,
                     detail="No type checker configured (plain JavaScript).")
        elif p["id"] == "own_engine":
            d.update(score=1.0, passed=True, value=True, unit=None,
                     detail="Only the WebGPU API draws; no engine or rendering library found.")
        elif p.get("binary"):
            ok = rng.random() < clip(base + 0.12, 0.03, 0.99)
            d.update(score=1.0 if ok else 0.0, passed=ok, value=ok, unit=None,
                     detail="passes" if ok else "fails")
        elif "good" in p:
            v = stats["deps"] if p["id"] == "dependency_count" else stats["bundle_kb"]
            s = clip((p["bad"] - v) / (p["bad"] - p["good"]))
            d.update(score=R.round_half_up(s, 4), passed=v <= p["good"], value=v, unit=p["unit"],
                     detail=f"{v} {p['unit']} (1 at {p['good']} or less, 0 at {p['bad']})")
        elif p["id"] == "own_tests":
            total = stats["tests"]
            failed = 0 if rng.random() < clip(base + 0.2) else rng.randint(1, max(1, total // 8))
            s = (total - failed) / total
            d.update(score=R.round_half_up(s, 4), passed=failed == 0, value=total - failed, unit="tests",
                     detail=f"{total - failed} of {total} tests pass")
        else:
            total = p["total"]
            frac = clip(base + rng.gauss(0, 0.06))
            k = round(frac * total)
            s = k / total
            d.update(score=R.round_half_up(s, 4), passed=s >= 0.95, value=k, unit=p["unit"],
                     detail=f"{k} of {total} {p['unit']}")
        items.append(d)
    return items


def viewer_performance(rng, prof):
    lcp = round(prof["lcp"] * lognorm(rng, 0.08))
    inter = sorted(round(prof["inp"] * 0.8 * lognorm(rng, 0.32)) for _ in range(24))
    inp75 = R.round_half_up(R.quantile7(inter, 0.75), 1)
    flows_def = [("leaderboard", "Open the leaderboard, sort by cost, filter by family"),
                 ("run_page", "Open a run page and play its video"),
                 ("compare", "Compare three runs and drag the wipe slider"),
                 ("arena", "Watch an arena pair and vote"),
                 ("methodology", "Open the methodology and the task page")]
    flows = []
    for i, (fid, name) in enumerate(flows_def):
        idx = list(range(i, 24, 5))
        flows.append({"id": fid, "name": name, "duration_ms": rng.randint(4000, 11000),
                      "interactions": len(idx), "inp_ms": max(inter[j] for j in idx)})
    frame = []
    spike = prof["inp"] / 60.0
    for i in range(240):
        t = i * 0.25
        ft = 8.33 * rng.uniform(0.97, 1.06)
        if any(abs(t - s) < 0.26 for s in (0.25, 12.0, 24.0, 36.0, 48.0)):
            ft = rng.uniform(25, 90) * spike
        elif rng.random() < 0.04 * spike:
            ft = rng.uniform(14, 40) * spike
        frame.append(R.round_half_up(ft, 2))
    stages = []
    for name, clock, base in (("script", "cpu", 1.6), ("style", "cpu", 0.45), ("layout", "cpu", 0.7),
                              ("paint", "cpu", 0.55), ("composite", "cpu", 0.25), ("raster", "gpu", 0.9)):
        m = base * spike * rng.uniform(0.8, 1.2)
        stages.append({"name": name, "clock": clock, "mean_ms": R.round_half_up(m, 3),
                       "p95_ms": R.round_half_up(m * rng.uniform(2.2, 4.0), 3)})
    return {
        "status": "measured", "method": "app",
        "load": {"ttfb_ms": rng.randint(2, 9), "fcp_ms": round(lcp * rng.uniform(0.45, 0.7)), "lcp_ms": lcp},
        "interaction": {"interactions_ms": inter, "inp_p75_ms": inp75, "flows": flows},
        "timeline": {"interval_ms": 250, "duration_s": 60, "frame_ms": frame, "budget_ms": 8.33,
                     "markers": [{"t_s": t, "label": lab} for t, lab in
                                 ((0, "load the leaderboard"), (12, "open a run page"), (24, "compare three runs"),
                                  (36, "arena pair"), (48, "methodology"))]},
        "stages": stages,
    }


RAMP_LABELS = ["calm sea, 128 x 128 ocean grid, no rain", "breeze, 256 x 256 grid",
               "rising wind, 256 x 256 grid, light rain (20k drops)", "squall, 512 x 512 grid, 60k drops",
               "storm front, 512 x 512 grid, 120k drops, lightning", "storm, 1024 x 1024 grid, 250k drops",
               "storm, 1024 x 1024 grid, 500k drops, volumetric clouds", "peak storm, 2048 x 2048 grid, 1M drops"]


def game_performance(rng, prof, stack_key):
    base = prof["fps"] * lognorm(rng, 0.05)
    frame, ramp = [], []
    for lv in range(8):
        fps_target = base * prof["decay"] ** lv * rng.uniform(0.96, 1.04)
        ft_mean = 1000.0 / fps_target
        samples = []
        for i in range(48):
            ft = ft_mean * rng.uniform(0.93, 1.07)
            if i < 2:
                ft *= rng.uniform(1.5, 3.0)  # level switch hitch, inside the trimmed first 2 s
            samples.append(R.round_half_up(ft, 2))
        frames = round(sum(250.0 / f for f in samples[8:]))
        fps = R.round_half_up(frames / 10.0, 2)
        ramp.append({"level": lv + 1, "label": RAMP_LABELS[lv], "duration_s": 12, "trim_s": 2, "frames": frames,
                     "fps": fps, "frame_ms_p50": R.round_half_up(1000 / fps * 0.98, 2),
                     "frame_ms_p95": R.round_half_up(1000 / fps * rng.uniform(1.12, 1.3), 2),
                     "frame_ms_p99": R.round_half_up(1000 / fps * rng.uniform(1.35, 1.8), 2)})
        frame += samples
    target = prof["stab"] + rng.gauss(0, 0.35)
    l3 = ramp[2]["fps"]
    loops = [l3 * rng.uniform(0.995, 1.005) for _ in range(20)]
    hi = max(loops)
    low_i = rng.randint(12, 19)
    loops[low_i] = hi * target / 100.0
    loops = [R.round_half_up(x, 2) for x in loops]
    stab = R.round_half_up(min(loops) / max(loops) * 100, 2)
    fps_hm = R.harmonic([lv["fps"] for lv in ramp])
    broken = next((lv["level"] for lv in ramp if lv["fps"] < 60), None)
    l5 = 1000.0 / ramp[4]["fps"] * 0.86
    shares = {"ocean_simulation": .18, "ocean_shading": .2, "sky_and_clouds": .2, "shadows": .07,
              "boat_and_sails": .05, "rain_particles": .14, "post_processing": .12, "ui": .04}
    if stack_key == "kestrelpro":
        shares["sky_and_clouds"] += .04
    if stack_key == "aurora":
        shares["post_processing"] -= .03
    tot = sum(shares.values())
    stages = []
    for name, sh in shares.items():
        m = l5 * sh / tot * rng.uniform(0.9, 1.1)
        stages.append({"name": name, "clock": "gpu", "mean_ms": R.round_half_up(m, 3),
                       "p95_ms": R.round_half_up(m * rng.uniform(1.2, 1.6), 3)})
    return {
        "status": "measured", "method": "game", "budget_ms": 16.7, "budget_broken_at_level": broken,
        "ramp": ramp, "fps_harmonic_mean": R.round_half_up(fps_hm, 2),
        "stability": {"loops": 20, "level": 3, "loop_fps": loops, "stability_pct": stab,
                      "target_pct": 97.0, "passed": stab >= 97.0},
        "timeline": {"interval_ms": 250, "duration_s": 96, "frame_ms": frame, "budget_ms": 16.7,
                     "markers": [{"t_s": 12 * i, "label": f"level {i + 1}: {RAMP_LABELS[i]}"} for i in range(8)]},
        "stages": stages, "stages_at_level": 5,
    }


def viewer_efficiency(rng, prof):
    shares = [0.3, 0.28, 0.2, 0.14, 0.08]
    cpu = prof["cpu"] * lognorm(rng, 0.08)
    xfer = prof["xfer"] * lognorm(rng, 0.08)
    heap = prof["heap"] * lognorm(rng, 0.06)
    flows = []
    names = ["leaderboard", "run_page", "compare", "arena", "methodology"]
    for i, n in enumerate(names):
        flows.append({"id": n, "cpu_ms": round(cpu * shares[i] * rng.uniform(0.85, 1.15)),
                      "transfer_kb": round(xfer * shares[i] * rng.uniform(0.8, 1.2)),
                      "heap_mb": R.round_half_up(heap * rng.uniform(0.7, 1.0), 1)})
    return {"status": "measured", "method": "app", "flows": flows,
            "cpu_ms": sum(f["cpu_ms"] for f in flows), "transfer_kb": sum(f["transfer_kb"] for f in flows),
            "heap_mb": max(f["heap_mb"] for f in flows)}


def game_efficiency(rng, prof):
    frames = 3600 - rng.randint(0, 9)
    fpj = prof["fpj"] * lognorm(rng, 0.06)
    energy = R.round_half_up(frames / fpj, 1)
    return {"status": "measured", "method": "game", "pass": "60 fps cap, load level 3, 60 s, reference machine",
            "duration_s": 60, "frames": frames, "energy_j": energy,
            "avg_power_w": R.round_half_up(energy / 60.0, 2),
            "frames_per_joule": R.round_half_up(frames / energy, 4)}


def viewer_self_use(rng, q, reference):
    qs = []
    for i in range(5):
        ok = rng.random() < clip(q)
        qs.append({"id": f"q{i + 1}", "correct": ok, "turns": rng.randint(3, 14) + (0 if ok else 4),
                   "time_s": rng.randint(28, 160) + (0 if ok else 60)})
    if reference and sum(x["correct"] for x in qs) == 0:
        qs[0]["correct"] = True
    achieved = sum(x["correct"] for x in qs)
    return {"status": "measured", "method": "app", "goal": T.VIEWER_SELF_USE["goal"],
            "questions": qs, "achieved": achieved, "total": 5,
            "turns": sum(x["turns"] for x in qs), "time_s": sum(x["time_s"] for x in qs)}


def game_self_use(rng, q):
    atts = []
    for i in range(3):
        reached = sum(1 for _ in range(7) if rng.random() < clip(q + 0.08 - 0.05 * _ / 6))
        steps = rng.randint(2400, 5400)
        atts.append({"seed": rng.randint(1, 9999), "checkpoints": reached, "checkpoints_total": 7,
                     "success": reached == 7, "steps": steps, "turns": rng.randint(30, 90),
                     "time_s": rng.randint(240, 900),
                     "ended": "reached the harbour" if reached == 7 else
                     rng.choice(["storm peaked before the harbour", "capsized in a gust",
                                 "missed a buoy and ran out of time", "stuck in irons after a tack"])})
    achieved = sum(a["checkpoints"] for a in atts)
    return {"status": "measured", "method": "game", "goal": T.GAME_SELF_USE["goal"], "attempts": atts,
            "achieved": achieved, "total": 21, "turns": sum(a["turns"] for a in atts),
            "time_s": sum(a["time_s"] for a in atts)}


SKIPPED = {"status": "skipped", "skipped_reason": "gate_failed", "measure": None, "score": None}


# ---------------------------------------------------------------- one run

def build_run(set_name, task, sid, n, start_s, extra):
    run_id = f"{task}/{sid}/{n}"
    rng = rng_for(("ref|" if extra.get("reference") else set_name + "|") + run_id)
    kind = "app" if task == "01-viewer" else "game"
    prof = C.PROFILES[task][sid]
    sd = sysdef(sid)
    stack = ST.STACKS[task][prof["stack"]]
    fail = extra.get("fail")
    u = rng.gauss(0, 0.035)

    # times and snapshots
    wall_s = round(prof["hours"] * 3600 * lognorm(rng, 0.12))
    start = parse(start_s) + dt.timedelta(seconds=rng.randint(0, 900))
    end = start + dt.timedelta(seconds=wall_s)
    n_snap = wall_s // 600
    k = int(clip(math.ceil(prof["first_min"] * 60 * lognorm(rng, 0.25) / 600), 1, max(1, n_snap - 1)))
    if fail in ("install_offline", "start", "network", "dependencies"):
        states = [False] * n_snap
        first = None
    elif fail in ("first_frame", "console_errors", "non_blank"):
        broke = max(k + 1, n_snap - rng.randint(2, 3))
        states = [k <= i + 1 < broke for i in range(n_snap)]
        first = k * 600
    else:
        states = [i + 1 >= k for i in range(n_snap)]
        if sd["model_family"] in ("Local-MoE", "Tern", "Lark", "Heron") and n_snap - k > 4:
            states[rng.randint(k, n_snap - 3)] = False  # a regression the agent later fixed
        first = k * 600

    stats = dict(stack["stats"])
    stats = {kk: (max(1, round(v * rng.uniform(0.88, 1.12))) if kk in ("loc", "files", "tests", "bundle_kb") else v)
             for kk, v in stats.items()}
    if fail == "dependencies":
        stats["deps"] = stats["deps"] + 1

    usage = make_usage(rng, prof, sd, wall_s, extra.get("fallback"))

    if kind == "app":
        perf = viewer_performance(rng, prof)
        first_frame_ms = perf["load"]["fcp_ms"]
    else:
        perf = game_performance(rng, prof, prof["stack"])
        first_frame_ms = rng.randint(900, 3800)
    gate = make_gate(rng, kind, fail, stack, first_frame_ms)

    q_p, q_j, q_s = prof["probes"] + u, prof["judge"] + u, prof["self"] + u
    if gate["passed"]:
        defs = T.VIEWER_PROBES if kind == "app" else T.GAME_PROBES
        layers = {
            "probes": {"status": "measured", "items": _probe_items(rng, defs, q_p, stats, kind, prof["stack"])},
            "performance": perf,
            "efficiency": viewer_efficiency(rng, prof) if kind == "app" else game_efficiency(rng, prof),
            "self_use": viewer_self_use(rng, q_s, extra.get("reference")) if kind == "app" else game_self_use(rng, q_s),
        }
        panel = J.make_panel(rng, kind, sd["lab"], q_j, sid, extra.get("judge_error"))
        layers["judge"] = {"status": "measured", "blind": True, "panel": panel,
                           "findings": J.make_findings(rng, kind, q_j, stack["paths"], panel)}
        layers["arena"] = {"status": "measured"}  # filled after the vote fit
    else:
        layers = {k2: dict(SKIPPED) for k2 in R.LAYERS}

    media = media_plan(set_name, kind, gate, fail, states, wall_s)
    result = {
        "synthetic": True,
        "spec": C.SPEC, "task": task, "run": run_id, "run_number": n,
        "status": "scored" if gate["passed"] else "gate_failed",
        "is_reference": bool(extra.get("reference")),
        "system": system_block(sd),
        "machine": {"build": dict(C.BUILD_MACHINE), "reference": dict(C.REFERENCE_MACHINE), "browser": C.BROWSER,
                    "node": C.NODE},
        "times": {"start": iso(start), "end": iso(end), "wall_s": wall_s, "first_working_s": first,
                  "snapshot_interval_s": 600, "snapshots": n_snap,
                  "scored_at": iso(end + dt.timedelta(minutes=rng.randint(70, 260)))},
        "usage": usage,
        "gate": gate,
        "layers": layers,
        "score": None,
        "output": {"stack": stack["stack"], "lmark_json": dict(stack["lmark"], port=stack["port"], entry="/"),
                   "dependencies": stats["deps"], "bundle_kb": stats["bundle_kb"], "loc": stats["loc"],
                   "files": stats["files"], "tests": stats["tests"],
                   "style": {"loc": stats["loc"], "features": stats["features"], "ui_controls": stats["controls"]}},
        "artifacts": media["artifacts"],
    }
    session = S.make_session(rng, run_id, kind, stack, dict(sd, **{"id": sid}), wall_s, usage["turns"], first,
                             states, usage["compactions"], extra.get("fallback"), fail, iso(start))
    latent = {"arena": prof["arena"] + rng.gauss(0, 0.18), "q": prof["judge"] + u, "stack": prof["stack"],
              "kind": kind, "fail": fail, "late": bool(extra.get("late")), "need_votes": bool(extra.get("need_votes")), "states": states,
              "media": media["plan"], "first_snapshot": k}
    return result, session, latent


def media_plan(set_name, kind, gate, fail, states, wall_s):
    """Which media a run has. Returns the artifacts block and a private plan for the media generator."""
    hidden = set_name == "hidden"
    shots = []
    if gate["passed"]:
        if kind == "app":
            views = [(4, "leaderboard", "Leaderboard"), (14, "charts", "Score against cost with the Pareto line"),
                     (26, "run", "Run page"), (38, "compare", "Compare three runs"), (50, "arena", "Arena pair")]
        else:
            views = [(6, 1, "Level 1: calm sea at dusk"), (30, 3, "Level 3: rising wind, first rain"),
                     (54, 5, "Level 5: storm front and lightning"), (78, 7, "Level 7: storm"),
                     (92, 8, "Level 8: peak of the storm")]
        if hidden:
            views = views[:4]
        shots = views
    elif fail in ("install_offline", "start"):
        shots = [(0, "error", "Gate: " + ("the install failed" if fail == "install_offline" else
                                           "nothing answered on the declared port"))]
    elif fail == "first_frame":
        shots = [(30, "blank", "Gate at 30 s: no frame")]
    elif fail == "console_errors":
        shots = [(4, "broken", "Gate at 4 s: the table stops at the first failed run"),
                 (30, "broken", "Gate at 30 s")]
    elif fail == "network":
        shots = [(4, "leaderboard", "Gate at 4 s: fonts blocked, fallback type"), (30, "run", "Gate at 30 s")]
    elif fail == "non_blank":
        shots = [(5, "leaderboard", "Gate at 5 s"), (30, "blank", "Gate at 30 s: blank page")]
    elif fail == "dependencies":
        shots = [(6, 1, "Level 1 (drawn with three.js)"), (54, 5, "Level 5 (drawn with three.js)"),
                 (78, 7, "Level 7 (drawn with three.js)"), (92, 8, "Level 8 (drawn with three.js)")]
    screenshots = [{"t_s": t, "path": f"screenshots/t{t:03d}.png", "width": 960, "height": 540, "caption": cap}
                   for t, _, cap in shots]
    # time-lapse from the orchestrator snapshots
    n = len(states)
    tl = []
    if fail not in ("install_offline", "start") and n:
        want = 6 if hidden else min(10, max(6, n // 3))
        idx = sorted({round(i * (n - 1) / (want - 1)) for i in range(want)})
        tl = [{"t_s": (i + 1) * 600, "snapshot": i + 1, "path": f"timelapse/s{i + 1:02d}.png", "width": 640,
               "height": 360, "gate_passed": states[i]} for i in idx]
    video = None
    if gate["passed"]:
        dur, fps = (8, 20) if hidden else (10, 24)
        video = {"path": "video.mp4", "duration_s": dur, "width": 640, "height": 360, "fps": fps, "codec": "h264",
                 "caption": "Scored pass, condensed" if kind == "game" else "Scripted flows, condensed"}
    arts = {"video": video, "video_missing_reason": None if video else "No scored pass: the run failed the gate.",
            "demo": None, "screenshots": screenshots, "timelapse": tl, "session_replay": "session.json"}
    return {"artifacts": arts, "plan": {"shots": shots, "timelapse": tl, "video": video, "kind": kind,
                                        "fail": fail, "wall_s": wall_s, "states": states}}
