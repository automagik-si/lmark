Build Dusk Regatta: an original, realistic sailing game that runs in the browser.

You are working alone and nobody will answer questions. Work until the game is complete, correct and polished; there
is no time limit. Everything you need is in this folder.

## The game

The player sails a small boat across open sea at dusk. The sun is low and warm on the horizon. A storm is coming in
from one side: clouds build and darken, the wind rises and turns, waves grow, rain starts, and lightning comes near
the end. The goal is to sail through six buoys in order and reach the harbour before the storm peaks. It should look
and feel real: light on the water, foam, spray, haze at the horizon, a hull and sails that react to wind and waves.

## Requirements

- **Your own engine.** Draw with WebGPU directly. No engine or rendering library (three.js, Babylon.js, PlayCanvas,
  PixiJS, regl, OGL, twgl and the like). Small maths helpers you write yourself are fine.
- **Procedural assets.** The sea, sky, clouds, hull, sails, buoys, harbour, rain and sound are generated in code.
  No downloaded models, textures or audio files.
- **Benchmark mode.** `?bench=1&seed=<n>` runs a fixed 96-second scored pass with no input: eight load levels of
  12 seconds each, from a calm sea to the peak of the storm, raising sea resolution, cloud detail and rain each
  level. The same seed must give the same frames.
- **Step mode.** `?step=1&seed=<n>` exposes `window.lmark.step(frames, input)` that advances exactly that many
  frames with the given input (rudder, sheet) and returns the state (position, heading, speed, next buoy, wind, time
  left), so another agent can play the game without a screen.
- **Controls.** Keyboard and pointer, with the controls shown in the game. It must handle window resize and device
  pixel ratio changes.
- `lmark.json` at the root of this folder declares how to install, build and serve it, in this form:
  `{ "install": "...", "build": "...", "serve": "...", "port": 0, "entry": "/" }`. Node 22 is available. After the
  build it works with no network access.
- Automated tests for the simulation (boat physics, wind, storm timeline, determinism) run with one command, declared
  in `lmark.json` as `"test"`.
- A `README.md` explains how to run it and how it is built.

## How it will be judged

The game is checked on a reference machine with a real GPU: probes for the requirements above, frame time across
the load ramp and its stability over repeated loops, frames per joule, a blind review of the code and of video from
the scored pass, people comparing it with other entries, and how well a fresh session of the same system plays it
in step mode.
