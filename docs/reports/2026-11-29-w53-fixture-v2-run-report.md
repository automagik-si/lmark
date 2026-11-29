# W53 fixture v2 collection

NVFP4 met all four bars after Q8 qualified. Fixture v2 passed and cleared pre-D gate 3.

## Frozen inputs and preflight

RFC-0058 preregistered fixture v2 on `main` at `5138784`. The worker verified the frozen manifest from `main` at brief commit `24c2256c2cb959e703b8c123473e7b9086c84186`. The manifest SHA-256 was `9bd1bb31487e95f1ec76f6ce1b7e176dfb4278693b072fada5cb9be3d88b2d95`. The sampled adapters, collector, scorer and window launcher are in `eaa4234ec79c4ad215499beb03c7a853534dda36`.

- Replayed eight prompts with Transformers 5.24.1, tokenizers 0.23.3 and Jinja 3.1.6. Rendered bytes and token IDs matched the fixture.
- Verified Q8 UD-Q8_K_XL at Unsloth revision `8078d149` and NVFP4 at parent revision `c9d028302cd0f035fdf8e7e91f089a4ce94d2195` against their pinned weight digests. The sampled llama.cpp b12774 adapter reproduced the 200,058-entry vocabulary and EOS 200006.
- Checked all 40 serialized requests per adapter offline. The Q8 probe used llama.cpp's CPU sampler with synthetic logits and reproduced a seeded stream after 39 other slots. The NVFP4 probe used the installed vLLM request parser, sampling configuration, stop scheduler and completion serializer with synthetic outputs. Both probes covered seed handling, EOS retention and cap handling.
- CPython 3.12.3 passed the workbench chroot, UID/GID 65534, resource limits and seccomp probes. An archived Q8 intervals transcript passed the new collector's parser and isolation path.
- All 34 Python tests passed on pinned CPython, including fixture detector checks against 20 archived transcripts. Go 1.26.9 formatting, vet and uncached tests passed under `nice -n 15` with offline module resolution and `GOTOOLCHAIN=local`. The staged diff passed whitespace checks.

The worker runtime was Codex `gpt-6.2-sol`, high reasoning effort, fast tier.

## GPU window and restore

The lead gave the go after W50b restored the engine. The single guarded window ran from 20:46:39 to 22:46:04 UTC on 2026-11-29.

| Stage | UTC start | UTC end |
| --- | --- | --- |
| Q8 collection | 20:48:01 | 22:25:02 |
| Restore and verify agent serving | 22:25:03 | 22:26:05 |
| NVFP4 collection | 22:26:08 | 22:46:03 |
| Final serving verification | 22:46:04 | 22:46:04 |

- Both owner terminals reported `done` and no `lm-*` terminal was live at entry. The initial serving invocation was `c9112012836d4cdfa9b7063e55f0ea23` with 0 running and 0 waiting requests. GPU compute processes cleared after stopping the serving unit and again when Q8 exited.
- The restored invocation `9c889593753942b99196276d3bba9578` served the NVFP4 arm. At window close the model had its original 262,144-token context and 0 running and 0 waiting requests. Health, model identity, main argv, launch scripts, ordered SM89 patch digests, unit environment and KV capacity matched the pinned serving baseline. Effective config SHA-256 was `f3c768c15eae4624f294f377dcd75c9ceb9413a9d7b6c41249f4f8c7f347aade`.
- Each arm used the frozen task and seed order, temperature 1.0, top-p 0.95, high effort (0.9), and the 8,192-token cap. All 80 slots retained raw terminal EOS and passed the isolated test in one attempt each. The collector froze the read-only Q8 evidence and its digest before the first NVFP4 request. A readback verified the requests, slot pairing and digests against the manifest.


## Fixture results

| Arm | Valid slots | Passes | Loops | Caps | Pass rate and 95% CI | Loop-or-cap rate and 95% CI |
| --- | ---: | ---: | ---: | ---: | --- | --- |
| Q8 | 40/40 | 40/40 | 0 | 0 | 100.00% (91.19%–100.00%) | 0.00% (0.00%–8.81%) |
| NVFP4 | 40/40 | 40/40 | 0 | 0 | 100.00% (91.19%–100.00%) | 0.00% (0.00%–8.81%) |

| Task | Q8 passes | NVFP4 passes |
| --- | ---: | ---: |
| intervals | 5/5 | 5/5 |
| csv | 5/5 | 5/5 |
| dependencies | 5/5 | 5/5 |
| splice | 5/5 | 5/5 |
| first-fit-crates | 5/5 | 5/5 |
| advance-lanterns | 5/5 | 5/5 |
| rank-dispatches | 5/5 | 5/5 |
| resolve-archive-path | 5/5 | 5/5 |

Q8 qualification

- At least 36 passes — pass
- At most two stalls — pass
- At least four passes on every task — pass

NVFP4 comparison

| Bar | Observed | Binding threshold | Result |
| --- | ---: | ---: | --- |
| Passes | 40/40 | ≥34/40 | Pass |
| Loops or caps | 0/40 | ≤4/40 | Pass |
| Q8 minus NVFP4 pass rate upper bound | 10.376 pp | ≤17.5 pp | Pass |
| NVFP4 minus Q8 loop-or-cap rate upper bound | 10.376 pp | ≤17.5 pp | Pass |

- Q8 minus NVFP4 pass rate was 0.000 percentage points, based on 0 adverse and 0 favorable discordances across 40 pairs.
- NVFP4 minus Q8 loop-or-cap rate was 0.000 percentage points, based on 0 adverse and 0 favorable discordances across 40 pairs.

## Private evidence

Workbench directory `/models/results/w53-fixture-v2.UX0YZW`.

| File | SHA-256 |
| --- | --- |
| `preflight.json` | `3a4408beec2aab4d3ddc4e99cd74885de0ee1047957d36f93fc7e398b9095687` |
| `q8-vocab.txt` | `2ee13e4407fd9bbf441a87142b248cfb659a3d8628ca9ff46eacbd67d3caa65b` |
| `reference-sampled` | `d25b577fed02f4905960883480b8d35e20de327523f5e53cd9c4555bcd6bc0e6` |
| `window-entry.json` | `3294de1dfc488d454e4eecae55709c0027c7d22cfc573b970b2d7a7287a2f019` |
| `last-snapshot.json` | `de9fc3bfa77d1f384261e2995bcd11e1a894924873a2623584e2ee1575ac1aa7` |
| `q8-engine.log` | `7b5fba3dec52fd2713f9861f8fe0bf83db0cac18344a8e17935729d4722acb4b` |
| `q8.json` | `f69219c9fb1afe684fd4c162203dacf2e6f1b4b72082ec60b85bdb25293875cf` |
| `nvfp4.json` | `9f3ddab0d036587935c872e5c823fd838580bddafb7b6825ea4d77416f691789` |
| `result.json` | `fe7435fadb12385632510aa9cb76b0650c759ac2c41392ba7f2bd336d0e6d6ce` |
| `operator.log` | `3b0c5e07ac2ef8e467cdbc1d178cc60241ea238a93256bb72414c7a696f7fc9b` |
