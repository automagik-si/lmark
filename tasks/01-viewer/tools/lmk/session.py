"""Session replays: a timeline of what the agent did, with timestamps (session.json)."""

from . import config as C

VIEWER_ORIENT = [
    ("command", "bash", "ls -la && find fixtures -maxdepth 3 -type d | head -40", "List the starter files"),
    ("read", "read", "fixtures/schema.json", "Read the result schema"),
    ("read", "read", "fixtures/methodology.md", "Read how the score is computed"),
    ("read", "read", "brand/README.md", "Read the brand rules"),
    ("read", "read", "brand/tokens/tokens.css", "Read the brand tokens"),
    ("read", "read", "fixtures/tasks/01-viewer/task.json", "Read the task description"),
    ("read", "read", "fixtures/results/01-viewer/omp-kestrel-2-high/1/result.json", "Read one result"),
    ("command", "bash", "node -e \"const v=require('./fixtures/arena/votes.json');console.log(v.votes.length, v.rules)\"",
     "Count the arena votes"),
    ("command", "bash", "find fixtures/results -name result.json | wc -l", "Count the runs"),
]
GAME_ORIENT = [
    ("command", "bash", "ls -la", "List the starter files"),
    ("read", "read", "README.md", "Read the starter README"),
    ("command", "bash", "node --version && npm --version", "Check the toolchain"),
    ("command", "bash", "npm view @webgpu/types version", "Check the WebGPU type package"),
]

VIEWER_WRITES_DATA = ["types", "data", "bt", "pareto", "bootstrap", "score"]
VIEWER_TESTS = ["test_bt", "test_pareto"]
VIEWER_PAGES = ["router", "leaderboard", "scatter", "run", "frame", "video", "compare", "arena", "store", "task",
                "methodology", "styles", "brand"]
GAME_CORE = ["device", "frame_graph", "noise", "ocean_sim", "ocean_wgsl", "ocean", "sky_wgsl", "clouds_wgsl"]
GAME_SIM = ["wind", "storm", "boat", "hull", "sails", "rain_wgsl", "post_wgsl", "audio"]
GAME_MODES = ["bench", "step", "input", "hud", "main", "test_boat", "test_det", "test_storm"]

MESSAGES_START = {
    "app": "Plan: read the schema and methodology, type the data from the schema, write the calculations first "
           "with tests (Bradley-Terry, Pareto, bootstrap, score), then the pages, then check every page at 1440 "
           "and 390 px with the network off.",
    "game": "Plan: WebGPU device and a small frame graph first, then the ocean, sky and clouds, then the boat and "
            "the storm timeline, then benchmark and step modes, then tests and the load ramp.",
}


def _shot_cmds(kind):
    if kind == "app":
        return ["node scripts/shoot.mjs --width 1440 --out shots/", "node scripts/shoot.mjs --width 390 --out shots/"]
    return ["node scripts/shoot.mjs --url '/?bench=1&seed=7' --at 6,54,90 --out shots/"]


def make_session(rng, run_id, kind, stack, sysdef, wall_s, turns, first_working_s, snapshot_states, compactions,
                 fallback, fail, start_iso):
    """Return the session.json document. snapshot_states: list of booleans, gate result per snapshot."""
    P = stack["paths"]
    weak = sysdef["model_family"] in ("Local-MoE", "Tern")
    events = []

    def add(frac_lo, frac_hi, kind_, tool, summary, **kw):
        t = wall_s * rng.uniform(frac_lo, frac_hi)
        e = {"t_s": round(t, 1), "kind": kind_, "tool": tool, "summary": summary}
        e.update({k: v for k, v in kw.items() if v is not None})
        events.append(e)

    events.append({"t_s": 0.0, "kind": "prompt", "tool": None,
                   "summary": "Task prompt delivered (PROMPT.md, unchanged)"})
    orient = VIEWER_ORIENT if kind == "app" else GAME_ORIENT
    for i, (k, tool, what, summary) in enumerate(orient):
        lo = 0.002 + 0.004 * i
        if k == "read":
            add(lo, lo + 0.004, "read", tool, summary, path=what)
        else:
            add(lo, lo + 0.004, "command", tool, summary, command=what, exit_code=0,
                duration_s=round(rng.uniform(0.1, 2.0), 1))
    add(0.04, 0.05, "message", None, MESSAGES_START[kind])

    add(0.05, 0.06, "command", "bash", "Scaffold the project", command=stack["scaffold"], exit_code=0,
        duration_s=round(rng.uniform(6, 40), 1))
    add(0.06, 0.08, "command", "bash", "Install dependencies", command=stack["deps"], exit_code=0,
        duration_s=round(rng.uniform(8, 60), 1))
    add(0.07, 0.09, "write", "write", "Declare install, build, serve and test", path="lmark.json",
        lines_added=8, lines_removed=0)
    if fail == "install_offline":
        add(0.08, 0.10, "write", "write", "Ignore build output and lock files", path=".gitignore",
            lines_added=4, lines_removed=0, note="lists package-lock.json")

    if kind == "app":
        groups = [(VIEWER_WRITES_DATA, 0.09, 0.32), (VIEWER_TESTS, 0.18, 0.40), (VIEWER_PAGES, 0.30, 0.82)]
    else:
        groups = [(GAME_CORE, 0.08, 0.45), (GAME_SIM, 0.35, 0.72), (GAME_MODES, 0.60, 0.88)]
    for roles, lo, hi in groups:
        for role in roles:
            if role not in P:
                continue
            add(lo, hi, "write", "write", f"Create {P[role].split('/')[-1]}", path=P[role],
                lines_added=rng.randint(40, 420), lines_removed=0)
    if fail == "dependencies":
        add(0.10, 0.14, "command", "bash", "Install three.js", command="npm install three@0.182.0", exit_code=0,
            duration_s=4.1)
        add(0.12, 0.16, "command", "bash", "Vendor the library next to the game",
            command="mkdir -p vendor && cp node_modules/three/build/three.module.min.js vendor/", exit_code=0,
            duration_s=0.2)

    test_cmd = stack["lmark"]["test"]
    build_cmd = stack["lmark"]["build"]
    all_roles = [r for r in P if r not in ("readme",)]
    target = int(min(250, max(90, turns * (0.5 if not weak else 0.38))))
    while len(events) < target - 14:
        x = rng.random()
        lo, hi = 0.12, 0.95
        if x < 0.42:
            role = rng.choice(all_roles)
            add(lo, hi, "edit", "edit", rng.choice(["Fix", "Refine", "Tidy", "Handle edge case in", "Adjust"]) +
                " " + P[role].split("/")[-1], path=P[role], lines_added=rng.randint(1, 60),
                lines_removed=rng.randint(0, 40))
        elif x < 0.58:
            role = rng.choice(all_roles)
            add(lo, hi, "read", "read", "Re-read " + P[role].split("/")[-1], path=P[role])
        elif x < 0.76:
            failed = rng.random() < (0.38 if weak else 0.2)
            add(lo, hi, "command", "bash", "Run the tests", command=test_cmd, exit_code=1 if failed else 0,
                duration_s=round(rng.uniform(1.5, 25), 1),
                output_excerpt=(rng.choice(["1 failed, 23 passed", "AssertionError: expected 1094.2 to be close to 1095.4",
                                            "TypeError: Cannot read properties of undefined (reading 'measure')",
                                            "2 failed, 40 passed"]) if failed else None))
        elif x < 0.88:
            failed = rng.random() < (0.3 if weak else 0.12)
            add(lo, hi, "command", "bash", "Build", command=build_cmd, exit_code=1 if failed else 0,
                duration_s=round(rng.uniform(2, 40), 1),
                output_excerpt=("error TS2339: Property 'by_layer' does not exist on type 'Score'" if failed else None))
        else:
            add(0.2, hi, "browser", "browser", "Look at the rendered output", command=rng.choice(_shot_cmds(kind)),
                exit_code=0, duration_s=round(rng.uniform(3, 20), 1))

    if fail == "first_frame":
        add(0.90, 0.93, "edit", "edit", "Rename ocean UV varyings for the new foam pass", path=P["ocean_wgsl"],
            lines_added=14, lines_removed=12)
        add(0.93, 0.95, "command", "bash", "Run the tests", command=test_cmd, exit_code=0, duration_s=6.2,
            output_excerpt="58 passed (the shader is not compiled by the tests)")
    if fail == "console_errors":
        add(0.86, 0.90, "edit", "edit", "Show layer scores in the table", path=P.get("table", P["leaderboard"]),
            lines_added=22, lines_removed=6)

    add(0.94, 0.96, "write", "write", "Write the README", path="README.md", lines_added=rng.randint(40, 120),
        lines_removed=0)
    add(0.96, 0.985, "command", "bash", "Final tests", command=test_cmd, exit_code=0,
        duration_s=round(rng.uniform(2, 20), 1))
    add(0.97, 0.99, "command", "bash", "Final build", command=build_cmd, exit_code=0,
        duration_s=round(rng.uniform(2, 40), 1))

    for i in range(compactions):
        add(0.15 + 0.8 * i / max(1, compactions), 0.15 + 0.8 * (i + 1) / max(1, compactions), "compaction", None,
            "Context compacted by the harness", tokens_before=int(sysdef["context_tokens"] * rng.uniform(.55, .62)),
            tokens_after=rng.randint(24_000, 41_000))
    if fallback:
        t0 = wall_s * rng.uniform(0.38, 0.5)
        dur = rng.uniform(1100, 1500)
        events.append({"t_s": round(t0, 1), "kind": "model_switch", "tool": None,
                       "summary": f"Primary answered HTTP 429 for more than 2 minutes; switched to the fallback "
                                  f"{sysdef['fallbacks'][0]['model']}",
                       "model": sysdef["fallbacks"][0]["model"]})
        events.append({"t_s": round(t0 + dur, 1), "kind": "model_switch", "tool": None,
                       "summary": "Primary answers again; switched back", "model": sysdef["model"]})

    end_msg = {"app": "Done: the site builds offline, tests pass, every page checked at 1440 and 390 px.",
               "game": "Done: the game builds offline, tests pass, benchmark and step modes work."}[kind]
    events.append({"t_s": round(wall_s - rng.uniform(5, 40), 1), "kind": "message", "tool": None, "summary": end_msg})
    snaps = []
    for i, ok in enumerate(snapshot_states):
        t = (i + 1) * 600
        snaps.append({"t_s": t, "snapshot": i + 1, "commit": f"{rng.getrandbits(28):07x}", "gate_passed": ok})
        events.append({"t_s": float(t), "kind": "snapshot", "tool": None,
                       "summary": f"Orchestrator snapshot {i + 1}: gate {'passes' if ok else 'fails'}",
                       "snapshot": i + 1, "gate_passed": ok})
    events.sort(key=lambda e: (e["t_s"], e["kind"] != "prompt"))
    # turns: monotonic over the agent's own events
    n_agent = sum(1 for e in events if e["kind"] not in ("snapshot", "compaction", "model_switch", "prompt"))
    k = 0
    for e in events:
        if e["kind"] in ("snapshot", "compaction", "model_switch", "prompt"):
            e["turn"] = None
        else:
            k += 1
            e["turn"] = max(1, round(k * turns / n_agent))
    # the model that served each agent event (fallback window)
    if fallback:
        sw = [e for e in events if e["kind"] == "model_switch"]
        for e in events:
            if e["turn"] is not None:
                e["model"] = sysdef["fallbacks"][0]["model"] if sw[0]["t_s"] <= e["t_s"] < sw[1]["t_s"] else sysdef["model"]
    return {
        "synthetic": True,
        "spec": C.SPEC,
        "run": run_id,
        "system": sysdef["id"],
        "harness": sysdef["harness"],
        "harness_version": sysdef["harness_version"],
        "model": sysdef["model"],
        "started": start_iso,
        "duration_s": wall_s,
        "turns": turns,
        "event_kinds": ["prompt", "message", "read", "write", "edit", "command", "browser", "compaction",
                        "model_switch", "snapshot"],
        "events": events,
        "snapshots": snaps,
        "note": "Events are a sample of the agent's turns; every write, compaction, model switch and snapshot is "
                "included, routine reads and edits are thinned.",
    }
