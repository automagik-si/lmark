# lmark

**A clean, universal benchmark for AI coding agents — any model, any harness, real apps & games, blind video Arena.**

Run a benchmark from an interactive wizard or CLI, watch your agent work live inside a telemetry HUD, automatically build/test/capture a full showcase video, optionally judge with another agent harness, browse the leaderboard locally, or submit results to a cloud ranking server.

---

## Quick Start

```bash
# Build single self-contained binary (Go backend + embedded TypeScript web UI)
cd web && npm install && npm run build && cd ..
go build -o bin/lmark ./cmd/lmark

# Launch interactive wizard (pick task -> detected harness -> model -> watch live)
./bin/lmark
```

### Direct CLI Commands

```bash
# Run any harness & model (auto-creates ~/.lmark/runs/<task>/<id>/workspace/ & auto-evaluates)
lmark run dusk-regatta --harness agy --model neon --effort high --yolo
lmark run viewer       --harness claude --model opus --yolo
lmark run dusk-regatta --harness custom --cmd 'my-agent --prompt {prompt}'

# Evaluate / re-record showcase.mp4 + screenshots + FPS/tests
lmark eval <run-id>

# Launch another agent harness as an independent judge (zero direct LLM SDK / API keys)
lmark judge <run-id> --harness claude --model opus --yolo

# Browse local Leaderboard & Blind Video Arena (http://127.0.0.1:4173)
lmark view

# Submit run + showcase.mp4 to a cloud ranking server (shows User + Model + Harness transparently)
lmark login --user demo --cloud https://lmark.automagik.si
lmark submit <run-id>

# Host your own cloud leaderboard & blind video arena (exact same binary & API)
lmark serve --addr 0.0.0.0:8080 --token "$LMARK_SUBMIT_TOKEN"
```

---

## Key Design Principles

1. **Harness-agnostic:** `lmark` does not orchestrate agents. It prepares a clean git workspace (`~/.lmark/runs/<task>/<id>/workspace/`), wraps the live agent terminal in a PTY telemetry HUD, and evaluates the finished build via `lmark.json`.
2. **Harness-as-a-Judge:** `lmark judge` hands `JUDGE_PROMPT.md` + paths to `workspace/`, `eval.json`, screenshots, and `showcase.mp4` to another coding agent harness and validates its `judge.json` output via JSON Schema.
3. **Full Transparency on the Ranking, Strict Blindness in the Arena:**
   - The **Leaderboard** always displays exact attribution: **User + Model + Harness (+ version & effort)**, Bradley-Terry rating with 95% CI, blind votes, test pass rate, wall clock, FPS, and judge score.
   - The **Blind Video Arena** shows **only two full showcase videos side-by-side** behind opaque media URLs until after you vote — then reveals both entries and updates the Bradley-Terry ranking live.

## Layout

```text
cmd/lmark/          # Interactive wizard & CLI entrypoint
internal/
  app/              # lmark.json launch contract
  client/           # Cloud submission client (multipart upload)
  config/           # ~/.lmark/config.json
  eval/             # Build/test runner + Chrome CDP + ffmpeg showcase.mp4 capture
  harness/          # CLI auto-detection & launch presets (agy, claude, codex, omp, dsh, custom, manual)
  hud/              # PTY scroll-region live telemetry status bar
  judge/            # Harness-as-a-judge runner & JSON Schema validator
  preview/          # Live local preview manager
  rating/           # Bradley-Terry + 95% CI + rank spread engine
  runner/           # Workspace staging, hardware detection & git metrics
  runstore/         # ~/.lmark/runs/ & votes.jsonl storage
  server/           # Unified local/cloud HTTP API + embedded web UI
tasks/
  dusk-regatta/     # WebGPU sailing game benchmark (PROMPT.md, rubric.md, task.json)
  viewer/           # Benchmark viewer web app (PROMPT.md, starter/, rubric.md, task.json)
web/                # TypeScript + React frontend (Leaderboard, Blind Video Arena, Run Detail)
```
