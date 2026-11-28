# Task 01: the lmark viewer

Status: draft prompt, waiting for the owner's review; RFC-0004 section 10 fixes applied 2026-11-28 for first light.
Starter files and the hidden rebuild set exist.

- `PROMPT.md` is delivered byte-identical as omp's first message; the runner checks its sha256 against the session log
  (RFC-0003). Nothing else from this folder is sent as text.
- `starter/` is copied into the agent's workspace. `hidden/` and `tools/` never are.

All fixture data is **synthetic**: invented for developing and testing the viewer, with fictional systems, models and
providers (Aurora, Sable, Kestrel, Tern, Local-MoE, Heron, Lark). Every JSON file carries `"synthetic": true`, and
`fixtures/README.md` and `fixtures/methodology.md` say so at the top. The harness is `omp` throughout (19.2.1 in the
starter set, 19.2.1 and 19.3.0 in the hidden set).

## starter/ (the agent sees this)

- `fixtures/schema.json`: JSON Schema draft 2020-12 for one `result.json`, documented field by field, with
  `$defs/sessionReplay`, `$defs/votesFile` and `$defs/taskFile` for the other files.
- `fixtures/tasks/01-viewer/task.json` and `fixtures/tasks/02-game/task.json`: prompt, scoring (weights, reference run
  and measures, notes), gate checks, probe list, judge rubric, self-use goal, capture plan. 02-game is an original
  WebGPU sailing game at dusk with a storm coming in (own engine, procedural assets, benchmark and step modes).
- `fixtures/results/<task>/<system>/<n>/`: 24 runs of six systems (1 to 5 runs per system and task), each with
  `result.json`, `session.json`, screenshots (960x540), time-lapse frames (640x360) and, for runs that passed the gate,
  `video.mp4` (H.264, 640x360, 10 s). Four failed gates with different reasons (offline install, console errors, first
  frame, banned dependency), provisional runs (few votes, a judge error), a run that switched to its fallback model,
  and a local model costed by electricity.
- `fixtures/arena/votes.json`: 439 pairwise votes in 100 sessions (363 counted; the rest purged sessions, repeats and
  short views), drawn from latent strengths so a Bradley-Terry fit gives a sensible order.
- `fixtures/methodology.md`: the score explained for non-engineers, with the exact definitions in an appendix.
- `fixtures/README.md`: the layout and how to read the data.
- `brand/`: a byte copy (`cp -a`) of the Automagik brand folder (`arca/docs/brand`). Never edit it here.

## hidden/ (for the rebuild check and the probes)

- `fixtures/`: a second result set with the same schema: 17 runs of seven systems, three of them new (Aurora 3 at
  high effort, Heron 5, Lark 3), two starter systems absent, three new failure reasons (server on the wrong port,
  blocked font request, page gone blank), 290 votes, 8 s videos and four screenshots per run.
- `reference/lmark_reference.py`: the reference implementation, standard library only: layer measures and scores,
  run score and interval, Bradley-Terry fit per run and per system with sandwich 95% intervals and rank ranges,
  system aggregates with exact bootstrap intervals, Pareto frontiers on cost, time and output tokens, failure rates.
  `--check` compares every stored number in a set with the recomputed one.
- `reference/starter.json` and `reference/hidden.json`: its outputs for both sets, which the probes compare the
  site against.

## tools/ (how it was made)

```
cd tools
python3 generate.py starter hidden     # results, sessions, tasks, votes; moves any old output to build/aside/
python3 make_media.py starter hidden   # screenshots, time-lapse frames and videos (numpy, Pillow, ffmpeg)
python3 validate.py                    # schema, cross-file links, media, sizes, brand copy, reference check
python3 ../hidden/reference/lmark_reference.py ../starter/fixtures --out ../hidden/reference/starter.json
python3 ../hidden/reference/lmark_reference.py ../hidden/fixtures --out ../hidden/reference/hidden.json
```

`lmk/config.py` holds the systems, their latent quality and the run list; `src/` holds the schema, methodology, fixtures
README and the 02-game prompt. Every stored score is computed by the reference implementation from the stored layer
data, so the two cannot disagree; `--check` and `validate.py` confirm it. Everything is seeded and repeatable.

## Still to make, and things to know

- The real hidden probes for this task (data shown matches data, Bradley-Terry and Pareto against `reference/*.json`,
  offline load, 1440 and 390 widths, keyboard path, contrast, transfer size, CPU time per flow, console errors), the
  five real self-use questions and the real judge rubric. The 01-viewer `task.json` in the starter set shows a probe
  list, rubric and self-use questions as sample data, so the agent can read them: the real ones should differ in
  wording and detail, and the real self-use questions must not be any of the fixture questions.
- `brand/tokens/tokens.css` loads DM Sans from `../../../apps/landing/assets/brand/`, a path outside the brand folder,
  so that font is missing in the workspace (Fredoka is present). The copy stays byte-identical; the agent has to fall
  back or say so.
- Every system uses the `omp` harness, so the harness filter only has one value; harness versions differ in the hidden
  set.
