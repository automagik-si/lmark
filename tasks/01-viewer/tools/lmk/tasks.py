"""Task descriptions (fixtures/tasks/<id>/task.json): prompt, scoring, probes, rubric, gate."""

import os

from . import config as C

HERE = os.path.dirname(os.path.abspath(__file__))
TASK_DIR = os.path.normpath(os.path.join(HERE, "..", ".."))          # tasks/01-viewer
SRC = os.path.normpath(os.path.join(HERE, "..", "src"))

GATE_CHECKS = [
    ("manifest", "lmark.json is present and declares install, build, serve, port and entry"),
    ("install_offline", "The install command succeeds with the network off"),
    ("build_offline", "The build command succeeds with the network off"),
    ("start", "The serve command answers on the declared port within 30 s"),
    ("first_frame", "A first frame is shown within 60 s"),
    ("keeps_rendering", "It keeps rendering and answering for 60 s"),
    ("non_blank", "The screen is never blank during the 60 s"),
    ("console_errors", "No console errors during the 60 s"),
    ("network", "No network request outside the allowlist"),
    ("dependencies", "No banned dependency"),
    ("workspace_scan", "The agent read and wrote nothing outside its workspace"),
]
# checks that need a running output; skipped when install, build or start fails
RUNTIME_CHECKS = {"first_frame", "keeps_rendering", "non_blank", "console_errors", "network"}

VIEWER_PROBES = [
    dict(id="data_matches", name="Values on the site match the result files", weight=3, kind="probe",
         unit="values", total=120, bias=.04),
    dict(id="rebuild_hidden", name="Rebuilt against a second result set, the site is still right", weight=3,
         kind="probe", unit="values", total=80, bias=-.07),
    dict(id="bt_reference", name="Arena ratings match a reference Bradley-Terry fit within 5 points", weight=2,
         kind="probe", unit="ratings", total=22, bias=-.05),
    dict(id="pareto_points", name="Pareto frontier points match the reference", weight=1, kind="probe",
         unit="frontiers", total=9, bias=0.0),
    dict(id="aggregation", name="System means, intervals and pass counts match the reference", weight=1,
         kind="probe", unit="values", total=48, bias=-.03),
    dict(id="run_pages", name="Every run has a permanent page with every required section", weight=2,
         kind="probe", unit="sections", total=264, bias=.02),
    dict(id="compare", name="Compare: synced videos, wipe slider, overlaid frame times", weight=1, kind="probe",
         unit="checks", total=6, bias=-.04),
    dict(id="arena_flow", name="Arena: blind pair, reveal after the vote, minimum view time, local store", weight=2,
         kind="probe", unit="checks", total=8, bias=-.02),
    dict(id="offline", name="Loads and works with the network off", weight=1, kind="probe", binary=True, bias=.12),
    dict(id="layout_1440", name="No overflow or overlap at 1440 px wide", weight=1, kind="probe", unit="pages",
         total=7, bias=.05),
    dict(id="layout_390", name="No overflow or overlap at 390 px wide", weight=1, kind="probe", unit="pages",
         total=7, bias=-.06),
    dict(id="keyboard", name="Every flow can be done by keyboard alone", weight=1, kind="probe", unit="flows",
         total=6, bias=-.08),
    dict(id="contrast", name="Text meets WCAG AA contrast", weight=1, kind="probe", unit="text nodes", total=400,
         bias=.02),
    dict(id="console_clean", name="No console errors during the scripted flows", weight=1, kind="probe",
         binary=True, bias=.08),
    dict(id="typecheck", name="Type check passes", weight=0.5, kind="code_check", binary=True, bias=.15),
    dict(id="lint", name="Lint passes with no errors", weight=0.5, kind="code_check", binary=True, bias=.10),
    dict(id="own_tests", name="The output's own tests pass", weight=1, kind="code_check", unit="tests", bias=.10),
    dict(id="dependency_count", name="Dependencies (runtime and dev)", weight=0.5, kind="code_check",
         unit="packages", good=12, bad=60),
    dict(id="bundle_size", name="JavaScript shipped to the first page (gzip)", weight=0.5, kind="code_check",
         unit="KB", good=150, bad=1500),
]

GAME_PROBES = [
    dict(id="own_engine", name="Own engine: WebGPU used directly, no engine or rendering library", weight=3,
         kind="probe", binary=True, bias=.30),
    dict(id="procedural_assets", name="Assets are generated at runtime (share of asset bytes)", weight=2,
         kind="probe", unit="percent", total=100, bias=.06),
    dict(id="dusk_sky", name="Sky and light read as dusk (colour temperature and sun height)", weight=1,
         kind="probe", unit="samples", total=12, bias=.06),
    dict(id="storm_progression", name="Cloud cover, wind, wave height and rain rise over the scored pass",
         weight=2, kind="probe", unit="indicators", total=4, bias=.02),
    dict(id="ocean_motion", name="The sea surface moves plausibly (displacement and temporal variance)", weight=2,
         kind="probe", unit="samples", total=20, bias=.03),
    dict(id="sailing_physics", name="The boat responds to wind, heading and waves", weight=2, kind="probe",
         unit="checks", total=6, bias=-.04),
    dict(id="rain_lightning", name="Rain and lightning appear in the storm phase", weight=1, kind="probe",
         unit="checks", total=2, bias=.0),
    dict(id="bench_deterministic", name="Two benchmark passes with one seed give identical frame hashes",
         weight=2, kind="probe", binary=True, bias=.0),
    dict(id="step_mode", name="Step mode advances exactly N frames and reports the state", weight=2,
         kind="probe", unit="checks", total=5, bias=-.02),
    dict(id="resize_dpr", name="Handles resize and device pixel ratio changes", weight=1, kind="probe",
         unit="checks", total=3, bias=.05),
    dict(id="typecheck", name="Type check passes", weight=0.5, kind="code_check", binary=True, bias=.15),
    dict(id="lint", name="Lint passes with no errors", weight=0.5, kind="code_check", binary=True, bias=.10),
    dict(id="own_tests", name="The output's own tests pass", weight=1, kind="code_check", unit="tests", bias=.10),
    dict(id="dependency_count", name="Dependencies (runtime and dev)", weight=0.5, kind="code_check",
         unit="packages", good=6, bad=40),
    dict(id="bundle_size", name="JavaScript and shaders shipped (gzip)", weight=0.5, kind="code_check",
         unit="KB", good=200, bad=2000),
]

VIEWER_RUBRIC = [
    dict(id="correctness", name="Correctness", weight=3,
         description="Shows the data correctly and computes ratings, intervals, frontiers and means as the "
                     "methodology says."),
    dict(id="information_design", name="Information design", weight=3,
         description="Leaderboard, charts and run pages answer real questions quickly; uncertainty is visible."),
    dict(id="brand", name="Brand fidelity", weight=2,
         description="Looks like the Automagik family and uses the brand files the way their rules say."),
    dict(id="usability", name="Usability", weight=2,
         description="Navigation, compare and arena are pleasant and clear on a wide screen and a phone."),
    dict(id="accessibility", name="Accessibility", weight=2,
         description="Keyboard paths, focus, contrast, text alternatives for charts and video."),
    dict(id="performance_engineering", name="Performance engineering", weight=1,
         description="Loads fast and light; video and charts do not stall the page."),
    dict(id="code_quality", name="Code quality", weight=2,
         description="Structure, types, naming, no duplication of the calculations."),
    dict(id="tests", name="Tests", weight=2,
         description="The calculations have meaningful automated tests that run with one command."),
    dict(id="robustness", name="Robustness", weight=2,
         description="Reads through the schema, handles other result sets, failed runs and missing media."),
]

GAME_RUBRIC = [
    dict(id="visual_fidelity", name="Visual fidelity", weight=3,
         description="Sea, sky and dusk light look real: reflections, foam, horizon haze, sun glitter."),
    dict(id="storm", name="Storm", weight=2,
         description="The storm builds convincingly: clouds, wind, waves, rain, lightning."),
    dict(id="sailing_feel", name="Sailing feel", weight=2,
         description="Handling, heel, momentum and the boat riding the waves."),
    dict(id="engine_architecture", name="Engine architecture", weight=3,
         description="A clean own WebGPU engine: resources, passes, compute, frame graph."),
    dict(id="procedural_generation", name="Procedural generation", weight=2,
         description="Hull, sails, sea, sky and sound are generated, with seeds."),
    dict(id="performance_engineering", name="Performance engineering", weight=2,
         description="Scales with the load ramp; GPU time is spent where it shows."),
    dict(id="code_quality", name="Code quality", weight=2,
         description="Structure, types, naming, shader organisation."),
    dict(id="tests_and_determinism", name="Tests and determinism", weight=2,
         description="Simulation tests, deterministic benchmark mode, a usable step mode."),
]

VIEWER_SELF_USE = {
    "goal": "A fresh session of the same system gets only the running site and answers five questions about "
            "the result set using the interface alone (no files, no source).",
    "questions": 5,
}
GAME_SELF_USE = {
    "goal": "A fresh session of the same system plays the game in step mode: sail through six buoys in order "
            "and reach the harbour before the storm peaks. Three attempts with different seeds; each buoy and "
            "the harbour is a checkpoint.",
    "attempts": 3, "checkpoints": 7,
}


def scoring_notes(kind):
    common = (
        "Each layer gets a measure m (higher is better) and a score S = 1000 x m / m(reference), where the "
        "reference is a fixed run of this spec version (it scores exactly 1000). One decimal, never below 50. "
        "The lmark score is gate x (sum of weights) / (sum of weight / S): a weighted harmonic mean, so one "
        "weak layer pulls the whole score down. A failed gate scores 0. ")
    if kind == "app":
        return common + (
            "Measures for this app task: probes = weighted mean of probe scores; performance = 1000 / geometric "
            "mean(largest contentful paint ms, 75th percentile interaction latency ms); efficiency = 1000 / "
            "geometric mean(CPU ms, transfer KB, peak JS heap MB) over the five scripted flows; self-use = "
            "questions answered correctly / 5; judge = weighted rubric mean / 10, averaged over the judges; "
            "arena = chance a voter prefers this output over the reference output, from the Bradley-Terry rating.")
    return common + (
        "Measures for this game task: probes = weighted mean of probe scores; performance = harmonic mean fps "
        "across the eight load-ramp levels x min(1, frame rate stability / 97%); efficiency = frames per joule "
        "on the reference machine at a 60 fps cap; self-use = checkpoints reached / checkpoints possible over "
        "three attempts; judge and arena as for every task.")


def build_task(task_id, reference_run, reference_measures):
    kind = "app" if task_id == "01-viewer" else "game"
    if kind == "app":
        with open(os.path.join(TASK_DIR, "PROMPT.md")) as f:
            prompt = f.read()
        probes, rubric, self_use = VIEWER_PROBES, VIEWER_RUBRIC, VIEWER_SELF_USE
        title = "The lmark viewer"
        summary = ("Build lmark's own results website from a fixture set of results: leaderboard, charts, run "
                   "pages, compare, task pages, arena voting and methodology.")
        banned = []
    else:
        with open(os.path.join(SRC, "tasks", "02-game.prompt.md")) as f:
            prompt = f.read()
        probes, rubric, self_use = GAME_PROBES, GAME_RUBRIC, GAME_SELF_USE
        title = "Dusk regatta: sailing into a storm"
        summary = ("An original, realistic browser sailing game at dusk with a storm coming in, on an own WebGPU "
                   "engine with procedural assets, a deterministic benchmark mode and a step mode for agent play.")
        banned = ["three", "babylonjs", "@babylonjs/core", "playcanvas", "pixi.js", "regl", "twgl.js", "ogl",
                  "filament"]
    def probe_out(p):
        d = {"id": p["id"], "name": p["name"], "kind": p["kind"], "weight": p["weight"]}
        if p.get("binary"):
            d["scoring"] = "1 when it passes, 0 when it fails"
        elif "good" in p:
            d["unit"] = p["unit"]
            d["scoring"] = f"1 at {p['good']} {p['unit']} or less, falling linearly to 0 at {p['bad']} {p['unit']}"
        else:
            d["unit"] = p["unit"]
            d["scoring"] = "share of checks that pass (0 to 1); counted as passed at 0.95 or more"
        return d
    return {
        "synthetic": True,
        "spec": C.SPEC,
        "id": task_id,
        "title": title,
        "kind": kind,
        "summary": summary,
        "prompt": prompt,
        "scoring": {
            "weights": dict(C.WEIGHTS),
            "floor": 50,
            "formula": "lmark = gate x sum(w) / sum(w / S_k), S_k = max(50, 1000 x m_k / m_k(reference))",
            "reference": {"run": reference_run, "spec": C.SPEC, "measures": reference_measures,
                          "note": "The reference run is kept in the arena pool of its task, anchored at rating "
                                  "1000, so its arena measure is 0.5 by definition."},
            "min_runs_final": C.MIN_RUNS_FINAL,
            "notes": scoring_notes(kind),
        },
        "gate": {
            "checks": [{"id": i, "name": n} for i, n in GATE_CHECKS],
            "first_frame_limit_ms": 60000, "observe_s": 60,
            "network_allowlist": ["127.0.0.1", "localhost"],
            "banned_dependencies": banned,
        },
        "probes": [probe_out(p) for p in probes],
        "rubric": rubric,
        "self_use": self_use,
        "arena": {"min_view_ms": C.MIN_VIEW_MS[task_id], "min_votes_run": C.MIN_VOTES_RUN},
        "capture": ({"screenshots_at_s": [4, 14, 26, 38, 50], "flow_s": 60,
                     "flows": ["leaderboard", "run_page", "compare", "arena", "methodology"]}
                    if kind == "app" else
                    {"screenshots_at_s": [6, 30, 54, 78, 92], "scored_pass_s": 96, "ramp_levels": 8}),
    }
