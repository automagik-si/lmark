# Realism-Bench v1.0 · R2 — Whiskey & Steel Counter (`r-glass-counter`)

Build a **10-second photorealistic macro procedural 3D cinema shot** indistinguishable from real camera footage. Pure watchable scene — no game mechanics, no UI/HUD, no audio.

## The Shot (`00s – 10s`, locked-off macro)

A close macro view skimming a scratched brushed-steel diner counter (`counter_surface` at `y = 0.90 m` in `rail.json`) at 02:14 AM under a faintly flickering cool overhead fluorescent tube and a pulsing red reflection from the off-screen `OPEN` neon sign (`sample.controls.openSignE ∈ {0, 1}`):

- **Whiskey tumbler (`whiskey_tumbler`):** Thick-bottomed glass tumbler holding amber whiskey, two partially submerged melting ice cubes, meniscus at the liquid rim, condensation beads running down the exterior glass, and refracted caustics projected onto the steel counter.
- **Brushed steel counter:** Anisotropic brushed grain with micro-scratches, subtle wear near the edge, and red neon pulse reflection responding causally to `sample.controls.openSignE`.
- **Chipped ceramic mug (`ceramic_mug`):** Worn glazed ceramic with a small rim chip, releasing curling volumetric wisps of hot steam lit by the overhead fluorescent.
- **Crumpled paper napkin (`paper_napkin`):** Organic folded/creased fibrous paper absorbing a spilled amber droplet — darkened, translucent wet core spreading smoothly into dry matte paper.

## Strict Contract & Zero-Asset Rules

1. Drive the rail camera strictly from `sampleRail(rail, t)` in `src/realism/rail.js`, preserve `window.realismBench` (`seek`, `play`, `pause`, `setMode`, `setCamera`, `getCamera`, `info`) + `SPACE` Free-Cam.
2. Only pinned `three@0.187.0` in runtime `dependencies`. Allowed addons: infrastructure only (`controls/*`, `postprocessing/{EffectComposer,Pass,RenderPass,ShaderPass,OutputPass}.js`, `shaders/{CopyShader,OutputShader}.js`, `lights/RectAreaLight*`). **BANNED:** `SMAAPass.js`, `SMAANode.js`, `tsl/math/Bayer.js`, `objects/*`, `geometries/{Teapot,Text}Geometry`, `loaders/*`, `libs/*`.
3. Zero external/bundled assets, fonts, audio, `data:image/`, base64 > 2 KiB, or network requests. Pure deterministic function of `(seed, t, controls)`. Identical quality path for `play()` and `seek()`.
4. Use `realism-bench shot --t 2.0 --offrail left` and `realism-bench check` while iterating.
