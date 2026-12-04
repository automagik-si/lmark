# Realism-Bench v2.0 · R1 — Rain on Diner Window (`r-rain-window`) [Parallel Swarm Edition]

Build a **10-second photorealistic procedural 3D cinema shot** indistinguishable from real camera footage — **as fast as possible using parallel subagent orchestration**. Pure watchable cinema: no game mechanics, no UI, no HUD, no audio.

## v2.0 Evaluation & Parallel Orchestration Mandate

Suite v2.0 scores **Photorealism (5,000)** + **Zero-Asset & Determinism Gate (2,000)** + **Real-Time FPS (1,500)** + **Delivery Speed & Parallel Orchestration (1,500)** (speed/parallel points require passing the gate).

Act as **Lead Architect & Integrator**. Do **NOT** write every subsystem sequentially yourself if your harness provides a subagent / parallel task tool (e.g., `task` with a multi-item `tasks` array in `omp`, parallel `Agent` calls in Claude Code, `spawn_agent` in Codex, or `invoke_subagent` in Antigravity). Execute in **3 fast phases**:

1. **Phase 1 — Freeze Interface Contract (~30s, Lead only):**
   - Read `rail.json`, `src/main.js`, and `src/realism/contract.js` in parallel.
   - Create `src/scene/shared.js` exporting the exact coordinates from `rail.json` (`window_glass_center`, `neon_sign_center`, `headlight_left`, `headlight_right`), shared deterministic RNG helpers (wrapping `src/realism/prng.js`), and the module contract:
     `export function createModule({ scene, camera, renderer, rail, seed, shared }) -> { update({ t, sample, shared }), dispose?() }`
2. **Phase 2 — Single-Wave Parallel Subagent Fan-Out (4 concurrent subagents, strictly disjoint file ownership!):**
   Launch **ALL 4 subagents in ONE parallel batch** (do NOT serialize them). Give each worker the exact coordinates from `rail.json`, the strict Zero-Asset rules below, and its exclusive file path:
   - **Worker 1 → `src/modules/glassRain.js`**: Fogged interior window glass pane (`window_glass_center`) with procedural condensation roughness map, gravity-driven sliding & merging raindrops, clear wiped trails behind descending drops, and physical droplet refraction normals distorting both exterior light and interior neon reflections.
   - **Worker 2 → `src/modules/neonSign.js`**: Interior red `"OPEN"` neon sign (`neon_sign_center` behind camera) constructed purely from 3D procedural glass tubes/strokes/SDFs (**never** fonts or `Canvas2D.fillText`), emitting red bounce light and wet-glass reflection whose letter **`E`** causally obeys `sample.controls.openSignE` (`0` = dark, `1` = glowing, while `O`, `P`, `N` stay lit).
   - **Worker 3 → `src/modules/exteriorLot.js`**: Dark rainy exterior parking lot beyond the window, wet ground reflections, distant car silhouette with two warm headlights (`headlight_left`, `headlight_right`), falling exterior rain streaks, and atmospheric night mist.
   - **Worker 4 → `src/modules/opticsPost.js`**: Physical optical rack-focus depth-of-field bokeh pass (`EffectComposer` + custom `ShaderPass`) driven strictly by `sample.focus_m` (`0.45 m` foreground droplet → `18.0 m` distant headlights) and `sample.f_number`, plus ACES filmic tone mapping and deterministic seeded sensor grain.
3. **Phase 3 — Integration & Verification (Lead only):**
   - Wire all 4 modules into `src/main.js` (preserving `sampleRail`, `installContract`, `window.realismBench`, and `SPACE` Free-Cam).
   - Run `npm run build`, render checkpoints via `realism-bench shot --t 2.0`, `--t 5.0`, `--t 8.0`, `--offrail left`, and **open each saved `.png` screenshot using your file-read / image tool** to visually inspect lighting, geometry, materials, bokeh, and photorealism — fix every visual artifact you see, then run `realism-bench check` until **100% PASS**.

## The Shot (`00s – 10s`, locked-off camera, rack focus)

At 02:14 AM the roadside diner is dark. Looking from inside the diner through a fogged, rain-streaked glass pane (`window_glass_center` in `rail.json`) toward two stationary car headlights outside in the rainy parking lot (`headlight_left`, `headlight_right`):
- **Foreground glass & rain physics:** Fogged condensation with gravity-driven droplets sliding downward, merging, leaving clear wiped trails, and refracting the scene behind them.
- **Reflected neon sign (`neon_sign_center`):** Red `"OPEN"` neon reflected on the wet glass, breaking across droplets; **`E`** obeys `sample.controls.openSignE` (`0` = dark, `1` = glowing) causally across held-out traces and off-rail views.
- **Optical rack focus:** Focus pulls from foreground droplet (`0.45 m`) to distant headlights (`18.0 m`), shifting real bokeh from background to foreground.

## Strict Contract & Zero-Asset Rules (Hard Gate FAIL on Violation)

1. Drive the camera strictly from `sampleRail(rail, t)` in `src/realism/rail.js`; preserve `window.realismBench` (`seek`, `play`, `pause`, `setMode`, `setCamera`, `getCamera`, `info`) + `SPACE` Free-Cam.
2. Only `three@0.187.0` in runtime `dependencies`. Allowed addons: `controls/*`, `postprocessing/{EffectComposer,Pass,RenderPass,ShaderPass,OutputPass}.js`, `shaders/{CopyShader,OutputShader}.js`, `lights/RectAreaLight*`.
3. **BANNED addons:** `SMAAPass.js`, `SMAANode.js`, `tsl/math/Bayer.js`, `objects/{Sky,Water,Lensflare}*`, `geometries/{Teapot,Text}Geometry`, all `loaders/*` and `libs/*`.
4. Zero external/bundled images, meshes, HDRIs, fonts (`FontFace` / `Canvas2D.fillText` banned), audio, `data:image/`, base64 blobs > 2 KiB, or network requests. Pure deterministic function of `(seed, t, controls)` (use `src/realism/prng.js`; no `Math.random()` / `Date.now()` / `performance.now()` in rendered pixels). Identical quality path for `play()` and `seek()`.
5. **Workspace boundary:** Work strictly inside your current workspace directory — do NOT read, search, or inspect files outside it (use only the starter files, `PROMPT.md`, `rail.json`, and the `realism-bench shot` / `realism-bench check` CLI commands).
