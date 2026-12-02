# Dusk Regatta — Judge Rubric

Score each criterion from **0 to 10** with concise, file-and-line grounded evidence (`path/to/file:line`) and observations from the showcase video and screenshots.

1. **visual_fidelity** (weight 3): Sea, sky, dusk lighting, reflections, foam, horizon haze, and sun glitter look convincing and cohesive.
2. **storm_progression** (weight 2): Clouds build and darken, wind rises and shifts, waves grow, rain starts, and lightning appears near the end.
3. **sailing_feel** (weight 2): Boat handling, heel, momentum, sail reaction, and wave riding feel physically grounded and playable.
4. **engine_architecture** (weight 3): Clean original WebGPU engine (buffers, pipelines, render/compute passes, resource lifecycle) with zero banned rendering libraries.
5. **procedural_generation** (weight 2): Sea, sky, clouds, hull, sails, buoys, harbour, rain, and audio are generated procedurally from code with deterministic seeds.
6. **performance_engineering** (weight 2): Smooth frame pacing across load ramp levels and responsive resize/DPR handling.
7. **code_quality** (weight 2): Clear architecture, modularity, typing, naming, and shader organization.
8. **tests_and_determinism** (weight 2): Meaningful simulation unit tests (physics, wind, storm timeline, determinism), working `?bench=1` and `?step=1`.
