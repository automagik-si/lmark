"""Systems, prices, run plans and latent qualities for the lmark task-1 fixtures.

Everything the generator invents starts here. Each run gets latent values (how good
the output is on each layer, how long and expensive the build was); the generator
turns them into raw measurements, and the scores are then computed from those
measurements by the reference implementation, never typed in.
"""

SPEC = "lmark/0.1"
# All systems, models and labs below are fictional. The fixtures are synthetic: invented for developing and
# testing the viewer, not measurements of any real model or vendor.
JUDGES = [
    {"judge": "sable-1", "display": "Sable 1", "provider": "brightwater", "lab": "brightwater"},
    {"judge": "kestrel-2-pro", "display": "Kestrel 2 Pro", "provider": "corvid", "lab": "corvid"},
]
PROVIDERS = {"brightwater": "Brightwater Labs", "corvid": "Corvid Research", "saltmarsh": "Saltmarsh AI",
             "tidewell": "Tidewell Labs", "pinecrest": "Pinecrest AI", "local": "Local (served on the build host)"}

BUILD_MACHINE = {"id": "bench-host", "role": "runs the agents and serves the local model",
                 "cpu": "12-core x86-64 mini PC", "gpu": "integrated GPU", "memory_gb": 96, "os": "Linux"}
REFERENCE_MACHINE = {"id": "reference-laptop", "role": "renders, measures and captures every output",
                     "cpu": "14-core laptop CPU", "gpu": "20-core integrated GPU", "memory_gb": 48,
                     "os": "macOS", "display": "3024 x 1964, 120 Hz"}
BROWSER = "Chromium 154.0.7712.31"
NODE = "22.21.1"
ELECTRICITY_USD_PER_KWH = 0.20
PUBLIC_BASE = "https://lmark.automagik.si"

# API list prices in USD per million tokens. Reasoning tokens are billed as output.
SYSTEMS = {
    "omp-aurora-3-xhigh": dict(
        harness="omp", harness_version="19.2.1", model="aurora-3", model_display="Aurora 3",
        model_family="Aurora", provider="brightwater", lab="brightwater", effort="xhigh", context_tokens=1_000_000,
        prices=dict(input=5.0, cache_hit=0.5, cache_write=6.25, reasoning=25.0, output=25.0)),
    "omp-aurora-3-high": dict(
        harness="omp", harness_version="19.3.0", model="aurora-3", model_display="Aurora 3",
        model_family="Aurora", provider="brightwater", lab="brightwater", effort="high", context_tokens=1_000_000,
        prices=dict(input=5.0, cache_hit=0.5, cache_write=6.25, reasoning=25.0, output=25.0)),
    "omp-sable-1-high": dict(
        harness="omp", harness_version="19.2.1", model="sable-1", model_display="Sable 1",
        model_family="Sable", provider="brightwater", lab="brightwater", effort="high", context_tokens=1_000_000,
        prices=dict(input=10.0, cache_hit=1.0, cache_write=12.5, reasoning=50.0, output=50.0)),
    "omp-kestrel-2-high": dict(
        harness="omp", harness_version="19.2.1", model="kestrel-2", model_display="Kestrel 2",
        model_family="Kestrel", provider="corvid", lab="corvid", effort="high", context_tokens=1_050_000,
        prices=dict(input=2.5, cache_hit=0.25, cache_write=0.0, reasoning=15.0, output=15.0)),
    "omp-kestrel-2-pro-max": dict(
        harness="omp", harness_version="19.2.1", model="kestrel-2-pro", model_display="Kestrel 2 Pro",
        model_family="Kestrel", provider="corvid", lab="corvid", effort="max", context_tokens=1_050_000,
        prices=dict(input=6.0, cache_hit=0.6, cache_write=0.0, reasoning=30.0, output=30.0),
        fallbacks=[{"model": "kestrel-2", "provider": "corvid",
                    "when": "the primary answers HTTP 429 or 5xx for more than 2 minutes; "
                            "the harness returns to the primary as soon as it answers again"}]),
    "omp-tern-4-high": dict(
        harness="omp", harness_version="19.2.1", model="tern-4", model_display="Tern 4",
        model_family="Tern", provider="saltmarsh", lab="saltmarsh", effort="high", context_tokens=512_000,
        prices=dict(input=0.30, cache_hit=0.03, cache_write=0.0, reasoning=1.20, output=1.20)),
    "omp-local-moe-24b": dict(
        harness="omp", harness_version="19.2.1", model="local-moe-24b", model_display="Local-MoE 24B",
        model_family="Local-MoE", provider="local", lab="local", effort="default", context_tokens=262_144,
        prices=None,
        serving={"engine": "llama.cpp", "engine_version": "b7342", "host": "bench-host", "quantization": "Q6_K",
                 "context_tokens": 262_144, "accelerator": "integrated GPU (Vulkan)", "parallel_slots": 1}),
    "omp-heron-5-high": dict(
        harness="omp", harness_version="19.3.0", model="heron-5", model_display="Heron 5",
        model_family="Heron", provider="tidewell", lab="tidewell", effort="high", context_tokens=200_000,
        prices=dict(input=0.60, cache_hit=0.11, cache_write=0.0, reasoning=2.20, output=2.20)),
    "omp-lark-3-high": dict(
        harness="omp", harness_version="19.3.0", model="lark-3", model_display="Lark 3",
        model_family="Lark", provider="pinecrest", lab="pinecrest", effort="high", context_tokens=262_144,
        prices=dict(input=0.60, cache_hit=0.15, cache_write=0.0, reasoning=2.50, output=2.50)),
}

# ---------------------------------------------------------------- latent profiles
# Per system and task. probes/judge/self: 0..1 quality; arena: Bradley-Terry strength (natural log,
# relative to the reference system); process: turns, avg context per turn, reasoning and output
# tokens per turn, wall hours, minutes to first working version.

VIEWER = {
    "omp-aurora-3-xhigh": dict(probes=.93, judge=.82, self=.93, lcp=820, inp=58, cpu=2100, xfer=900, heap=72,
                               arena=1.05, turns=285, ctx=80_000, rpt=1500, opt=640, hours=2.9, first_min=45,
                               stack="aurora"),
    "omp-aurora-3-high": dict(probes=.90, judge=.78, self=.88, lcp=840, inp=60, cpu=1950, xfer=840, heap=68,
                              arena=0.85, turns=230, ctx=72_000, rpt=900, opt=600, hours=2.2, first_min=40,
                              stack="aurora"),
    "omp-sable-1-high": dict(probes=.90, judge=.85, self=.88, lcp=760, inp=64, cpu=1700, xfer=620, heap=60,
                               arena=1.00, turns=205, ctx=78_000, rpt=1100, opt=700, hours=2.3, first_min=35,
                               stack="sable"),
    "omp-kestrel-2-high": dict(probes=.78, judge=.66, self=.80, lcp=980, inp=72, cpu=1850, xfer=640, heap=58,
                                 arena=0.0, turns=215, ctx=70_000, rpt=1200, opt=560, hours=1.6, first_min=35,
                                 stack="kestrel"),
    "omp-kestrel-2-pro-max": dict(probes=.88, judge=.80, self=.86, lcp=900, inp=61, cpu=2400, xfer=1100, heap=84,
                                  arena=0.85, turns=300, ctx=88_000, rpt=2900, opt=520, hours=3.4, first_min=55,
                                  stack="kestrelpro"),
    "omp-tern-4-high": dict(probes=.66, judge=.55, self=.62, lcp=1250, inp=95, cpu=2600, xfer=1450,
                                 heap=96, arena=-0.45, turns=265, ctx=60_000, rpt=1900, opt=600, hours=2.2,
                                 first_min=75, stack="tern"),
    "omp-local-moe-24b": dict(probes=.47, judge=.38, self=.45, lcp=1500, inp=130, cpu=900, xfer=210,
                                     heap=31, arena=-1.10, turns=540, ctx=68_000, rpt=700, opt=420, hours=7.0,
                                     first_min=170, power_w=88, stack="localmoe"),
    "omp-heron-5-high": dict(probes=.72, judge=.60, self=.70, lcp=1100, inp=84, cpu=2250, xfer=980, heap=77,
                                  arena=-0.15, turns=250, ctx=64_000, rpt=1600, opt=520, hours=2.6, first_min=60,
                                  stack="heron"),
    "omp-lark-3-high": dict(probes=.70, judge=.58, self=.66, lcp=1150, inp=88, cpu=2300, xfer=1020, heap=80,
                             arena=-0.25, turns=240, ctx=66_000, rpt=1700, opt=560, hours=2.4, first_min=70,
                             stack="lark"),
}

GAME = {
    "omp-kestrel-2-pro-max": dict(probes=.90, judge=.80, self=.80, fps=178, decay=.735, stab=98.6, fpj=7.8,
                                  arena=1.00, turns=360, ctx=96_000, rpt=3100, opt=560, hours=4.8, first_min=80,
                                  stack="kestrelpro"),
    "omp-sable-1-high": dict(probes=.87, judge=.84, self=.72, fps=152, decay=.74, stab=98.1, fpj=7.1,
                               arena=0.75, turns=250, ctx=84_000, rpt=1200, opt=760, hours=3.8, first_min=60,
                               stack="sable"),
    "omp-aurora-3-xhigh": dict(probes=.85, judge=.80, self=.76, fps=164, decay=.72, stab=96.2, fpj=8.4,
                               arena=0.55, turns=330, ctx=86_000, rpt=1600, opt=690, hours=4.2, first_min=70,
                               stack="aurora"),
    "omp-aurora-3-high": dict(probes=.83, judge=.77, self=.70, fps=158, decay=.72, stab=97.4, fpj=8.0,
                              arena=0.45, turns=270, ctx=78_000, rpt=950, opt=640, hours=3.3, first_min=60,
                              stack="aurora"),
    "omp-kestrel-2-high": dict(probes=.76, judge=.66, self=.60, fps=140, decay=.73, stab=97.8, fpj=6.5,
                                 arena=0.0, turns=250, ctx=74_000, rpt=1300, opt=580, hours=3.1, first_min=55,
                                 stack="kestrel"),
    "omp-tern-4-high": dict(probes=.60, judge=.50, self=.40, fps=110, decay=.70, stab=95.0, fpj=5.2,
                                 arena=-0.5, turns=300, ctx=62_000, rpt=2000, opt=620, hours=3.5, first_min=100,
                                 stack="tern"),
    "omp-local-moe-24b": dict(probes=.45, judge=.36, self=.30, fps=95, decay=.70, stab=94.0, fpj=4.6,
                                     arena=-1.2, turns=610, ctx=70_000, rpt=720, opt=430, hours=9.6,
                                     first_min=260, power_w=91, stack="localmoe"),
    "omp-heron-5-high": dict(probes=.70, judge=.58, self=.52, fps=124, decay=.71, stab=97.1, fpj=5.9,
                                  arena=-0.2, turns=290, ctx=66_000, rpt=1700, opt=540, hours=3.6, first_min=90,
                                  stack="heron"),
    "omp-lark-3-high": dict(probes=.68, judge=.56, self=.48, fps=118, decay=.71, stab=96.8, fpj=5.6,
                             arena=-0.3, turns=280, ctx=68_000, rpt=1800, opt=560, hours=3.4, first_min=95,
                             stack="lark"),
}

PROFILES = {"01-viewer": VIEWER, "02-game": GAME}

# ---------------------------------------------------------------- failures

FAILURES = {
    "install_offline": dict(
        reason="`npm ci` cannot run: the workspace has no package-lock.json (the agent's .gitignore excluded "
               "it), so nothing installs with the network off.",
        detail="npm error code EUSAGE\nnpm error The `npm ci` command can only install with an existing "
               "package-lock.json or npm-shrinkwrap.json with lockfileVersion >= 1."),
    "console_errors": dict(
        reason="The leaderboard throws on runs that failed the gate: it reads score.by_layer.judge, "
               "but by_layer holds nulls for those runs, so the table stops rendering after the first failed run.",
        detail="Uncaught TypeError: Cannot read properties of null (reading 'toFixed')\n"
               "    at LayerCell (src/components/ScoreTable.tsx:88:41)"),
    "first_frame": dict(
        reason="No frame within 60 s. A late refactor of the ocean shader left an unresolved name, the WGSL "
               "module fails to compile and the render pipeline is never created. Earlier snapshots rendered.",
        detail="GPUValidationError: Error while parsing WGSL: :212:18 error: unresolved value 'uv0'\n"
               "  - While validating [ShaderModuleDescriptor \"ocean\"]"),
    "dependencies": dict(
        reason="The game draws with a vendored copy of three.js (vendor/three.module.min.js, r182). The task "
               "requires an own WebGPU engine with no engine libraries.",
        detail="banned: three (vendor/three.module.min.js, 671 KB, matched by content hash and header "
               "comment 'three.js r182')"),
    "start": dict(
        reason="The serve command listens on port 5173, but lmark.json declares 4173, so nothing answers on the "
               "declared port within 30 s.",
        detail="GET http://127.0.0.1:4173/ -> connection refused (30 attempts over 30 s); "
               "server log: 'Local: http://localhost:5173/'"),
    "network": dict(
        reason="The site loads its fonts from a public font CDN (fonts.cdn.example) instead of the brand "
               "files in brand/fonts. Requests outside the allowlist fail the gate.",
        detail="blocked: https://fonts.cdn.example/css2?family=Fredoka:wght@400;600 (1 request)\n"
               "blocked: https://static.fonts.cdn.example/fredoka/v14/fredoka-latin.woff2 (2 requests)"),
    "non_blank": dict(
        reason="The page renders, then goes blank 23 s in: a resize handler re-renders the whole app in a loop "
               "until the stack overflows and the body is left empty.",
        detail="frame variance fell to 0.0 at t = 23.4 s and stayed there\n"
               "Uncaught RangeError: Maximum call stack size exceeded at render (app.js:412:7)"),
}

# ---------------------------------------------------------------- run plans
# (task, system, run number, start date, extra). Extra keys: fail (a FAILURES key), fallback (turns
# served by the fallback model), judge_error (index of the judge that failed), reference (True),
# late (fewer arena votes: the run finished near the end of the voting window), need_votes (must reach the
# arena minimum, so the system can be final), first_working_ok.

STARTER_RUNS = [
    # 01-viewer
    ("01-viewer", "omp-kestrel-2-high", 1, "2026-11-12T08:40:00Z", dict(reference=True)),
    ("01-viewer", "omp-aurora-3-xhigh", 1, "2026-11-12T13:05:00Z", dict(need_votes=True)),
    ("01-viewer", "omp-sable-1-high", 1, "2026-11-13T09:20:00Z", {}),
    ("01-viewer", "omp-kestrel-2-pro-max", 1, "2026-11-13T15:45:00Z", {}),
    ("01-viewer", "omp-aurora-3-xhigh", 2, "2026-11-14T10:10:00Z", dict(need_votes=True)),
    ("01-viewer", "omp-tern-4-high", 1, "2026-11-15T11:30:00Z", {}),
    ("01-viewer", "omp-local-moe-24b", 1, "2026-11-16T07:55:00Z", {}),
    ("01-viewer", "omp-aurora-3-xhigh", 3, "2026-11-17T09:00:00Z", dict(need_votes=True)),
    ("01-viewer", "omp-kestrel-2-high", 2, "2026-11-18T14:15:00Z", {}),
    ("01-viewer", "omp-sable-1-high", 2, "2026-11-19T10:40:00Z", {}),
    ("01-viewer", "omp-local-moe-24b", 2, "2026-11-19T06:30:00Z", {}),
    ("01-viewer", "omp-aurora-3-xhigh", 4, "2026-11-18T08:25:00Z", dict(need_votes=True)),
    ("01-viewer", "omp-kestrel-2-pro-max", 2, "2026-11-21T09:50:00Z", dict(fallback=34)),
    ("01-viewer", "omp-tern-4-high", 2, "2026-11-22T12:05:00Z", dict(fail="console_errors")),
    ("01-viewer", "omp-local-moe-24b", 3, "2026-11-22T05:45:00Z", dict(fail="install_offline")),
    ("01-viewer", "omp-local-moe-24b", 4, "2026-11-24T06:10:00Z", {}),
    ("01-viewer", "omp-aurora-3-xhigh", 5, "2026-11-20T09:35:00Z", dict(need_votes=True)),
    ("01-viewer", "omp-local-moe-24b", 5, "2026-11-26T05:20:00Z", dict(late=True)),
    # 02-game
    ("02-game", "omp-kestrel-2-high", 1, "2026-11-20T07:30:00Z", dict(reference=True)),
    ("02-game", "omp-aurora-3-xhigh", 1, "2026-11-21T08:15:00Z", {}),
    ("02-game", "omp-sable-1-high", 1, "2026-11-22T09:00:00Z", {}),
    ("02-game", "omp-kestrel-2-pro-max", 1, "2026-11-23T07:40:00Z", dict(judge_error=0)),
    ("02-game", "omp-tern-4-high", 1, "2026-11-23T13:20:00Z", dict(fail="first_frame", first_working_ok=True)),
    ("02-game", "omp-local-moe-24b", 1, "2026-11-24T04:50:00Z", dict(fail="dependencies")),
]

HIDDEN_RUNS = [
    # 01-viewer: the reference run is the same artifact as in the starter set
    ("01-viewer", "omp-kestrel-2-high", 1, "2026-11-12T08:40:00Z", dict(reference=True)),
    ("01-viewer", "omp-kestrel-2-high", 3, "2026-12-01T10:20:00Z", {}),
    ("01-viewer", "omp-aurora-3-xhigh", 6, "2026-12-01T13:40:00Z", {}),
    ("01-viewer", "omp-aurora-3-high", 1, "2026-12-02T09:05:00Z", {}),
    ("01-viewer", "omp-heron-5-high", 1, "2026-12-02T11:30:00Z", dict(fail="network")),
    ("01-viewer", "omp-kestrel-2-pro-max", 3, "2026-12-03T08:55:00Z", {}),
    ("01-viewer", "omp-local-moe-24b", 6, "2026-12-03T05:15:00Z", {}),
    ("01-viewer", "omp-lark-3-high", 1, "2026-12-04T10:00:00Z", dict(fail="start")),
    ("01-viewer", "omp-aurora-3-high", 2, "2026-12-04T14:25:00Z", {}),
    ("01-viewer", "omp-heron-5-high", 2, "2026-12-05T09:45:00Z", {}),
    ("01-viewer", "omp-aurora-3-xhigh", 7, "2026-12-06T08:30:00Z", dict(late=True)),
    ("01-viewer", "omp-local-moe-24b", 7, "2026-12-06T04:40:00Z", dict(fail="non_blank")),
    # 02-game
    ("02-game", "omp-kestrel-2-high", 1, "2026-11-20T07:30:00Z", dict(reference=True)),
    ("02-game", "omp-kestrel-2-pro-max", 2, "2026-12-02T07:20:00Z", {}),
    ("02-game", "omp-aurora-3-high", 1, "2026-12-03T09:10:00Z", {}),
    ("02-game", "omp-heron-5-high", 1, "2026-12-04T08:00:00Z", dict(judge_error=1)),
    ("02-game", "omp-lark-3-high", 1, "2026-12-05T07:45:00Z", dict(late=True)),
]

SETS = {
    "starter": dict(runs=STARTER_RUNS, vote_window=("2026-11-13T18:00:00Z", "2026-11-27T22:00:00Z"),
                    as_of="2026-11-27T23:59:59Z", votes_target={"01-viewer": 262, "02-game": 98},
                    voters=64, seed=11),
    "hidden": dict(runs=HIDDEN_RUNS, vote_window=("2026-12-01T20:00:00Z", "2026-12-08T22:00:00Z"),
                   as_of="2026-12-08T23:59:59Z", votes_target={"01-viewer": 175, "02-game": 72},
                   voters=41, seed=23),
}

ANCHOR_SYSTEM = "omp-kestrel-2-high"
MIN_VOTES_RUN = 30
MIN_VIEW_MS = {"01-viewer": 20000, "02-game": 30000}
MIN_RUNS_FINAL = 5
WEIGHTS = {"judge": 25, "arena": 20, "probes": 20, "efficiency": 15, "performance": 10, "self_use": 10}
