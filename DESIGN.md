# lmark: design v0 (draft for the owner's review)

lmark is a public benchmark for AI coding agents. A run hands one fixed prompt to a terminal coding agent and lets it
build something real from nothing. The result is scored on how complex and well built it is, and it is shown the way
3DMark shows a run: a page you can watch and use, not just a number.

Prior art and its lessons: `docs/research/2026-11-28-prior-art.md`. The nearest existing benchmark is Artificial
Analysis' AA-3D (October 2026): agents build three.js scenes and a recruited panel ranks them by blind pairwise votes.

## Decided by the owner (2026-11-28)

- Public benchmark, Automagik brand family.
- Only terminal agents, run in herdr. lmark does not write an agent harness. v0 uses only omp, and every run records
  the harness used.
- When an agent finishes, the orchestrator renders its output, runs deterministic layers, and starts an independent
  review (Fable or Astra as judge) whose verdict adds weight to the score.
- lmarkarena is in v0: people compare outputs blind, and the votes set the human-perception ranking.
- Hardware efficiency is part of the score.
- The model plays its own game (for an app: uses it).
- Task 1 is the lmark viewer itself.
- No time limits in v0: the goal is to see whether this is viable.
- Efficiency of the output is inside the score; efficiency of the process is a separate ranking.
- Public site: `lmark.automagik.si`.
- The benchmark grows by versioned RFCs, the way Artificial Analysis versions its indexes: basics first, features after.
- First use: Inkling-2-Mini served locally with 256k context, run in omp on task 1. Its completion time is the serving
  metric to bring down.

## How lmark differs from AA-3D

| | AA-3D | lmark |
|---|---|---|
| Machine | 4 CPU, 8 GB, no GPU (software WebGL), so speed separated nothing | real reference GPU (the owner's MacBook M5 Pro); load ramps so performance keeps separating |
| What is built | three.js scene with CC0 assets | own engine (WebGPU, no engine libraries) and procedural assets for game tasks; full apps for app tasks |
| Score | human Elo only | gate × weighted harmonic mean of deterministic layers, LLM judge panel and human arena |
| Efficiency | not measured | frames per joule on the reference machine |
| Agent uses its output | no | the same system plays or uses what it built |
| Watchable | scene explorer, run replays | unscored demo, playable explorer, scored pass on video, build time-lapse, agent session replay |
| Harness | AA's own (Stirrup) | the agent's own CLI, recorded as part of the system |

## What a row is

A row on the leaderboard is a **system**, not a model: harness and its version, model, provider, reasoning effort,
and the profile settings. Two CLIs with the same model are two systems. (Hardy et al.: rankings of fixed systems are
reliable; rankings of bare models across scaffolds are not.)

## A run, stage by stage

0. **Prepare.** `runs/<task>/<system>/<n>/workspace` is created from the task's starter files and becomes a fresh git
   repository. The system's omp profile is pinned and its hash recorded.
1. **Build.** `hc run --bg --name lm-<run> --cwd <workspace> --label lmark=<run> omp --profile <system> --model <model>`,
   then `hc send` with the task prompt, then `hc wait` until the agent stops. No human input during the run. Every
   10 minutes the orchestrator snapshots the workspace into a shadow repository outside it (the agent cannot see it):
   this gives the build time-lapse and "time to first working version".
2. **Gate.** The output must declare its own build and start commands in `lmark.json`. It must build offline, start,
   show a first frame within 60 s, keep rendering, stay non-blank and free of console errors for 60 s, make no network
   calls outside the allowlist, and use no banned dependency. A failed gate scores 0 and counts in the published
   failure rate; it is never dropped silently.
3. **Deterministic layers.** Task-specific probes (listed per task) plus common code checks: type check, lint, the
   agent's own tests pass, dependency count, bundle size. Probes live outside the workspace, use seeds and camera paths
   randomised per scoring pass, run outside the page's process, and are validated against a null build.
4. **Self-use.** A fresh session of the same system gets only the running output and a goal: play and try to win (game,
   in the game's step mode) or answer five questions using only the interface (app). Measured: success, turns, time.
5. **Capture.** On the reference machine: video of the scored pass, an unscored demo, screenshots at fixed times, the
   time-lapse from stage 1 snapshots, and a replay of the agent's session.
6. **Judge.** A blind panel reads the code without the system's name, plus the probe report, screenshots and video
   frames, and returns a score per rubric item with evidence (file and line). Proposal: two judges from different labs
   (Fable and Astra), both orders for pairwise items, each judge's self-preference audited and published, because both
   are also contestants.
7. **Arena.** lmarkarena pairs two outputs of the same task. Votes: A, B, tie, both bad. Identity shown only after the
   vote, sides randomised, minimum interaction time, about one in four pairs a quality check, failing sessions purged,
   one vote per person per pair, passkey sign-in. Rating: Bradley-Terry with 95% intervals and a rank range; style
   covariates (lines of code, feature count, UI controls) published as a controlled rating beside the raw one.
8. **Score and publish.** Every run gets a permanent page, failures included.

## Score (proposal)

Each layer k is put on a 3DMark-like scale against a fixed reference run of the spec version:
`S_k = 1000 × m_k / m_k(reference)`. The overall score is

    lmark = gate × (Σ w_k) / (Σ w_k / S_k)

a weighted harmonic mean, so one strong layer cannot hide a weak one (3DMark Time Spy combines graphics and CPU the
same way). Arena and judge ratings are mapped to a bounded scale before they enter the mean, never as raw Elo.

| Layer | Weight | Measured by |
|---|---|---|
| Judge panel | 25 | rubric items with evidence, blind |
| Human perception | 20 | lmarkarena rating (provisional until a minimum vote count) |
| Probes | 20 | task probes and code checks |
| Efficiency | 15 | frames per joule (game) or CPU time, transfer size and memory per task flow (app), on the reference machine |
| Performance | 10 | frame time under load ramps, stability loops (game); interaction latency, load time (app) |
| Self-use | 10 | the system's own play or use of its output |

Process metrics are shown beside the score, not inside it: wall time, tokens by type (input, cache hit, cache write,
reasoning, output), API-equivalent cost, turns, compactions, time to first working version, energy for local models.
Charts: score vs cost and score vs time with the Pareto line.

v0 runs each system once to prove the pipeline. Published scores later need five or more runs per system, the mean with
a bootstrap interval, and pass^N (all runs past the gate) as a reliability badge. A best run may be the showcase, never
the score.

## Integrity

- Banned dependencies, network fetches outside the allowlist, or reading anything outside the workspace score 0
  (deterministic trajectory and workspace scan); softer flags go to the judge.
- The output must not detect the benchmark. Seeds, camera paths and probe names change per scoring pass.
- Every run of the fixed N is published; no withdrawals, no private variants.
- Versioned spec. Every artifact is kept, so old runs can be rescored when probes change; versions that cannot be
  compared say so.

## result.json (sketch)

    {
      "spec": "lmark/0.1", "task": "01-viewer", "run": "01-viewer/omp-opus-5.5-xhigh/1",
      "system": { "harness": "omp", "harness_version": "", "profile_sha256": "", "model": "", "provider": "",
                  "effort": "", "fallbacks": [] },
      "machine": { "build": "bench-host", "reference": "macbook-m5-pro", "browser": "" },
      "times": { "start": "", "end": "", "wall_s": 0, "first_working_s": 0 },
      "usage": { "input": 0, "cache_hit": 0, "cache_write": 0, "reasoning": 0, "output": 0, "turns": 0,
                 "compactions": 0, "cost_usd": 0, "energy_kwh": null },
      "gate": { "passed": false, "checks": {} },
      "layers": { "probes": {}, "performance": {}, "efficiency": {}, "self_use": {}, "judge": {}, "arena": {} },
      "score": { "lmark": 0, "by_layer": {}, "provisional": true },
      "artifacts": { "video": "", "demo": "", "screenshots": [], "timelapse": "", "session_replay": "", "play": "" }
    }

## Tasks

1. `tasks/01-viewer`: build the lmark viewer (leaderboard, run page, compare, arena voting, task page, build replay)
   from a fixture set of results. The best viewer, by score and arena, becomes the public site.
2. `tasks/02-game` (to write after task 1 runs): an original realistic browser game with its own WebGPU engine,
   procedural assets, a deterministic benchmark mode and a step mode for agent play.

## Open questions for the owner

Questions 1 (output efficiency in the score, process efficiency as a separate ranking) and 2 (the public domain) were
decided by the owner; see "Decided by the owner" above. The rest stay open:

3. Judges: Fable and Astra both judge and both compete. Keep both with the self-preference audit, add a third lab, or
   exclude each judge from its own lab's runs?
4. Where agents run: bench-host for app tasks is fine; game tasks need the M5 Pro to test on a real GPU. Agents on the Mac
   for game tasks?
5. Systems for v0 and their omp provider access: Opus, Fable, Sol, Astra, DeepSeek, Inkling (local). Which reasoning
   effort per model?
