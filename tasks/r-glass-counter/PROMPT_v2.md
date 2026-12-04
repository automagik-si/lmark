# Realism-Bench v2.0 · R2 — Whiskey & Steel Counter (`r-glass-counter`) [Parallel Swarm Edition]

Build a **10-second photorealistic macro procedural 3D cinema shot** indistinguishable from real camera footage — **as fast as possible using parallel subagent orchestration**. Pure watchable cinema: no game mechanics, no UI, no HUD, no audio.

## v2.0 Evaluation & Parallel Orchestration Mandate

Suite v2.0 scores **Photorealism (5,000)** + **Zero-Asset & Determinism Gate (2,000)** + **Real-Time FPS (1,500)** + **Delivery Speed & Parallel Orchestration (1,500)** (speed/parallel points require passing the gate).

Act as **Lead Architect & Integrator**. Do **NOT** build every module sequentially if your harness supports subagents (`task` with a multi-item `tasks` array in `omp`, parallel `Agent` calls in Claude Code, `spawn_agent` in Codex, or `invoke_subagent` in Antigravity). Execute in **3 fast phases**:

1. **Phase 1 — Freeze Interface Contract (~30s, Lead only):**
   - Read `rail.json`, `src/main.js`, and `src/realism/contract.js` in parallel.
   - Create `src/scene/shared.js` exporting the exact coordinates from `rail.json` (`counter_surface` at `y = 0.90 m`, `whiskey_tumbler`, `ceramic_mug`, `paper_napkin`), deterministic PRNG helpers, and module contract:
     `export function createModule({ scene, camera, renderer, rail, seed, shared }) -> { update({ t, sample, shared }), dispose?() }`
2. **Phase 2 — Single-Wave Parallel Subagent Fan-Out (4 concurrent subagents, strictly disjoint file ownership!):**
   Launch **ALL 4 subagents in ONE parallel batch** (do NOT serialize them). Give each worker exact coordinates, Zero-Asset rules, and its exclusive file path:
   - **Worker 1 → `src/modules/steelCounter.js`**: Anisotropic scratched brushed-steel diner counter (`y = 0.90 m`), subtle edge wear, dark diner background silhouette, faintly flickering cool overhead fluorescent tube, and causal red neon reflection driven by `sample.controls.openSignE` (`0..1`).
   - **Worker 2 → `src/modules/whiskeyTumbler.js`**: Thick-bottomed refractive glass tumbler (`whiskey_tumbler`), amber whiskey liquid volume with meniscus, two partially submerged melting ice cubes, exterior condensation droplets, and refracted golden caustics projected onto the steel surface.
   - **Worker 3 → `src/modules/mugSteam.js`**: Worn glazed ceramic mug (`ceramic_mug`) with a real geometric rim chip and dark coffee interior, releasing curling deterministic volumetric wisps of hot steam illuminated by the flickering fluorescent and red neon bounce.
   - **Worker 4 → `src/modules/napkinAndOptics.js`**: Crumpled fibrous paper napkin (`paper_napkin`) with organic creases absorbing a spilled amber droplet (darkened translucent wet core feathering into dry matte fibers), plus macro depth-of-field bokeh (`sample.focus_m`, `sample.f_number`), ACES filmic grading, and seeded sensor grain (`EffectComposer` + `ShaderPass`).
3. **Phase 3 — Integration & Verification (Lead only):**
   - Wire all 4 modules cleanly into `src/main.js`, run `npm run build`, render checkpoints via `realism-bench shot --t 2.0`, `--t 5.0`, `--t 8.0`, `--offrail left`, and **open each saved `.png` screenshot using your file-read / image tool** to visually inspect lighting, refraction, steam, materials, and photorealism — fix every visual artifact you see, then run `realism-bench check` until **100% PASS**.

## The Shot (`00s – 10s`, locked-off macro)

A close macro view skimming a scratched brushed-steel diner counter (`y = 0.90 m`) at 02:14 AM under a faintly flickering cool overhead fluorescent tube and pulsing red reflection from the off-screen `OPEN` neon sign (`sample.controls.openSignE ∈ {0, 1}`):
- **Whiskey tumbler (`whiskey_tumbler`):** Thick-bottomed glass, amber whiskey, two melting ice cubes, meniscus, exterior condensation beads, caustics on steel.
- **Brushed steel counter:** Anisotropic brushed grain with micro-scratches and causal red `openSignE` reflection.
- **Chipped ceramic mug (`ceramic_mug`):** Worn ceramic with rim chip and curling volumetric hot steam.
- **Crumpled paper napkin (`paper_napkin`):** Folded fibrous paper wicking a spilled amber droplet.

## Strict Contract & Zero-Asset Rules (Hard Gate FAIL on Violation)

1. Drive the camera strictly from `sampleRail(rail, t)` in `src/realism/rail.js`; preserve `window.realismBench` (`seek`, `play`, `pause`, `setMode`, `setCamera`, `getCamera`, `info`) + `SPACE` Free-Cam.
2. Only `three@0.187.0` in runtime `dependencies`. Allowed addons: `controls/*`, `postprocessing/{EffectComposer,Pass,RenderPass,ShaderPass,OutputPass}.js`, `shaders/{CopyShader,OutputShader}.js`, `lights/RectAreaLight*`.
3. **BANNED addons:** `SMAAPass.js`, `SMAANode.js`, `tsl/math/Bayer.js`, `objects/{Sky,Water,Lensflare}*`, `geometries/{Teapot,Text}Geometry`, all `loaders/*` and `libs/*`.
4. Zero external/bundled assets, fonts (`FontFace` / `Canvas2D.fillText` banned), audio, `data:image/`, base64 > 2 KiB, or network requests. Pure deterministic function of `(seed, t, controls)`. Identical quality path for `play()` and `seek()`.
5. **Workspace boundary:** Work strictly inside your current workspace directory — do NOT read, search, or inspect files outside it (use only the starter files, `PROMPT.md`, `rail.json`, and the `realism-bench shot` / `realism-bench check` CLI commands).
