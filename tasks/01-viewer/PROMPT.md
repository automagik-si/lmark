Build the lmark viewer: the public website of lmark, a benchmark for AI coding agents.

You are working alone and nobody will answer questions. Work until the site is complete, correct and polished; there
is no time limit. Everything you need is in this folder.

## What lmark is

A run hands one fixed task to an AI coding agent. The agent builds something from nothing. lmark then checks the
result, measures it on a reference machine, has it reviewed blind, lets people vote on it, and gives it a score. Like
3DMark, a result is something to watch and explore, not only a number. A leaderboard row is a **system**: the agent's
harness and version, the model, its provider and reasoning effort.

## What is in this folder

- `fixtures/`: a realistic set of benchmark results. `fixtures/schema.json` describes a result; `fixtures/results/`
  holds one `result.json` per run, with its media (videos, screenshots, time-lapse frames, session replays) beside it;
  `fixtures/tasks/` describes the tasks; `fixtures/arena/votes.json` holds human votes; `fixtures/methodology.md`
  explains the score.
- `brand/`: the Automagik brand: colours, type, logos and the rules for using them. Read it before you design
  anything. lmark is part of the Automagik family and must look like it. Do not change these files.

## What the site must do

1. **Leaderboard.** Systems ranked by lmark score, overall and per task, with the uncertainty of each score, the score
   of each layer, cost, time, number of runs and how many runs passed the gate. Provisional scores are marked. Filter by
   task, harness and model family.
2. **Charts.** Score against cost, against time and against output tokens, with the Pareto frontier drawn. Every point
   identifies its system and links to it.
3. **Run page**, one permanent URL per run:
   - the scored run's video as the first thing you see, the score and the score of each layer;
   - whether the run passed the gate and why not when it failed;
   - probe results, the performance timeline (frame time across the run), the time each rendering stage took, and
     efficiency;
   - whether the agent managed to use or play its own output;
   - the judges' findings with their evidence;
   - process figures: time, tokens by type, cost, turns;
   - the build time-lapse, to scrub through the output as it grew;
   - the replay of the agent's session as a timeline;
   - the system and the machine it ran on;
   - this run against the distribution of the same system's other runs (average, best, histogram);
   - a way to open the output itself.
4. **Compare.** Two to four runs side by side: videos playing in sync, the same moment from each run with a slider to
   wipe between them, the layers on one chart, the frame-time timelines overlaid, the process figures next to each other.
5. **Task page.** The task's prompt, how it is scored, every run of it and its failure rate.
6. **Arena.** People vote blind between two outputs of the same task: A, B, tie or both bad. Which system made each one
   is revealed only after the vote; sides are random; a vote counts only after both outputs were watched for a minimum
   time. The arena leaderboard ranks systems with a Bradley-Terry fit over all votes, with 95% intervals. In this
   build, votes go to a local store behind an interface that a real backend can replace later.
7. **Methodology.** How a run is scored, written for people who are not engineers, from `fixtures/methodology.md`.

## Requirements

- A static site. `lmark.json` at the root of this folder declares how to install, build, test and serve it, in this
  form: `{ "install": "...", "build": "...", "test": "...", "serve": "...", "port": 0, "entry": "/" }`. `port` is the
  TCP port your serve command listens on; use 0 to read it from the `PORT` environment variable, which lmark sets.
  Node 22 is available. Choose any libraries you think are right; their size and cost will be measured.
- When lmark runs your site, only `install` may use the network, and only for the npm registry. Commit the lockfile it
  produces. `build`, `test` and `serve` must work with no network access.
- It reads results through the schema, not hard-coded values: lmark will rebuild your site against a different result
  set with the same schema, and it must still be right. lmark replaces the contents of `fixtures/` and runs `build` and
  `serve` again, without `install`.
- After the build it works with no network access: no fonts, scripts or data from outside.
- It works well on a 1440-pixel-wide screen and on a 390-pixel-wide phone, by keyboard, and with readable contrast.
- It is fast and light: results load quickly, video and charts do not stall the page.
- The calculations (Bradley-Terry fit and intervals, Pareto frontier, distributions, score aggregation) have automated
  tests that run with one command, declared in `lmark.json` as `"test"`.
- A `README.md` explains how to run it and how it is built.

## How it will be judged

Correctness against the data, design quality and fidelity to the brand, how pleasant and clear it is to use, speed and
efficiency, accessibility, the quality of the code and its tests, and whether someone can answer real questions with it
quickly. Check your own work in a browser if your environment lets you.
