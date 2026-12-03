# Realism-Bench v1.0 · R3 — Rainy Midnight Lot (`r-wet-lot`)

Build a **10-second photorealistic procedural 3D night-rain shot** indistinguishable from real camera footage. Pure watchable scene — no game mechanics, no UI/HUD, no audio.

## The Shot (`00s – 10s`, locked-off exterior)

Outside a roadside diner at 02:14 AM in steady pouring rain:

- **Idling 1990s sedan (`sedan_center`):** Procedural worn body with believable proportions, panel gaps, wet clearcoat reflections, warm halogen headlights cutting volumetric cones through falling rain, oscillating windshield wipers sweeping water, and dense damp exhaust plume drifting from the tailpipe.
- **Cracked wet asphalt & oil-sheen puddle (`asphalt_puddle`):** Water pooling realistically only in surface depressions and cracks, active expanding raindrop ripples, **iridescent rainbow thin-film oil sheen**, and a stretched reflection of the diner's pulsing red neon `OPEN` sign (`sample.controls.openSignE ∈ {0, 1}` causes the `'E'` reflection on the wet puddle to turn off and on).
- **Atmosphere & lighting:** Warm sodium streetlamp (`streetlamp`), wet specular highlights on asphalt aggregate, natural filmic night exposure and subtle high-ISO shadow grain seeded from `(seed, frame)`.

## Strict Contract & Zero-Asset Rules

1. Drive the rail camera strictly from `sampleRail(rail, t)` in `src/realism/rail.js`, preserve `window.realismBench` (`seek`, `play`, `pause`, `setMode`, `setCamera`, `getCamera`, `info`) + `SPACE` Free-Cam.
2. Only pinned `three@0.187.0` in runtime `dependencies`. Allowed addons: infrastructure only (`controls/*`, `postprocessing/{EffectComposer,Pass,RenderPass,ShaderPass,OutputPass}.js`, `shaders/{CopyShader,OutputShader}.js`, `lights/RectAreaLight*`). **BANNED:** `SMAAPass.js`, `SMAANode.js`, `tsl/math/Bayer.js`, `objects/*`, `geometries/{Teapot,Text}Geometry`, `loaders/*`, `libs/*`.
3. Zero external/bundled assets, fonts, audio, `data:image/`, base64 > 2 KiB, or network requests. Pure deterministic function of `(seed, t, controls)`. Identical quality path for `play()` and `seek()`.
4. Use `realism-bench shot --t 2.0 --offrail high` and `realism-bench check` while iterating.
