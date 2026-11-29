# RFC-0058 A equivalence gate

Run the gate in `gpu-host-os:gpu-workbench` in Incus project `arcak-svc`. The frozen fixture and all inference artifacts belong in a private directory under `/models/results/w38-preflight.*/inkling-equivalence-1`. The launcher on the build host uses Herdr's owner guards and Incus to enter the container.

## Prepare on the workbench

- Stage this directory, the headers from llama.cpp b12774 (commit `171527522610996f5f0acf12334e185156ca8f44`), and the exact GGUF conversion input from Unsloth revision `8078d149` as `reference.gguf`. Its SHA-256 is `2da51788d43a17e1f033bec420fa83ba9cb87ac1f0130dc9135a4d2ed2678b68`. Verify the digest before staging the final filename. [Q8 conversion record](https://huggingface.co/WaveCut/Inkling-2-Mini-UD-Q8_K_XL-NInfer-v3) · [GGUF source](https://huggingface.co/unsloth/Inkling-2-Mini-GGUF/tree/8078d149)
- From the new private workbench directory, run the commands below. The hash list records the checkpoint and launch files, the converted Q8 artifact, and the installed llama.cpp build. The CPU-only vocabulary probe compares every GGUF entry against the vLLM tokenizer and verifies EOS.
- Save the workbench directory path and manifest digest before opening the window.

```bash
umask 077
export PYTHONDONTWRITEBYTECODE=1
p=/models/engines/vllm/.venv/bin/python
nice -n 15 bash equivalence/build-reference.sh ./llama.cpp ./reference
nice -n 15 /usr/bin/python3.12 equivalence/offline.py install ./offline-root
./reference vocab ./reference.gguf > reference-vocab.txt 2> reference-vocab.log
nice -n 15 sha256sum /models/nvfp4/*.safetensors \
  /models/nvfp4/{tokenizer.json,tiktoken/tokenizer.model,chat_template.jinja,generation_config.json,special_tokens_map.json} \
  /models/run/{try-serve.sh,vllm-nvfp4-tp2-ep2-sm89.sh,env.sh} /models/ninfer/*/*.ninfer \
  /models/engines/llama-mainline/llama-b12774/{llama-server,libllama-server-impl.so,libllama.so.1,libggml-cuda.so} \
  > sha256.txt
nice -n 15 "$p" equivalence/runtime.py evidence --hashes sha256.txt \
  --reference-binary "$PWD/reference" --reference-weights "$PWD/reference.gguf" > builds.json
nice -n 15 "$p" equivalence/gate.py freeze inkling-equivalence-1 \
  --evidence builds.json --vocabulary reference-vocab.txt
```

## Collect and score

With the operator go-ahead recorded and both owner terminals idle, run from this checkout on the build host.

```bash
python3 -B tools/equivalence/window.py /models/results/w38-preflight.ID/inkling-equivalence-1
```

The reference serves raw logits through a private subprocess pipe. The candidate uses container loopback `127.0.0.1:8000/v1/completions`. The diagnostic path sends the frozen token IDs followed by the preceding reference IDs, and requests normalized logprobs for the five reference IDs. Each fixture gets its own candidate prefix-cache salt. The five coding prompts are independent greedy completions, tested in one pinned offline interpreter. The window tool starts the original agent-serving unit after the reference exits and verifies it again at the end.

`manifest.json` contains the rendered inputs, exact token IDs, hashes, engine evidence and scoring settings. `reference.json` and `candidate.json` preserve observations and partial progress. `result.json` contains both arms, per-prompt and per-group totals, the largest per-token discrepancies and the verdict. Recompute with `gate.py compare <artifact-dir>`. Its exit codes are 0 for pass, 1 for differs and 2 for inconclusive. A complete numerical comparison needs every matched position. A qualified fixture needs all five reference tasks to pass.

## Isolate a numerical difference

With the original run complete and the owner guards idle, stage `patch_case.py` alongside the container's gate scripts. A patch arm uses the frozen inputs and reference rows from the completed comparison. The runner checks each patch's original and patched digest, copies the launch into the private arm directory, and changes its listener to container loopback port 18138. The copied Python packages share unchanged files through hard links. Reverted files and CUDA/Triton caches are private to the arm.

```bash
python3 -B tools/equivalence/isolate.py /models/results/w38-preflight.ID/inkling-equivalence-1 \
  without-1 without-2 without-3 without-4 without-5 without-6
```

`without-N` reverts patch N, using the order recorded by the frozen manifest. `prefix-N` keeps patches 1 through N. `full` runs all patches through the same copied launch to check reapplication. Each arm keeps its launch digest, reverted file digests, engine log and available score evidence. A startup failure has no numerical verdict. Before entering this follow-up window, the launcher repeats the Herdr checks and verifies the active service queue.
