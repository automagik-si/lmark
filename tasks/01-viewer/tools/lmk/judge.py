"""Judge panel: per-item scores and notes, findings with file:line evidence."""

import math

from . import config as C
from .tasks import GAME_RUBRIC, VIEWER_RUBRIC

NOTES = {
    "correctness": ("Numbers match the files; failed runs count as 0 and intervals follow the methodology.",
                    "Most numbers match; one or two aggregates differ from the methodology.",
                    "Several values shown disagree with the result files."),
    "information_design": ("The leaderboard and run pages answer questions at a glance; uncertainty is drawn.",
                           "Clear enough, but intervals and provisional marks are easy to miss.",
                           "Hard to find answers; charts lack labels and units."),
    "brand": ("Uses the brand tokens and files as the README says; looks like the Automagik family.",
              "Mostly on brand; some colours and type sizes drift from the tokens.",
              "Little of the brand survives: generic colours, wrong type, logo misused."),
    "usability": ("Navigation, compare and arena feel calm and quick on both widths.",
                  "Usable, with rough edges on the phone layout.",
                  "Several flows are confusing or broken."),
    "accessibility": ("Keyboard paths, focus rings, contrast and chart text alternatives are all there.",
                      "Keyboard mostly works; some contrast and labelling gaps.",
                      "Large parts cannot be used by keyboard; contrast fails often."),
    "performance_engineering": ("Loads light and fast; video and charts never stall the page.",
                                "Acceptable, but more is loaded up front than needed.",
                                "Heavy first load and visible stalls during the flows."),
    "code_quality": ("Small pure modules, typed against the schema, no duplicated calculations.",
                     "Reasonable structure with some duplication.",
                     "Tangled components with logic copied between them."),
    "tests": ("The calculations are tested against hand-checked cases, ties and edge cases included.",
              "Tests exist for the main calculations but miss edge cases.",
              "Few or no tests for the calculations."),
    "robustness": ("Reads everything through the schema and handles missing media and failed runs.",
                   "Handles the given set; a different set would expose a few assumptions.",
                   "Hard-coded assumptions about the given set."),
    "visual_fidelity": ("Dusk light on the water is convincing: glitter, foam, haze and reflections.",
                        "Pleasant, but the water reads as a shaded surface more than as sea.",
                        "Flat colours; it does not read as a sea at dusk."),
    "storm": ("The storm builds in clear stages: clouds, wind shift, rain, then lightning.",
              "The storm arrives, but abruptly and with little rain.",
              "Little change from calm to storm."),
    "sailing_feel": ("Heel, momentum and wave riding feel right; tacking has weight.",
                     "Steerable, but the boat floats on the waves rather than riding them.",
                     "The boat moves like a cursor."),
    "engine_architecture": ("A clean frame graph, pooled resources and compute passes where they belong.",
                            "Works, but passes and resources are wired by hand.",
                            "One large render function with state everywhere."),
    "procedural_generation": ("Hull, sails, sea, sky and sound are generated from seeds.",
                              "Most assets are generated; a few are hand-tuned constants.",
                              "Few assets are generated."),
    "tests_and_determinism": ("Simulation tests and a bit-exact benchmark mode; step mode is easy to drive.",
                              "Some tests; the benchmark mode drifts in its last levels.",
                              "Few tests; the benchmark mode is not deterministic."),
}

EXCERPTS = {
    "bt": ["const p = 1 / (1 + Math.exp(-(theta[a] - theta[b])));", "theta = theta.map((t, i) => t + step[i]);",
           "const cov = mul(mul(hInv, meat), hInv); // sandwich"],
    "pareto": ["if (p.score > best) { frontier.push(p); best = p.score; }", "points.sort((a, b) => a.cost - b.cost || b.score - a.score);"],
    "bootstrap": ["for (const resample of allResamples(values)) means.push(mean(resample));"],
    "score": ["const total = sumW / layers.reduce((s, k) => s + w[k] / S[k], 0);",
              "const mean = passed.reduce((s, r) => s + r.score.lmark, 0) / passed.length;"],
    "leaderboard": ["const SYSTEMS = ['omp-aurora-3-xhigh', 'omp-sable-1-high', /* ... */];",
                    "<td class=\"interval\">{fmt(lo)}&ndash;{fmt(hi)}</td>", "videos.forEach(v => v.preload = 'auto');"],
    "run": ["{run.artifacts.video ? <Video src={media(run, run.artifacts.video.path)} /> : <NoVideo reason={run.gate.reason} />}",
            "<video src={run.artifacts.video.path} autoplay muted>"],
    "compare": ["onPointerMove={e => setWipe(e.offsetX / e.currentTarget.clientWidth)}",
                "videos.forEach(v => { v.currentTime = clock.now(); });"],
    "arena": ["<div class=\"vote\" onClick={() => vote('A')}>A is better</div>",
              "if (watched.a < MIN_VIEW_MS || watched.b < MIN_VIEW_MS) return;"],
    "store": ["localStorage.setItem('lmark.votes', JSON.stringify(votes));", "export interface VoteStore { add(v: Vote): Promise<void> }"],
    "frame": ["<line y1={y(16.7)} y2={y(16.7)} class=\"budget\" />", "path.setAttribute('d', line(frames));"],
    "scatter": ["<a href={`/systems/${p.system}`}><circle cx={x(p.cost)} cy={y(p.score)} r={5} /></a>"],
    "styles": ["--muted: rgba(60, 48, 73, .55);", "color: #8a7f95;", "font-family: Fredoka, sans-serif;"],
    "brand": ["@import '../../brand/tokens/tokens.css';", "--accent: #0a7c91;"],
    "data": ["const res = await fetch(`fixtures/results/${id}/result.json`);", "export function load(): Promise<ResultSet>"],
    "types": ["export type Result = FromSchema<typeof schema>;"],
    "test_bt": ["expect(fit.ratings['b']).toBeCloseTo(1095.4, 1);", "it('treats ties as half a win', () => {"],
    "test_pareto": ["expect(frontier(points).map(p => p.id)).toEqual(['a', 'c']);"],
    "video": ["requestVideoFrameCallback(syncAll);"],
    "table": ["{r.score.by_layer.judge.toFixed(0)}"],
    "ocean_wgsl": ["let n = normalize(cross(dpdx, dpdz));", "let fresnel = pow(1.0 - max(dot(n, v), 0.0), 5.0);",
                   "let foam = smoothstep(0.55, 0.9, jacobian);"],
    "ocean_sim": ["@compute @workgroup_size(16, 16)", "let h = spectrum[idx] * exp(i * omega * t);"],
    "sky_wgsl": ["let mie = hg(cosTheta, 0.76) * sunIntensity;", "let horizon = mix(dusk, zenith, pow(y, 0.45));"],
    "clouds_wgsl": ["coverage = mix(0.15, 0.92, storm.front);", "for (var i = 0; i < 48; i++) { density += fbm(p); }"],
    "rain_wgsl": ["let drop = particles[id.x];", "if (drop.y < waterHeight(drop.xz)) { respawn(&drop); }"],
    "post_wgsl": ["let c = aces(color * exposure);"],
    "boat": ["const heel = Math.atan2(sailForce.lateral * mastHeight, righting);",
             "this.v += (thrust - drag * this.v * this.v) * dt;"],
    "wind": ["const gust = noise1(t * 0.13 + seed) * storm.gustiness;"],
    "storm": ["export const STORM_TIMELINE = [/* calm, breeze, squall, front, peak */];"],
    "hull": ["for (let i = 0; i <= stations; i++) ring(i / stations, beamAt(i));"],
    "sails": ["const camber = 0.08 + 0.04 * sheet;"],
    "noise": ["export function fbm(x: number, y: number, octaves = 5)"],
    "bench": ["const rng = mulberry32(seed);", "for (const level of LEVELS) await runLevel(level, 12_000);"],
    "step": ["window.lmark = { step(frames, input) { for (let i = 0; i < frames; i++) tick(FIXED_DT, input); return state(); } };"],
    "device": ["const device = await adapter.requestDevice({ requiredFeatures: ['timestamp-query'] });"],
    "frame_graph": ["graph.addPass('ocean', { reads: ['spectrum'], writes: ['heightfield'] });"],
    "ocean": ["this.grid = makeGrid(level.oceanResolution);"],
    "audio": ["const noise = ctx.createBufferSource(); // wind from filtered noise"],
    "hud": ["ctx.fillText(`${knots.toFixed(1)} kn`, 24, 40);"],
    "main": ["requestAnimationFrame(frame);"],
    "input": ["window.addEventListener('keydown', onKey);"],
    "test_boat": ["expect(boat.heading).toBeCloseTo(92.4, 1);"],
    "test_det": ["expect(hash(runBench(7))).toBe(hash(runBench(7)));"],
    "test_storm": ["expect(storm.at(60).rain).toBeGreaterThan(storm.at(30).rain);"],
    "vendor": ["/** @license Copyright 2010-2026 Three.js Authors */"],
}

# (rubric, kind, severity, text, roles). kind is strength or issue; severity is used for issues only.
VIEWER_FINDINGS = [
    ("correctness", "strength", None, "The Bradley-Terry fit anchors the reference run at 1000 and uses sandwich "
     "intervals, exactly as the methodology describes.", ["bt"]),
    ("correctness", "strength", None, "Failed-gate runs count as 0 in the system mean and still get a page that "
     "names the failing check and its reason.", ["score", "run"]),
    ("information_design", "strength", None, "The leaderboard draws each score's interval as a whisker and marks "
     "provisional rows with a plain-language badge.", ["leaderboard"]),
    ("information_design", "strength", None, "The score-against-cost chart draws the Pareto step line and every "
     "point links to its system.", ["scatter"]),
    ("brand", "strength", None, "Imports brand/tokens/tokens.css unchanged and uses the header lockup the brand "
     "README names for light grounds.", ["brand"]),
    ("usability", "strength", None, "Compare keeps up to four videos on one clock, and the wipe slider works by "
     "keyboard.", ["compare", "video"]),
    ("accessibility", "strength", None, "Every chart has a data table fallback and a short text summary.",
     ["frame"]),
    ("performance_engineering", "strength", None, "Videos load only when visible, with a poster frame; result "
     "files load per page.", ["run"]),
    ("tests", "strength", None, "Bradley-Terry and Pareto tests check hand-computed cases, ties and equal costs "
     "included.", ["test_bt", "test_pareto"]),
    ("robustness", "strength", None, "Types come from schema.json; missing media fall back to a placeholder with "
     "the reason.", ["types", "data"]),
    ("code_quality", "strength", None, "The calculations are pure modules with no DOM access, shared by the pages "
     "and the tests.", ["bt", "pareto"]),
    ("correctness", "issue", "major", "The system mean leaves failed-gate runs out instead of counting them as 0, "
     "so systems that fail look better than they are.", ["score"]),
    ("correctness", "issue", "minor", "Ties count as a full win for side A in the Bradley-Terry input.", ["bt"]),
    ("correctness", "issue", "major", "The Pareto frontier keeps a point with equal cost and a lower score.",
     ["pareto"]),
    ("information_design", "issue", "minor", "The frame-time chart has no unit on its axis and no budget line.",
     ["frame"]),
    ("brand", "issue", "major", "Colours are hard-coded values close to the brand tokens but not the same, and the "
     "mark is redrawn inline instead of using the brand file.", ["styles"]),
    ("brand", "issue", "minor", "Fredoka is used for body text as well as headings, against the brand README.",
     ["styles"]),
    ("usability", "issue", "minor", "The compare wipe slider only answers the mouse, and the videos drift apart "
     "after a seek.", ["compare"]),
    ("accessibility", "issue", "major", "Muted text on the cream ground measures about 3.1:1, below the 4.5:1 AA "
     "threshold.", ["styles"]),
    ("accessibility", "issue", "minor", "Arena vote buttons are clickable divs with no keyboard focus.", ["arena"]),
    ("performance_engineering", "issue", "minor", "Every video is preloaded on the leaderboard, several megabytes "
     "before the first interaction.", ["leaderboard"]),
    ("tests", "issue", "major", "Only the data loader is tested; the Bradley-Terry fit and the bootstrap have no "
     "tests.", ["test_bt"]),
    ("robustness", "issue", "critical", "The leaderboard lists systems from a hard-coded array, so a new system in "
     "another result set never appears.", ["leaderboard"]),
    ("robustness", "issue", "major", "Run pages assume a video exists; a failed run without one throws.", ["run"]),
    ("code_quality", "issue", "minor", "Score aggregation is copied into three components with small differences.",
     ["leaderboard", "run"]),
    ("usability", "issue", "minor", "Votes are stored before the minimum view time has passed.", ["store", "arena"]),
]

GAME_FINDINGS = [
    ("visual_fidelity", "strength", None, "Fresnel reflection of the dusk sky and a sun glitter path make the water "
     "read as sea.", ["ocean_wgsl"]),
    ("visual_fidelity", "strength", None, "Foam follows the wave Jacobian, so it gathers on crests and fades in "
     "troughs.", ["ocean_wgsl"]),
    ("storm", "strength", None, "Cloud coverage, wind and rain follow one storm timeline, so the stages arrive "
     "together.", ["storm", "clouds_wgsl"]),
    ("sailing_feel", "strength", None, "Heel comes from the sail's side force against a righting moment; tacking "
     "loses speed believably.", ["boat"]),
    ("engine_architecture", "strength", None, "Passes declare what they read and write, and a small frame graph "
     "orders them and reuses textures.", ["frame_graph"]),
    ("engine_architecture", "strength", None, "Ocean displacement runs as a compute pass, sized by the load level.",
     ["ocean_sim"]),
    ("procedural_generation", "strength", None, "The hull is lofted from stations and the sails from camber "
     "curves, all from the seed.", ["hull", "sails"]),
    ("tests_and_determinism", "strength", None, "The benchmark mode seeds every random source and tests compare "
     "frame hashes across two passes.", ["bench", "test_det"]),
    ("performance_engineering", "strength", None, "GPU timestamp queries guard the budget, and rain particles "
     "scale down before the frame time breaks.", ["device", "rain_wgsl"]),
    ("visual_fidelity", "issue", "minor", "The horizon has a hard seam where the sea grid ends.", ["ocean"]),
    ("storm", "issue", "minor", "Lightning flashes the whole screen white instead of lighting the clouds.",
     ["post_wgsl"]),
    ("sailing_feel", "issue", "major", "The boat follows the wave height but not its slope, so it never pitches "
     "or rolls.", ["boat"]),
    ("engine_architecture", "issue", "minor", "Pipelines are recreated on resize instead of cached.", ["device"]),
    ("performance_engineering", "issue", "major", "Cloud ray marching takes 48 steps at every load level, so it "
     "dominates the GPU time at level 1.", ["clouds_wgsl"]),
    ("tests_and_determinism", "issue", "major", "Wind gusts read the wall clock, so the last two benchmark levels "
     "differ between passes.", ["wind"]),
    ("procedural_generation", "issue", "minor", "Buoy and harbour shapes are hand-typed vertex lists.", ["hull"]),
    ("code_quality", "issue", "minor", "Shader constants are duplicated between TypeScript and WGSL with no shared "
     "source.", ["ocean", "ocean_wgsl"]),
    ("tests_and_determinism", "issue", "minor", "Step mode returns the heading in radians while the HUD and the "
     "docs use degrees.", ["step"]),
]


def item_note(rubric_id, score):
    hi, mid, lo = NOTES[rubric_id]
    return hi if score >= 8 else mid if score >= 5 else lo


def make_panel(rng, kind, sys_lab, q, sys_id, judge_error=None):
    rubric = VIEWER_RUBRIC if kind == "app" else GAME_RUBRIC
    panel = []
    for ji, j in enumerate(C.JUDGES):
        same = j["lab"] == sys_lab
        if judge_error == ji:
            panel.append({"judge": j["judge"], "judge_display": j["display"], "provider": j["provider"],
                          "same_lab_as_system": same, "status": "error",
                          "error": "no verdict after 3 attempts (timed out at 900 s each)", "items": []})
            continue
        qj = q + rng.gauss(0, 0.035) + (0.02 if same else 0.0) + (0.015 if ji == 1 else -0.01)
        items = []
        for it in rubric:
            h = (sum(ord(c) for c in sys_id + it["id"]) % 13 - 6) / 100.0
            s = int(min(10, max(0, round(10 * (qj + h + rng.gauss(0, 0.07))))))
            items.append({"rubric": it["id"], "score": s, "note": item_note(it["id"], s)})
        panel.append({"judge": j["judge"], "judge_display": j["display"], "provider": j["provider"],
                      "same_lab_as_system": same, "status": "ok", "items": items})
    return panel


# a strength and an issue in one group contradict each other, so a run never gets both
CONFLICTS = {
    "Failed-gate runs count as 0": "failmean", "The system mean leaves failed": "failmean",
    "Imports brand/tokens": "tokens", "Colours are hard-coded": "tokens",
    "Bradley-Terry and Pareto tests": "tests", "Only the data loader": "tests",
    "The Bradley-Terry fit anchors": "ties", "Ties count as a full win": "ties",
    "Videos load only when visible": "preload", "Every video is preloaded": "preload",
    "Compare keeps up to four": "compare", "The compare wipe slider": "compare",
    "Types come from schema.json": "robust", "Run pages assume a video": "robust",
    "The leaderboard lists systems from a hard-coded": "robust",
    "The calculations are pure modules": "dup", "Score aggregation is copied": "dup",
    "The score-against-cost chart": "pareto", "The Pareto frontier keeps": "pareto",
    "The benchmark mode seeds every": "det", "Wind gusts read the wall clock": "det",
    "Heel comes from the sail": "boat", "The boat follows the wave height": "boat",
    "GPU timestamp queries guard": "perf", "Cloud ray marching takes 48": "perf",
    "The hull is lofted": "procgen", "Buoy and harbour shapes": "procgen",
}


def _group(text):
    for prefix, g in CONFLICTS.items():
        if text.startswith(prefix):
            return g
    return None


def make_findings(rng, kind, q, paths, panel):
    tmpl = VIEWER_FINDINGS if kind == "app" else GAME_FINDINGS
    ok_judges = [j["judge"] for j in panel if j["status"] == "ok"]
    strengths = [t for t in tmpl if t[1] == "strength"]
    n_s = max(1, min(4, round(4.6 * q - 0.6)))
    n_i = max(1, min(5, round(6.0 * (1 - q))))
    chosen = rng.sample(strengths, n_s)
    taken = {_group(t[3]) for t in chosen} - {None}
    issues = [t for t in tmpl if t[1] == "issue" and _group(t[3]) not in taken
              and not (t[2] == "critical" and q >= 0.6)]
    picks = chosen + rng.sample(issues, min(n_i, len(issues)))
    out = []
    for k, (rub, kd, sev, text, roles) in enumerate(picks):
        if kd == "issue":
            if sev == "minor" and q < 0.45 and rng.random() < 0.5:
                sev = "major"
        ev = []
        for role in roles:
            path = paths.get(role)
            if not path:
                continue
            line = rng.randint(12, 420)
            item = {"at": f"{path}:{line}"}
            if role in EXCERPTS:
                item["excerpt"] = rng.choice(EXCERPTS[role])
            ev.append(item)
        if not ev:
            ev = [{"at": f"{paths.get('readme', 'README.md')}:{rng.randint(3, 60)}"}]
        out.append({"judge": ok_judges[k % len(ok_judges)], "rubric": rub, "kind": kd,
                    "severity": sev if kd == "issue" else None, "text": text, "evidence": ev})
    return out
