# Realism-Bench v2.0 · C1 — Dusk Regatta (`dusk-regatta`) [Parallel Swarm Edition]

Build a **16-second photorealistic procedural 3D cinema shot** indistinguishable from real chase-boat footage at sea — **as fast as possible using parallel subagent orchestration**. Pure watchable cinema: NOT a game — zero UI, zero HUD, zero buoys, zero score, zero audio.

## v2.0 Evaluation & Parallel Orchestration Mandate

Suite v2.0 scores **Photorealism (5,000)** + **Zero-Asset & Determinism Gate (2,000)** + **Real-Time FPS (1,500)** + **Delivery Speed & Parallel Orchestration (1,500)** (speed/parallel points require passing the gate).

Act as **Lead Architect & Integrator**. Do **NOT** build every module sequentially if your harness supports subagents (`task` with a multi-item `tasks` array in `omp`, parallel `Agent` calls in Claude Code, `spawn_agent` in Codex, or `invoke_subagent` in Antigravity). Execute in **3 fast phases**:

1. **Phase 1 — Freeze Interface Contract (~30s, Lead only):**
   - Read `rail.json`, `src/main.js`, and `src/realism/contract.js` in parallel.
   - Create `src/scene/shared.js` exporting exact coordinates from `rail.json` (`sloop_start`), the shared deterministic wave-height function `sampleOceanHeight(x, z, t, seed)` (so ocean surface, boat heave/pitch/heel, and wake stay 100% locked together!), weather timeline helpers (`0–5s` golden dusk, `5–11s` sun lost & gust front at `t=8s`, `11–16s` rain curtain & distant lightning), and module contract:
     `export function createModule({ scene, camera, renderer, rail, seed, shared }) -> { update({ t, sample, shared }), dispose?() }`
2. **Phase 2 — Single-Wave Parallel Subagent Fan-Out (4 concurrent subagents, strictly disjoint file ownership!):**
   Launch **ALL 4 subagents in ONE parallel batch** (do NOT serialize them). Give each worker `src/scene/shared.js` interface, Zero-Asset rules, and its exclusive file path:
   - **Worker 1 → `src/modules/oceanSurface.js`**: Custom GLSL multi-scale Gerstner + capillary-ripple dark indigo-teal ocean shader (consistent swell height across `0–16s`), sun specular glitter path fading as clouds overtake the sun, wind streaks & fresh whitecaps spreading at `t ≥ 8s`, bow foam and trailing white wake locked to the sloop path.
   - **Worker 2 → `src/modules/racingSloop.js`**: Procedural ~10 m weathered racing sloop sailing along `-Z` on port tack (`sloop_start`): curved hull, teak/wet deck, cockpit, mast, boom, standing rigging shrouds & stanchions, translucent backlit dacron mainsail & jib (subsurface scattering + wind billow), dynamic gust heel around `t=8s`, and wind-driven bow spray.
   - **Worker 3 → `src/modules/skySquall.js`**: Custom Rayleigh/Mie golden dusk sky dome (`4°–6°` low sun), towering dark windward rain-squall cloud wall **already visible from frame 0**, sun slipping behind the leading cloud edge (`t=5–11s`) cooling sky & lighting to deep slate-blue, and distant sheet lightning flickering inside storm cloud undersides (`t=11–16s`).
   - **Worker 4 → `src/modules/rainCurtainOptics.js`**: Slanted rain curtain sweeping across frame (`t=11–16s`), subtle telephoto lens mist, ACES filmic tone mapping, specular bloom/glint, and deterministic sensor grain (`EffectComposer` + `ShaderPass`).
3. **Phase 3 — Integration & Verification (Lead only):**
   - Wire all 4 modules cleanly into `src/main.js`, run `npm run build`, render checkpoints via `realism-bench shot --t 2.0`, `--t 8.0`, `--t 14.0`, `--offrail high`, and **open each saved `.png` screenshot using your file-read / image tool** to visually inspect ocean surface, sails, lighting, sky, and photorealism — fix every visual artifact you see, then run `realism-bench check` until **100% PASS**.

## The Shot (`00s – 16s`, continuous chase-boat telephoto, `20.86°` vFOV)

A weathered ~10 m racing sloop sails along `-Z` on port tack across open ocean at dusk (`rail.json` supplies the exact telephoto camera trajectory and boat sway):
- **`00s – 05s` Golden Dusk:** Low sun through atmospheric haze, shimmering glitter path on dark ocean, backlit dacron sails, bow foam & wake, towering dark squall wall already looming windward.
- **`05s – 11s` Sun Lost & Gust Front:** Sun slips behind clouds, sky cools to slate-blue; around `t=8s` gust front hits with wind streaks, whitecaps, steeper heel, and bow spray.
- **`11s – 16s` Rain Curtain & Distant Lightning:** Slanted rain curtain sweeps frame; distant sheet lightning glints off wet deck and wave crests.

## Strict Contract & Zero-Asset Rules (Hard Gate FAIL on Violation)

1. Drive the camera strictly from `sampleRail(rail, t)` in `src/realism/rail.js`; preserve `window.realismBench` (`seek`, `play`, `pause`, `setMode`, `setCamera`, `getCamera`, `info`) + `SPACE` Free-Cam.
2. Only `three@0.187.0` in runtime `dependencies`. Allowed addons: `controls/*`, `postprocessing/{EffectComposer,Pass,RenderPass,ShaderPass,OutputPass}.js`, `shaders/{CopyShader,OutputShader}.js`, `lights/RectAreaLight*`.
3. **BANNED addons:** `SMAAPass.js`, `SMAANode.js`, `tsl/math/Bayer.js`, **`objects/Water*`, `objects/Sky*`, `objects/Lensflare*`** (build your own ocean & sky shaders!), `geometries/{Teapot,Text}Geometry`, all `loaders/*` and `libs/*`.
4. Zero external/bundled assets, fonts, audio, `data:image/`, base64 > 2 KiB, or network requests. Pure deterministic function of `(seed, t)`. Identical quality path for `play()` and `seek()`.
5. **Workspace boundary:** Work strictly inside your current workspace directory — do NOT read, search, or inspect files outside it (use only the starter files, `PROMPT.md`, `rail.json`, and the `realism-bench shot` / `realism-bench check` CLI commands).
