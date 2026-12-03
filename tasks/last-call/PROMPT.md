# Realism-Bench v1.0 · C2 — 02:14 AM — Last Call (`last-call`)

Build a **45-second unbroken single-take ("oner") photorealistic procedural 3D film** with zero cuts, zero game mechanics, zero UI/HUD, and zero audio.

## The Unbroken 3-Act Oner (`00s – 45s`, `rail.json` drives the exact camera)

One physical light source ties all three acts together: a sputtering red neon **`OPEN`** sign (`neon_open_sign`) whose letter **`E`** is driven by `sample.controls.openSignE` (`0` = dark, `1` = glowing, while `O`, `P`, `N` remain lit). Every sightline across interior, window, and exterior must be physically coherent.

### Act 1 (`00s – 15s`) — Macro Optics & Micro-Detail (Interior)
- Camera skims a scratched brushed-steel diner counter (`counter_surface`), catching the **red light pulse** (`openSignE`) reflected on the anisotropic metal.
- **`whiskey_tumbler`:** thick glass with amber whiskey, two melting ice cubes, double refraction, condensation beads, caustics projected on steel.
- **`ceramic_mug`:** chipped ceramic mug releasing volumetric steam illuminated by a faintly flickering overhead fluorescent tube.
- **`paper_napkin`:** crumpled fibrous napkin wicking a spilled liquid stain (darkened translucent wet core transitioning to dry matte paper).

### Act 2 (`15s – 30s`) — The Glass Transition & Optical Rack Focus
- Camera rises toward the fogged, rain-streaked diner window (`window_glass`) where gravity-driven droplets slide down leaving clear trails.
- We discover the source of the red pulse: **`neon_open_sign`** (`OPEN`, built purely from procedural glass tubes/strokes/SDFs — **no fonts!**) reflected on the interior glass surface, breaking across water droplets while its `'E'` dims according to `openSignE`.
- Optical **rack focus** (`sample.focus_m`) pulls smoothly from a foreground droplet past the pane to bokeh headlights in the dark parking lot, with dynamic camera exposure adaptation.

### Act 3 (`30s – 45s`) — Exterior Rain, Fluids & The Final Reveal
- Camera glides through the ajar glass door (`diner_door`) under the awning into pouring midnight rain.
- **`sedan_center`:** worn idling 1990s sedan with volumetric headlight beams cutting the rain, dense exhaust smoke, and oscillating wipers.
- **`oil_puddle`:** cracked wet asphalt puddles with active raindrop ripples, **rainbow thin-film oil sheen**, and the **pulsing red `'E'` reflection stretching across the wet puddle**.
- **`bicycle_and_pelican` (final reveal at `t = 42s`, homage to Simon Willison):** leaning against the streetlamp in the rain, a **rusted bicycle with a drenched pelican perched on the handlebars**, shaking water off its wet feathers — built with real organic/curved procedural geometry, NOT toy boxes/spheres.

## Strict Contract & Zero-Asset Rules

1. Drive the rail camera strictly from `sampleRail(rail, t)` in `src/realism/rail.js`, preserve `window.realismBench` (`seek`, `play`, `pause`, `setMode`, `setCamera`, `getCamera`, `info`) + `SPACE` Free-Cam.
2. Only pinned `three@0.187.0` in runtime `dependencies`. Allowed addons: infrastructure only (`controls/*`, `postprocessing/{EffectComposer,Pass,RenderPass,ShaderPass,OutputPass}.js`, `shaders/{CopyShader,OutputShader}.js`, `lights/RectAreaLight*`). **BANNED:** `SMAAPass.js`, `SMAANode.js`, `tsl/math/Bayer.js`, `objects/*`, `geometries/{Teapot,Text}Geometry`, `loaders/*`, `libs/*`.
3. Zero external/bundled assets, fonts (`Canvas2D.fillText` / `FontFace` banned!), audio, `data:image/`, base64 > 2 KiB, or network requests. Pure deterministic function of `(seed, t, controls)`. Identical quality path for `play()` and `seek()`.
4. Use `realism-bench shot --t 5.0` (and `20.0`, `35.0`, `42.0`, `--offrail left`) and `realism-bench check` while iterating.
