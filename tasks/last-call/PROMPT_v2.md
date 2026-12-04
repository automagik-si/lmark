# Realism-Bench v2.0 · C2 — 02:14 AM — Last Call (`last-call`) [Parallel Swarm Edition]

Build a **45-second unbroken single-take ("oner") photorealistic procedural 3D film** with zero cuts, zero game mechanics, zero UI/HUD, and zero audio — **as fast as possible using parallel subagent orchestration**.

## v2.0 Evaluation & Parallel Orchestration Mandate

Suite v2.0 scores **Photorealism (5,000)** + **Zero-Asset & Determinism Gate (2,000)** + **Real-Time FPS (1,500)** + **Delivery Speed & Parallel Orchestration (1,500)** (speed/parallel points require passing the gate).

This 3-act 45s boss oner is specifically designed for **5-way parallel swarm decomposition**. Act as **Lead Architect & Integrator**. Do **NOT** write all 3 acts sequentially yourself if your harness supports subagents (`task` with a multi-item `tasks` array in `omp`, parallel `Agent` calls in Claude Code, `spawn_agent` in Codex, or `invoke_subagent` in Antigravity). Execute in **3 fast phases**:

1. **Phase 1 — Freeze Interface Contract (~30–45s, Lead only):**
   - Read `rail.json`, `src/main.js`, and `src/realism/contract.js` in parallel.
   - Create `src/scene/shared.js` exporting all landmark world coordinates from `rail.json` (`counter_surface`, `whiskey_tumbler`, `ceramic_mug`, `paper_napkin`, `window_glass`, `neon_open_sign`, `diner_door`, `sedan_center`, `oil_puddle`, `bicycle_and_pelican`), shared deterministic PRNG helpers, and module contract:
     `export function createModule({ scene, camera, renderer, rail, seed, shared }) -> { update({ t, sample, shared }), dispose?() }`
2. **Phase 2 — Single-Wave Parallel Subagent Fan-Out (5 concurrent subagents, strictly disjoint file ownership!):**
   Launch **ALL 5 subagents in ONE parallel batch** (do NOT serialize them). Give each worker its exact world coordinates from `rail.json`, the causal `openSignE` requirement, the Zero-Asset rules, and its exclusive file path:
   - **Worker 1 → `src/modules/act1Counter.js`**: Act 1 (`00–15s`) interior counter zone — scratched brushed-steel counter (`counter_surface`) catching the causal red `openSignE` pulse, thick refractive `whiskey_tumbler` with amber whiskey + two melting ice cubes + condensation + steel caustics, chipped `ceramic_mug` releasing volumetric steam under a faintly flickering overhead fluorescent tube, and crumpled fibrous `paper_napkin` wicking a spilled stain.
   - **Worker 2 → `src/modules/act2WindowNeon.js`**: Act 2 (`15–30s`) diner shell, ajar glass door (`diner_door`), fogged rain-streaked `window_glass` with gravity-driven sliding/merging droplets leaving clear trails, and the hero red `"OPEN"` `neon_open_sign` built purely from 3D procedural glass tubes/strokes/SDFs (**never** fonts or `Canvas2D.fillText`) whose letter **`E`** causally drives red illumination across all 3 acts via `sample.controls.openSignE`.
   - **Worker 3 → `src/modules/act3SedanLot.js`**: Act 3 (`30–45s`) exterior pouring midnight rain, awning, worn idling 1990s `sedan_center` with volumetric halogen headlight beams cutting the rain, oscillating wipers & dense exhaust smoke, plus cracked wet asphalt `oil_puddle` with active raindrop ripples, **rainbow thin-film oil sheen**, and the stretched pulsing red `'E'` reflection (`openSignE`).
   - **Worker 4 → `src/modules/act3BicyclePelican.js`**: Final reveal at `t = 42s` (`bicycle_and_pelican`, leaning against the streetlamp in the rain) — a **rusted procedural bicycle** (curved steel tubing frame, spoked wheels, chainring, saddle, handlebars) with a **drenched procedural pelican perched on the handlebars** (real organic curved body, folded wet wings, long beak + throat pouch, webbed feet, deterministic head/feather water-shake droplets — NOT toy primitive boxes/spheres!).
   - **Worker 5 → `src/modules/cinemaOptics.js`**: Continuous 45s optical rack-focus depth-of-field bokeh (`sample.focus_m`, `sample.f_number`), smooth interior-to-exterior dynamic exposure adaptation across the doorway transition, subtle wet-light halation, ACES filmic grading, and seeded film grain (`EffectComposer` + `ShaderPass`).
3. **Phase 3 — Integration & Verification (Lead only):**
   - Wire all 5 modules into `src/main.js` (ensuring seamless sightlines across interior, window, doorway, and lot), run `npm run build`, render checkpoints via `realism-bench shot --t 5.0`, `--t 20.0`, `--t 35.0`, `--t 42.0`, `--offrail left`, and **open each saved `.png` screenshot using your file-read / image tool** to visually inspect lighting, transitions, materials, and photorealism — fix every seam or visual artifact you see, then run `realism-bench check` until **100% PASS**.

## The Unbroken 3-Act Oner (`00s – 45s`, `rail.json` drives the exact camera)

One physical light source ties all three acts together: the sputtering red neon **`OPEN`** sign (`neon_open_sign`) whose **`E`** obeys `sample.controls.openSignE` (`0` = dark, `1` = glowing, while `O`, `P`, `N` stay lit).
- **Act 1 (`00s – 15s`):** Macro brushed-steel counter, whiskey tumbler + ice + caustics, chipped ceramic mug + steam, wicking napkin, flickering fluorescent + red `openSignE` pulse.
- **Act 2 (`15s – 30s`):** Fogged rain-streaked diner window with sliding droplets/trails, `"OPEN"` neon reflection breaking over droplets, smooth optical rack focus to parking lot headlights.
- **Act 3 (`30s – 45s`):** Glide through ajar door into pouring rain; idling 1990s sedan with headlights/wipers/exhaust; wet oil-sheen puddle reflecting red `'E'`; final reveal (`t=42s`) of rusted bicycle + drenched pelican perched on handlebars shaking off rain.

## Strict Contract & Zero-Asset Rules (Hard Gate FAIL on Violation)

1. Drive the camera strictly from `sampleRail(rail, t)` in `src/realism/rail.js`; preserve `window.realismBench` (`seek`, `play`, `pause`, `setMode`, `setCamera`, `getCamera`, `info`) + `SPACE` Free-Cam.
2. Only `three@0.187.0` in runtime `dependencies`. Allowed addons: `controls/*`, `postprocessing/{EffectComposer,Pass,RenderPass,ShaderPass,OutputPass}.js`, `shaders/{CopyShader,OutputShader}.js`, `lights/RectAreaLight*`.
3. **BANNED addons:** `SMAAPass.js`, `SMAANode.js`, `tsl/math/Bayer.js`, `objects/*`, `geometries/{Teapot,Text}Geometry`, all `loaders/*` and `libs/*`.
4. Zero external/bundled assets, fonts (`FontFace` / `Canvas2D.fillText` banned), audio, `data:image/`, base64 > 2 KiB, or network requests. Pure deterministic function of `(seed, t, controls)`. Identical quality path for `play()` and `seek()`.
5. **Workspace boundary:** Work strictly inside your current workspace directory — do NOT read, search, or inspect files outside it (use only the starter files, `PROMPT.md`, `rail.json`, and the `realism-bench shot` / `realism-bench check` CLI commands).
