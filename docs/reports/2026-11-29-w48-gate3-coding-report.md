# W48 RFC-0058 A under gate/3

**Gate/3 A failed.** Part (a) passed in W47. NVFP4 passed 3/4 qualified coding tasks in the single W48 window. CSV reached the 8,192-token cap. The original agent-serving configuration was restored and verified.

Specification `8acc87ab877897006513784421a6544529597e39`, lead ruling `bfd07a5`, and W48 brief `10885e1`. The NVFP4 window used the fixed runner from `main` (`f7f5501` for the salt correction). W48 ran as Codex `gpt-6.2-sol` with high reasoning effort and the fast service tier.

## Preflight

The read-only stack check matched the pinned gate/1 manifest. It verified the exact NVFP4 argv, all six ordered patched and original SHA-256 pairs, the launch-file digests, the unit environment, and the effective config SHA-256 `f3c768c15eae4624f294f377dcd75c9ceb9413a9d7b6c41249f4f8c7f347aade`. The initial invocation was `4d333c6dcb704346bf6f928bf3afc1a5`.

All 17 Python gate tests passed, including the request-boundary test that rejects a duplicate intervals attempt. Offline validation passed each of the five exact frozen request bodies through the installed vLLM completion schema with HTTP transport stubbed. Each request preserved the frozen token IDs, greedy sampling, 8,192 cap and EOS handling. The schema accepted the corrected salt and rejected the old slash salt in every slot. The initial negative-control script caught the wrong exception class. After correcting that check, the offline validation exited 0. It sent zero HTTP requests.

W47's numerical result passed in all three groups at the binding residual floor of 1e-6. The pinned Q8 cents transcript reached the 8,192-token cap before EOS and repeated a 16-token sequence from output token 1,505. The W47 audit established the thinking-loop diagnosis. Q8 cents was disqualified, leaving intervals, CSV, dependencies and splice as the four qualified tasks.

`gofmt -l .` returned no paths. `go vet ./...` and `go test -count=1 ./...` exited 0 under `nice -n 15` with Go 1.26.9 and `GOTOOLCHAIN=local`.

## Guarded window

The window opened at 20:12:53 UTC on 2026-11-29. Herdr terminal `seat-eb35c4` recorded owner terminals `seat-235ed3` and `seat-0e3257` at `done`, an empty live lmark run-terminal scan, and 0 running and 0 waiting requests. The live compute processes belonged to `serve-agent`. The compute list was empty at 20:12:54 after it stopped. The original launch returned and passed verification at 20:13:34. Each slot used the same restored NVFP4 invocation on container loopback port 8000.

| Qualified slot | UTC start | UTC end | Output tokens | Finish | Test exit | Outcome |
| --- | --- | --- | ---: | --- | ---: | --- |
| Intervals | 20:13:37 | 20:13:49 | 673 | stop | 0 | Pass |
| CSV | 20:13:51 | 20:16:14 | 8,192 | length | — | Hit the output cap before EOS. The test did not run. |
| Dependencies | 20:16:17 | 20:16:46 | 1,685 | stop | 0 | Pass |
| Splice | 20:16:49 | 20:17:06 | 1,018 | stop | 0 | Pass |

The four qualified tasks had one attempt each. With three passes, gate/3 (b) failed the 4/4 requirement. Gate/3 A therefore **fails**. The RFC keeps B and C provisional and D stopped.

### Cents reporting slot

NVFP4 cents ran once from 20:17:09 to 20:19:32 UTC. It produced 8,192 tokens, reached the cap before EOS, and returned finish reason `length`. The test did not run. This slot is excluded from the qualified tally.

## Restoration

The window closed at 20:19:32 UTC with exit 0. An independent post-window snapshot also exited 0. It matched the two in-window restoration snapshots and confirmed healthy container loopback service, invocation `1049731539c9460281aa23107b9d2925`, model `thinkingmachines/Inkling-2-Mini`, and `max_model_len=262144`. The restored service had 277,692 KV tokens, 1.06× concurrency at 262,144 tokens, and 0 running and 0 waiting requests. Its argv, launch digests, unit environment, effective config digest, and all six patch records matched the gate/1 baseline and window entry.

## Private evidence

The evidence root is `/models/results/w38-preflight.lhzNDQ` in `gpu-workbench`. W47's directory was moved intact to `inkling-equivalence-3-w47` so the fixed runner could use the canonical gate/3 path with fresh attempt files. The W47 preflight, numerical result, and cents audit were copied byte-for-byte into the active directory. The archived W47 attempt and runner digests below match the W47 report. All entries passed `sha256sum --strict --check`.

| Artifact | SHA-256 |
| --- | --- |
| `inkling-equivalence-1/manifest.json` | `7f87b072411efbd053f5bd234ef67f689ab7c954ce740429135c6348763ae311` |
| `inkling-equivalence-2/q8-coding.json` | `3e5a9656efccaa404ef4c04e82933b27c6c5cdf762d524a54b056f9871caae4b` |
| `inkling-equivalence-3/preflight.json` | `0dce9840a20ba72ad71b10479f59f0ed7eba2fd348f430d7239bf8765315395d` |
| `inkling-equivalence-3/numerical.json` | `0b5148fa6e4b456d84994c280aafaaa179794ed6703627f8157a172fadb98c93` |
| `inkling-equivalence-3/cents-audit.json` | `5f3ffc785787d85bbedef9e0901b2f5de7684ffaf578b515780c883c4c0c7ac9` |
| `inkling-equivalence-3/pre-window.json` | `189d9e0519f670cf6ba38ca115b1dd9d90350b2f8c07b29536492ae28217712d` |
| `inkling-equivalence-3/dry-requests.py` | `5d96a72768c31484cff6b00fb20401c4f008939657474c9186c59ab46a898d13` |
| `inkling-equivalence-3/dry-requests.log` | `687b5f0f29d3e3230fcc8c0a73443559f5a23b225f43051aaa3786ffb42322a8` |
| `inkling-equivalence-3/window-entry.json` | `43399aa373cc863466ab9338595653654cfaa487b60103dbd9b1ecbd9d501632` |
| `inkling-equivalence-3/nvfp4-coding.json` | `ca9406d5d6a32ee475ffe57a8a9e160afd0878b50bc2f118bde142ebdf143b01` |
| `inkling-equivalence-3/operator.log` | `f3b55e90f01d5ba66de31fc310e2fa32f508b3cae6ff20a1a6d0854b0996dee5` |
| `inkling-equivalence-3/post-window.json` | `09f2fb19dc83f13536540281c69b0835d760c16b555bf5720fb1f9d9243b5f0d` |
| `inkling-equivalence-3/window-exit` | `9a271f2a916b0b6ee6cecb2426f0b3206ef074578be55d9bc94f6f3fe3ab86aa` |
| `inkling-equivalence-3/snapshot-exit` | `9a271f2a916b0b6ee6cecb2426f0b3206ef074578be55d9bc94f6f3fe3ab86aa` |
| `inkling-equivalence-3/equivalence/gate3_coding.py` | `e8fdcc6dc101aeabb1cf3bd1e8806b9d8cc31806232c8da4b63f37f609076876` |
| `inkling-equivalence-3/equivalence/window3.py` | `2aacede19c8d7cddfa45d9bffed877ff522af222ea039e909ad0f8434560e97d` |
| `inkling-equivalence-3-w47/window-entry.json` | `0b08ff33b9f3e619b5147f227caadbe659d5a840a9a0cd8ba3fe05eed8cefdfb` |
| `inkling-equivalence-3-w47/nvfp4-coding.json` | `fd6a44cda53e34216a806f05f9ab1edb20cfc63785f30394da6d6185a1120b0d` |
| `inkling-equivalence-3-w47/operator.log` | `a804056e6d508ce805b17208b5f2a00c5ad47fae95d31888f0bb2caab436dd1f` |
| `inkling-equivalence-3-w47/post-window.json` | `189d9e0519f670cf6ba38ca115b1dd9d90350b2f8c07b29536492ae28217712d` |
| `inkling-equivalence-3-w47/equivalence/gate3_coding.py` | `6b9a81a026f202450f834adfae29fc08f86f8150395d0fd55b70124cde7f079d` |
