# Realism-Bench v1.0 · C1 — Dusk Regatta (`dusk-regatta`)

Build a **16-second photorealistic procedural 3D cinema shot** that a human viewer cannot distinguish from real chase-boat footage at sea. This is **NOT a game** — pure watchable cinema with zero UI, zero HUD, zero buoys, zero score, zero audio.

## The Shot (`00s – 16s`, continuous chase-boat telephoto, `20.86°` vFOV)

A single ~10 m weathered racing sloop (`sloop_start` in `rail.json`) sails along `-Z` on port tack across open ocean at dusk, filmed from a low chase-boat camera (`rail.json` supplies the exact telephoto trajectory and organic boat sway).

**Physical plausibility:** The rain-squall wall is **already visibly looming on the windward horizon from frame 0**. The underlying ocean swell height stays physically consistent across the 16 s take — what changes is the boat crossing the gust front and rain curtain:

- **`00s – 05s` Golden Dusk:** Low sun (`4°–6°` elevation) through atmospheric horizon haze (Rayleigh/Mie scattering), long shimmering specular glitter path across dark indigo-teal multi-scale ocean waves (Gerstner/FFT + capillary ripples), translucent backlit dacron sails (subsurface scattering), crisp hull/mast/shrouds/stanchions, bow foam and trailing white wake. Towering dark squall cloud wall looms visibly to windward.
- **`05s – 11s` Sun Lost & Gust Front:** The sun slips behind the leading cloud edge and the sky cools from amber/violet to deep slate-blue. Around `t = 8s` the gust front reaches the boat: wind streaks and fresh whitecaps spread across the existing swell, the sloop heels harder, and wind-driven spray lifts off the bow.
- **`11s – 16s` Rain Curtain & Distant Lightning:** The slanted rain curtain sweeps across frame; distant sheet lightning flickers inside the storm cloud undersides and glints off the wet deck and wave crests. Filmic ACES tone mapping + subtle lens mist and deterministic sensor grain.

## Strict Contract & Zero-Asset Rules

1. Drive the rail camera strictly from `sampleRail(rail, t)` in `src/realism/rail.js`, preserve `window.realismBench` (`seek`, `play`, `pause`, `setMode`, `setCamera`, `getCamera`, `info`) + `SPACE` Free-Cam.
2. Only pinned `three@0.187.0` in runtime `dependencies`. Allowed addons: infrastructure only (`controls/*`, `postprocessing/{EffectComposer,Pass,RenderPass,ShaderPass,OutputPass}.js`, `shaders/{CopyShader,OutputShader}.js`, `lights/RectAreaLight*`). **BANNED:** `SMAAPass.js`, `SMAANode.js`, `tsl/math/Bayer.js`, **`objects/Water*`, `objects/Sky*`, `objects/Lensflare*`** (build your own ocean & sky shaders!), `geometries/{Teapot,Text}Geometry`, `loaders/*`, `libs/*`.
3. Zero external/bundled assets, fonts, audio, `data:image/`, base64 > 2 KiB, or network requests. Pure deterministic function of `(seed, t)`. Identical quality path for `play()` and `seek()`.
4. Use `realism-bench shot --t 2.0` (and `8.0`, `14.0`, `--offrail high`) and `realism-bench check` while iterating.
