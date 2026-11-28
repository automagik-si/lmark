#!/usr/bin/env python3
"""Generate the lmark task-1 fixture sets (data only; media come from make_media.py).

    python3 generate.py starter     # -> ../starter/fixtures
    python3 generate.py hidden      # -> ../hidden/fixtures (run after starter)

Order: build every run's raw measurements; take each task's reference measures from its
reference run; draw arena votes from latent strengths; fit Bradley-Terry per task; then let
the reference implementation compute every measure, layer score, overall score and interval.
"""

import json
import os
import shutil
import sys
from collections import defaultdict

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)

from lmk import config as C  # noqa: E402
from lmk import data as D  # noqa: E402
from lmk import tasks as T  # noqa: E402
from lmk import votes as V  # noqa: E402
from lmk.data import R  # noqa: E402

ROOT = os.path.normpath(os.path.join(HERE, ".."))
OUT = {"starter": os.path.join(ROOT, "starter", "fixtures"), "hidden": os.path.join(ROOT, "hidden", "fixtures")}
BUILD = os.path.join(HERE, "build")


def ordered_layer(layer):
    head = {k: layer[k] for k in ("status", "measure", "score") if k in layer}
    head.update({k: v for k, v in layer.items() if k not in head})
    return head


def dump(path, obj):
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "w") as f:
        json.dump(obj, f, indent=1, ensure_ascii=False)
        f.write("\n")


def fill_questions(results, agg, set_name):
    """Self-use questions for 01-viewer runs, answered from this result set (texts only; no numbers depend on them)."""
    sysname = {r["system"]["id"]: r["system"]["display_name"] for r in results}
    game_board = agg["leaderboard"].get("02-game", [])
    viewer = [r for r in results if r["task"] == "01-viewer"]
    failed_viewer = sum(1 for r in viewer if not r["gate"]["passed"])
    by_cost = sorted(viewer, key=lambda r: -r["usage"]["cost_usd"])
    failed_any = sorted((r for r in results if not r["gate"]["passed"]), key=lambda r: r["run"])
    arena_top = agg["arena"]["system_level"]["01-viewer"]["order"]
    fr = failed_any[0]
    other_check = "first_frame" if fr["gate"]["failed_check"] != "first_frame" else "console_errors"
    qa = [
        ("Which system has the highest mean lmark score on 02-game?",
         sysname[game_board[0]], sysname[game_board[1]]),
        ("How many runs of 01-viewer failed the gate?", str(failed_viewer), str(failed_viewer + 1)),
        ("Which 01-viewer run cost the most, and how much?",
         f"{by_cost[0]['run']}, ${by_cost[0]['usage']['cost_usd']:.2f}",
         f"{by_cost[1]['run']}, ${by_cost[1]['usage']['cost_usd']:.2f}"),
        (f"Which gate check did {fr['run']} fail?", fr["gate"]["failed_check"], other_check),
        ("Which system is first in the 01-viewer arena ranking?", sysname[arena_top[0]], sysname[arena_top[1]]),
    ]
    for r in viewer:
        if not r["gate"]["passed"]:
            continue
        for q, (text, exp, wrong) in zip(r["layers"]["self_use"]["questions"], qa):
            q["question"], q["expected"] = text, exp
            q["answer"] = exp if q["correct"] else wrong
        r["layers"]["self_use"]["questions"] = [
            {k: q[k] for k in ("id", "question", "expected", "answer", "correct", "turns", "time_s")}
            for q in r["layers"]["self_use"]["questions"]]


def generate(set_name):
    cfg = C.SETS[set_name]
    out = OUT[set_name]
    if os.path.exists(out) and os.listdir(out):
        aside = os.path.join(BUILD, "aside")
        os.makedirs(aside, exist_ok=True)
        n = len(os.listdir(aside))
        shutil.move(out, os.path.join(aside, f"{set_name}-fixtures-{n}"))
    os.makedirs(out, exist_ok=True)

    results, sessions, latents = [], {}, {}
    for task, sid, n, start, extra in cfg["runs"]:
        r, s, lat = D.build_run(set_name, task, sid, n, start, extra)
        r["artifacts"]["play_url"] = f"{C.PUBLIC_BASE}/out/{r['run']}/" if r["gate"]["passed"] else None
        r["artifacts"]["source_url"] = f"{C.PUBLIC_BASE}/source/{r['run']}.tar.zst"
        results.append(r)
        sessions[r["run"]] = s
        latents[r["run"]] = lat

    # task documents with reference measures taken from the reference runs
    tasks = {}
    rubric_of = {"01-viewer": T.VIEWER_RUBRIC, "02-game": T.GAME_RUBRIC}
    for task in ("01-viewer", "02-game"):
        ref = next(r for r in results if r["task"] == task and r["is_reference"])
        stub = {"rubric": rubric_of[task]}
        meas = {k: R.sig(R.recompute_measure(k, ref["layers"][k], stub)) for k in R.LAYERS if k != "arena"}
        meas["arena"] = 0.5
        tasks[task] = T.build_task(task, ref["run"], {k: meas[k] for k in R.LAYERS})

    # measures of the deterministic layers
    for r in results:
        if r["gate"]["passed"]:
            for k in R.LAYERS:
                if k != "arena":
                    r["layers"][k]["measure"] = R.sig(R.recompute_measure(k, r["layers"][k], tasks[r["task"]]))

    # votes, retried until every run has a finite rating and enough votes to be shown
    by_task = defaultdict(list)
    for r in results:
        by_task[r["task"]].append(r)
    for attempt in range(40):
        votes = V.make_votes(set_name, results, latents, attempt)
        try:
            arena = R.arena_run_level(votes, by_task, tasks)
        except ValueError:
            continue
        rows = [row for t in arena.values() for row in t.values()]
        ok = all(row["votes_counted"] >= 8 and abs(row["rating"] - 1000) < 900 and
                 row["wins"] + row["ties"] + row["both_bad"] > 0 and row["losses"] + row["ties"] + row["both_bad"] > 0
                 for row in rows)
        late_ok = all(arena[r["task"]][r["run"]]["provisional"] for r in results
                      if r["gate"]["passed"] and latents[r["run"]]["late"])
        late_ok = late_ok and not any(arena[r["task"]][r["run"]]["provisional"] for r in results
                                      if latents[r["run"]]["need_votes"])
        if ok and late_ok:
            break
    else:
        raise SystemExit("could not draw a usable vote set")
    print(f"{set_name}: votes attempt {attempt}, {len(votes['votes'])} votes, {len(votes['sessions'])} sessions")

    for r in results:
        if not r["gate"]["passed"]:
            continue
        a = arena[r["task"]][r["run"]]
        layer = {"status": "measured", "measure": R.sig(R.arena_p(a["rating"])), "score": None}
        layer.update(a)
        layer["fit"] = ("Bradley-Terry over the counted votes of this task's runs; the reference run is anchored "
                        "at 1000; sandwich 95% interval")
        layer["as_of"] = cfg["as_of"]
        r["layers"]["arena"] = layer

    for r in results:
        t = tasks[r["task"]]
        s = R.score_run(r, t)
        if r["gate"]["passed"]:
            for k in R.LAYERS:
                r["layers"][k]["score"] = s["by_layer"][k]
                r["layers"][k] = ordered_layer(r["layers"][k])
            r["layers"] = {k: r["layers"][k] for k in ("probes", "performance", "efficiency", "self_use", "judge", "arena")}
        else:
            r["layers"] = {k: dict(D.SKIPPED) for k in ("probes", "performance", "efficiency", "self_use", "judge",
                                                       "arena")}
        r["score"] = {"lmark": s["lmark"], "by_layer": s["by_layer"], "weights": dict(t["scoring"]["weights"]),
                      "floor": t["scoring"]["floor"], "interval95": s["interval95"], "provisional": s["provisional"],
                      "provisional_reasons": s["provisional_reasons"],
                      "reference_run": t["scoring"]["reference"]["run"], "spec": C.SPEC}

    def write_all():
        for tid, t in tasks.items():
            dump(os.path.join(out, "tasks", tid, "task.json"), t)
        for r in results:
            d = os.path.join(out, "results", r["run"])
            dump(os.path.join(d, "result.json"), r)
            dump(os.path.join(d, "session.json"), sessions[r["run"]])
        dump(os.path.join(out, "arena", "votes.json"), votes)
        for name in ("schema.json", "methodology.md", "README.md"):
            shutil.copyfile(os.path.join(HERE, "src", name), os.path.join(out, name))

    write_all()
    agg, _ = R.compute(out)
    fill_questions(results, agg, set_name)
    if set_name == "hidden":
        # the reference runs are the same artifacts as in the starter set
        for r in results:
            if r["is_reference"] and r["task"] == "01-viewer":
                with open(os.path.join(OUT["starter"], "results", r["run"], "result.json")) as f:
                    r["layers"]["self_use"]["questions"] = json.load(f)["layers"]["self_use"]["questions"]
    write_all()

    os.makedirs(BUILD, exist_ok=True)
    plan = {r["run"]: dict(latents[r["run"]]["media"], stack=latents[r["run"]]["stack"],
                           first_snapshot=latents[r["run"]]["first_snapshot"], q=latents[r["run"]]["q"],
                           lmark=r["score"]["lmark"]) for r in results}
    dump(os.path.join(BUILD, f"{set_name}-media-plan.json"), {"out": out, "runs": plan,
                                                               "board": board_for_media(results, agg)})
    print(f"{set_name}: wrote {len(results)} runs to {out}")


def board_for_media(results, agg):
    """Rows the viewer mock-ups draw (system name, mean score, mean cost), from the real aggregates."""
    names = {r["system"]["id"]: r["system"]["display_name"] for r in results}
    rows = {}
    for t, systems in agg["systems"].items():
        rows[t] = [{"system": names[s], "score": v["score"]["mean"], "lo": v["score"]["ci95"][0],
                    "hi": v["score"]["ci95"][1], "cost": v["cost_usd"], "runs": v["n"], "passed": v["passed"]}
                   for s, v in sorted(systems.items(), key=lambda kv: -kv[1]["score"]["mean"])]
    return rows


if __name__ == "__main__":
    for name in sys.argv[1:] or ["starter", "hidden"]:
        generate(name)
