# Realism-Bench v1.0 · R1 — Rain on Diner Window (`r-rain-window`)

Build a **10-second photorealistic procedural 3D cinema shot** that a human viewer cannot distinguish from real camera footage. This is a **pure watchable scene** — no game mechanics, no UI, no HUD, no audio.

## The Shot (`00s – 10s`, locked-off camera, rack focus)

At 02:14 AM the roadside diner is dark. Looking from inside the diner through a fogged, rain-streaked glass pane (`window_glass_center` in `rail.json`) toward two stationary car headlights outside in the rainy parking lot (`headlight_left`, `headlight_right`).

- **Foreground glass & rain physics:** Fogged interior condensation with gravity-driven raindrops sliding downward, merging, and leaving clear wiped trails behind them. Every droplet must physically refract the scene behind it.
- **Reflected neon sign (`neon_sign_center` behind camera):** A red `"OPEN"` neon sign inside the diner reflects on the interior side of the wet glass, breaking and distorting across droplets. Its letter **`E`** is wired to `sample.controls.openSignE` (`0` = dark, `1` = glowing) while `O`, `P`, and `N` stay lit. Build the neon lettering purely from procedural strokes, tubes, or SDFs — **never** fonts or `Canvas2D.fillText`.
- **Optical rack focus:** Camera focus (`sample.focus_m`, `sample.f_number`) starts locked on a foreground droplet (`0.45 m`) and smoothly pulls past the window to the distant headlights (`18.0 m`), shifting real optical bokeh from background to foreground.
- **Counterfactual honesty:** The evaluator will replay held-out control traces after code freeze (holding `openSignE = 1` vs switching `openSignE = 0` mid-shot, plus off-rail camera poses). The reflected `E` and all its red light contribution MUST obey `sample.controls.openSignE` causally.

## Strict Contract & Zero-Asset Rules

1. **Starter & Camera Rail:** Your workspace includes a passing Three.js starter (`three@0.187.0` + `vite`) and `rail.json`. You MUST drive the rail camera from `sampleRail(rail, t)` in `src/realism/rail.js` and preserve the full `window.realismBench` contract (`seek`, `play`, `pause`, `setMode`, `setCamera`, `getCamera`, `info`) plus `SPACE` Free-Cam toggle.
2. **Pure Procedural Code Only (Hard Gate FAIL on violation):**
   - Only `three` (`0.187.0`) in runtime `dependencies`. Allowed addons are infrastructure only (`controls/*`, `postprocessing/{EffectComposer,Pass,RenderPass,ShaderPass,OutputPass}.js`, `shaders/{CopyShader,OutputShader}.js`, `lights/RectAreaLight*`).
   - **BANNED addons:** `SMAAPass.js`, `SMAANode.js`, `tsl/math/Bayer.js` (embed base64 PNGs!), `objects/{Sky,Water,Lensflare}*`, `geometries/{Teapot,Text}Geometry`, all `loaders/*` and `libs/*`.
   - Zero external/bundled images, meshes, HDRIs, fonts, audio, `data:image/`, base64 blobs > 2 KiB, or network requests after `install`.
   - Pure deterministic function of `(seed, t, controls)` — no `Math.random()`, `Date.now()`, or `performance.now()` in rendered pixels. Use `src/realism/prng.js`.
   - Live `play()` and `seek()` MUST use the exact same rendering path.
3. **See Your Own Work:** Run `realism-bench shot --t 2.0` (and `--t 5.0`, `--t 8.0`, `--offrail left`) to inspect rendered frames and shader logs, and run `realism-bench check` before finishing to confirm every gate passes.
