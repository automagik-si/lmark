# lmark fixtures

> **Synthetic data.** Everything in this folder was invented for developing and testing the lmark viewer: the
> results, scores, votes, judge findings, session replays, videos and screenshots. The systems, models and providers
> (Aurora, Sable, Kestrel, Tern, Local-MoE, Heron, Lark and their labs) are fictional, and no number here describes a
> real product. Every JSON file says so with `"synthetic": true`. The shapes, rules and arithmetic are the real ones.

## Layout

```
schema.json                          JSON Schema (draft 2020-12) of a result, with the other files under $defs
methodology.md                       how the score works, for people who are not engineers
tasks/<task>/task.json               a task: prompt, scoring, gate checks, probes, judge rubric, self-use goal
arena/votes.json                     every arena vote and voting session, with the rules that decide what counts
results/<task>/<system>/<n>/
  result.json                        one run: system, machine, times, usage, gate, layers, score, output, media
  session.json                       the agent's session as a timeline (schema: #/$defs/sessionReplay)
  video.mp4                          the scored pass, condensed (H.264, 640x360); only for runs that passed the gate
  screenshots/tNNN.png               screenshots at fixed seconds of the scored pass (960x540)
  timelapse/sNN.png                  the output at workspace snapshot NN, taken every 10 minutes of the build (640x360)
```

`<task>/<system>/<n>` is also the run's permanent id (`result.json` → `run`). Every path inside a result is relative
to the folder of its `result.json`.

## Reading the data

- **Use the schema, not this sample.** The site will be rebuilt against a different result set with the same schema:
  other systems, other runs, other failures, other counts. Nothing about which systems or how many runs exist
  should be hard-coded.
- **One file per run; aggregates are yours to compute.** System means and intervals, task failure rates, the arena
  leaderboard by system, distributions and the Pareto frontier are not stored; `methodology.md` defines each of them
  exactly. Per-run numbers are stored and are consistent: `score.lmark` follows from `score.by_layer`, each layer
  score from its measure and the task's reference measures, costs from tokens and prices, totals from their parts.
- **Failed runs are results too.** `status` is `gate_failed`, `score.lmark` is 0, every layer is
  `{"status": "skipped"}`, `gate.reason` says why in plain words, and `artifacts.video` is null. They count in a
  system's mean and failure rate.
- **Provisional is a flag, not an absence.** `score.provisional` with `score.provisional_reasons` marks a run whose
  score can still move (too few arena votes, a judge that did not answer).
- **Two task kinds.** `01-viewer` is a website (`kind: app`), `02-game` a WebGPU game (`kind: game`). Their
  performance, efficiency and self-use layers have different shapes, told apart by `method`.
- **Arena votes name runs.** `a` and `b` are run ids of the same task. `outcome` is from A's point of view;
  `a_side` says where A was shown. The arena summary in each `result.json` is the fit of the counted votes at
  `as_of`; refit from `votes.json` with the rules in its `rules` block.
- **Process figures** (`times`, `usage`) sit beside the score, not inside it. `usage.energy_kwh` is null for API
  models; local models are costed by electricity (`usage.cost_basis`).
- **Media** are small stand-ins drawn by a script: the website runs show mock-ups of a results site in the style of
  the system that "built" it, the game runs a procedural sailing scene at dusk with a storm rolling in.
