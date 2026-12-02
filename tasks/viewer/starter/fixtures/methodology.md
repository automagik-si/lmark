# How lmark scores a run

> **These fixtures are synthetic.** Every result, vote, video and screenshot in this folder was invented to develop
> and test the lmark viewer. The systems, models and providers named here (Aurora, Sable, Kestrel, Tern, Local-MoE,
> Heron, Lark and their labs) are fictional. None of these numbers describe a real product. The method below is the
> real one.

## The short version

lmark gives an AI coding agent one task, such as "build this game" or "build this website", and lets it work alone
until it stops. Then lmark looks at what it built in six different ways, compares each one with a fixed reference
run, and combines the six into a single number. **1000 means "as good as the reference run".** Higher is better.
A run that does not work at all scores 0.

The number is not the whole story. Each run also has a video, screenshots, a time-lapse of the build, the judges'
notes, the votes, and the time and money the build took. The score tells you where to look; the run page shows you why.

## What is being ranked

A row on the leaderboard is a **system**: the agent program (the "harness", here `omp`) at a fixed version, the AI
model behind it, the company that serves the model, and how hard the model is asked to think (its "effort"). The same
model with a different harness or effort is a different system, because it behaves differently.

## Step 1: the gate

Before anything is scored, the output has to pass a gate. It must install and build without the internet, start, show
something within 60 seconds, keep running for a minute without errors, make no calls to outside servers, and not use
any banned ready-made engine. **If any check fails, the run scores 0.** Failed runs are never hidden: they are
published with the reason, and they count in the system's average and in its failure rate.

## Step 2: six layers

Each run that passes the gate is measured six ways. Each way is called a layer.

| Layer | Weight | In plain words |
|---|---|---|
| Judges | 25 | Two AI reviewers from different labs read the code and watch the output without knowing who made it. They score it against a checklist and point to the exact lines that earned or lost points. |
| Arena | 20 | People watch two outputs side by side, without knowing who made them, and pick the better one (or a tie, or "both bad"). |
| Probes | 20 | Automatic tests check that the output does what the task asked: the right numbers, working buttons, the requested features. |
| Efficiency | 15 | How little the output costs to run: processor time, data downloaded and memory for a website; frames drawn per unit of energy for a game. |
| Performance | 10 | How fast it feels: how quickly pages appear and respond for a website; how smoothly the game runs as the scene gets heavier. |
| Self-use | 10 | A fresh session of the same AI is given only the finished output and asked to use it: answer questions with the website, or play the game to the finish. |

Each layer is turned into a score where **the reference run gets exactly 1000**. Twice as good as the reference on a
layer is 2000; half as good is 500. No layer goes below 50, so one disaster does not make the whole score meaningless.

## Step 3: one number

The six layer scores are combined with their weights into one number, using a *harmonic* mean rather than an ordinary
average. The difference matters: a harmonic mean is pulled down hard by the weakest layer. A run cannot hide a broken
part behind a brilliant one.

An example. A run scores judges 1200, arena 1100, probes 1050, efficiency 900, performance 1300 and self-use 600. An
ordinary weighted average would give 1055. The lmark score is **1009**: the weak self-use layer costs more than the
strong ones earn. If the same run had a self-use score of 50 (the floor), its ordinary average would still be 1000, but
its lmark score would fall to **354**.

## How sure are we?

Every score comes with a range, shown as a bar or as "95%: low to high".

- **For one run**, the range shows how much the score would move if the judges disagreed as much as they did, and if
  the arena rating sat anywhere in its own range.
- **For a system**, the score is the average of all its runs (failed runs count as 0), and the range shows how much
  that average could change if the runs had come out differently. Few runs mean a wide range.

A score is marked **provisional** when it is not settled yet: the run has fewer than 30 counted arena votes, a judge
did not answer, or the system has fewer than five runs of the task. Provisional scores are shown faded and can still
change.

## The arena, in more detail

- Both outputs come from the same task. The sides are shuffled. Who made which is shown only after the vote.
- A vote counts only if the voter watched both outputs long enough (20 seconds for a website, 30 for a game).
- About one pair in four is a quality check with an obvious answer. A voting session that fails these checks, or that
  votes faster than a person can, is removed in full. A person can vote only once on each pair.
- All the counted votes go into one statistical model (Bradley-Terry) that gives each output a rating. The reference
  run is fixed at 1000. A rating says how likely people are to prefer this output over the reference: at 1100, about
  64% of the time. That probability, not the raw rating, is what enters the score.

## Shown beside the score, not inside it

Time, money and effort are shown next to the score and on the charts, but they do not change it: how long the build
took, when it first worked, tokens used by type, the cost at list prices (or the electricity, for a model run on our
own machine), the number of turns and how often the agent's working memory filled up and had to be summarised. The charts plot the
score against cost, time and tokens, and draw the **Pareto line**: the systems that nothing else beats on both score
and cost (or time, or tokens) at once.

## What stays fixed

The task, the reference run, the weights, the checks and the reference machine all belong to a spec version (here
`lmark/0.1`). Scores from different spec versions are not compared. Every run is kept with all its files, so old runs
can be scored again when the spec changes.

---

## Appendix: precise definitions

These are the exact rules the stored numbers follow. Rounding is always half up.

**Layer score.** For layer *k* with measure *m_k* (higher is better) and the task's reference measure *m_k(ref)*
(stored in `tasks/<task>/task.json` under `scoring.reference.measures`):
`S_k = max(50, 1000 × m_k / m_k(ref))`, rounded to one decimal.

**lmark score.** `lmark = gate × Σ w_k / Σ (w_k / S_k)` over the six layers, from the stored `S_k`, rounded to a
whole number. `gate` is 1 when every gate check passed, else 0. Weights: judge 25, arena 20, probes 20, efficiency 15,
performance 10, self-use 10.

**Measures.**

| Layer | Website task (01-viewer) | Game task (02-game) |
|---|---|---|
| Probes | Σ (weight × probe score) / Σ weight, probe scores from 0 to 1 | same |
| Performance | 1000 / √(LCP ms × INP p75 ms) | harmonic mean of the fps of the eight load levels × min(1, stability % / 97) |
| Efficiency | 1000 / ∛(CPU ms × transfer KB × peak heap MB) over the scripted flows | frames / energy in joules at a 60 fps cap |
| Self-use | questions answered correctly / questions | checkpoints reached / checkpoints possible, over three attempts |
| Judges | per judge: Σ (rubric weight × item score / 10) / Σ rubric weight; the measure is the mean over the judges that answered | same |
| Arena | p = 1 / (1 + 10^((1000 − rating) / 400)); the reference measure is 0.5 | same |

**Run interval.** The lmark score recomputed twice: once with the judge layer at the lowest single judge and the
arena layer at the low end of its 95% interval, once with the highest judge and the high end. Null for failed runs.

**Arena rating.** A Bradley-Terry model fitted by maximum likelihood over the counted votes of one task, on the Elo
scale (400 / ln 10 points per unit of log-odds), with the task's reference run fixed at 1000. A win is 1, a loss 0,
and a tie or "both bad" is half a win for each side. The 95% interval is rating ± 1.96 standard errors from the
sandwich (robust) covariance. A vote is counted when its session was not purged, it is not a repeat of the same voter
on the same pair, and both outputs were watched for at least the task's minimum time. System-level arena ratings use
the same fit over systems, with `omp-kestrel-2-high` fixed at 1000; a rank range is the set of ranks a system could
hold given which intervals overlap.

**System score per task.** The mean of the run scores, failed runs as 0. Its 95% interval is the percentile
bootstrap of that mean (2.5th and 97.5th percentiles over every possible resample). With one run, the run's own
interval is used. Layer scores of a system are means over its runs that passed the gate.

**Overall system score.** The mean of the system's per-task means, with a bootstrap interval resampled within each
task. A system that has not run every task has no overall score.

**Provisional.** A run is provisional when its arena layer has fewer than 30 counted votes or a judge returned an
error. A system's task score is provisional when it has fewer than five runs of the task or any run is provisional.

**Pareto frontier.** Among the points (x = cost, time or output tokens; y = score), a point is on the frontier when no
other point has lower or equal x and higher y. Sorted by x, a point joins the frontier when its score is higher than
every score before it.

**Cost.** For API models: Σ over models of tokens × list price per million tokens, by token type (input, cache hit,
cache write, reasoning, output). For a model run locally: the serving machine's measured energy in kWh × the
electricity price (0.20 USD per kWh).
