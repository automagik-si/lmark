# Realism-Bench v2.0 · R3 — Rainy Midnight Lot (`r-wet-lot`) [Parallel Swarm Edition]

Build a **10-second photorealistic procedural 3D night-rain shot** indistinguishable from real camera footage — **as fast as possible using parallel subagent orchestration**. Pure watchable cinema: no game mechanics, no UI, no HUD, no audio.

## v2.0 Evaluation & Parallel Orchestration Mandate

Suite v2.0 scores **Photorealism (5,000)** + **Zero-Asset & Determinism Gate (2,000)** + **Real-Time FPS (1,500)** + **Delivery Speed & Parallel Orchestration (1,500)** (speed/parallel points require passing the gate).

Act as **Lead Architect & Integrator**. Do **NOT** build every module sequentially if your harness supports subagents (`task` with a multi-item `tasks` array in `omp`, parallel `Agent` calls in Claude Code, `spawn_agent` in Codex, or `invoke_subagent` in Antigravity). Execute in **3 fast phases**:

1. **Phase 1 — Freeze Interface Contract (~30s, Lead only):**
   - Read `rail.json`, `src/main.js`, and `src/realism/contract.js` in parallel.
   - Create `src/scene/shared.js` exporting exact landmark coordinates from `rail.json` (`sedan_center`, `asphalt_puddle`, `streetlamp`), deterministic PRNG helpers, and module contract:
     `export function createModule({ scene, camera, renderer, rail, seed, shared }) -> { update({ t, sample, shared }), dispose?() }`
2. **Phase 2 — Single-Wave Parallel Subagent Fan-Out (4 concurrent subagents, strictly disjoint file ownership!):**
   Launch **ALL 4 subagents in ONE parallel batch** (do NOT serialize them). Give each worker exact coordinates, Zero-Asset rules, and its exclusive file path:
   - **Worker 1 → `src/modules/sedan.js`**: Procedural worn 1990s sedan (`sedan_center`) with authentic proportions, recessed wheel wells, panel gaps, wet clearcoat reflections, warm halogen headlights, oscillating windshield wipers sweeping water, red taillights, and a dense damp exhaust plume drifting from the tailpipe.
   - **Worker 2 → `src/modules/wetAsphaltPuddle.js`**: Cracked wet asphalt aggregate ground with realistic height-masked puddles (`asphalt_puddle`), active expanding raindrop impact ripples, **iridescent rainbow thin-film oil sheen**, and a stretched reflection of the diner's pulsing red `"OPEN"` neon sign causally wired to `sample.controls.openSignE` (`0..1`).
   - **Worker 3 → `src/modules/rainAndLights.js`**: Warm sodium streetlamp (`streetlamp`), diner exterior neon/window glow, volumetric headlight and streetlamp scattering cones cutting through steady pouring midnight rain streaks and wet ground splash mist.
   - **Worker 4 → `src/modules/nightOptics.js`**: Filmic night exposure, subtle wet-specular halation/bloom, optical depth-of-field (`sample.focus_m`, `sample.f_number`), and deterministic high-ISO shadow grain (`EffectComposer` + `ShaderPass`).
3. **Phase 3 — Integration & Verification (Lead only):**
   - Wire all 4 modules into `src/main.js`, run `npm run build`, render checkpoints via `realism-bench shot --t 2.0`, `--t 5.0`, `--t 8.0`, `--offrail high`, and **open each saved `.png` screenshot using your file-read / image tool** to visually inspect lighting, reflections, geometry, materials, and photorealism — fix every visual artifact you see, then run `realism-bench check` until **100% PASS**.

## The Shot (`00s – 10s`, locked-off exterior)

Outside a roadside diner at 02:14 AM in steady pouring rain:
- **Idling 1990s sedan (`sedan_center`):** Worn procedural body, panel gaps, wet clearcoat, volumetric halogen headlights, oscillating wipers, damp exhaust plume.
- **Cracked wet asphalt & oil-sheen puddle (`asphalt_puddle`):** Water pooled in depressions/cracks, active raindrop ripples, iridescent thin-film oil sheen, and causal stretched red `'E'` reflection obeying `sample.controls.openSignE ∈ {0, 1}`.
- **Atmosphere & lighting:** Warm sodium streetlamp (`streetlamp`), wet aggregate speculars, filmic night exposure, deterministic shadow grain.

## Strict Contract & Zero-Asset Rules (Hard Gate FAIL on Violation)

1. Drive the camera strictly from `sampleRail(rail, t)` in `src/realism/rail.js`; preserve `window.realismBench` (`seek`, `play`, `pause`, `setMode`, `setCamera`, `getCamera`, `info`) + `SPACE` Free-Cam.
2. Only `three@0.187.0` in runtime `dependencies`. Allowed addons: `controls/*`, `postprocessing/{EffectComposer,Pass,RenderPass,ShaderPass,OutputPass}.js`, `shaders/{CopyShader,OutputShader}.js`, `lights/RectAreaLight*`.
3. **BANNED addons:** `SMAAPass.js`, `SMAANode.js`, `tsl/math/Bayer.js`, `objects/{Sky,Water,Lensflare}*`, `geometries/{Teapot,Text}Geometry`, all `loaders/*` and `libs/*`.
4. Zero external/bundled assets, fonts (`FontFace` / `Canvas2D.fillText` banned), audio, `data:image/`, base64 > 2 KiB, or network requests. Pure deterministic function of `(seed, t, controls)`. Identical quality path for `play()` and `seek()`.
5. **Workspace boundary:** Work strictly inside your current workspace directory — do NOT read, search, or inspect files outside it (use only the starter files, `PROMPT.md`, `rail.json`, and the `realism-bench shot` / `realism-bench check` CLI commands).
