#!/usr/bin/env python3
"""Collect gate/2 evidence inside gpu-workbench."""
import argparse
from contextlib import contextmanager
import json
import os
from pathlib import Path
import re
import subprocess

import gate
import gate2
import runtime
from offline import Interpreter

MODEL_DIR = Path("/models/nvfp4")


def stack(manifest):
    expected = manifest["builds"]["candidate"]
    state = runtime.snapshot()
    patch_paths = re.findall(r"^- \d{4}-\d{2}-\d{2} (.+?\.py):", runtime.PATCH_LOG.read_text(), re.M)
    paths = [runtime.PACKAGES / name for name in patch_paths]
    state["patches"] = [
        {"path": name, "sha256": gate.sha(path), "original_sha256": gate.sha(path.with_suffix(".py.orig"))}
        for name, path in zip(patch_paths, paths, strict=True)
    ]
    fields = ("process_argv", "patches", "effective_config_sha256", "launch_sha256",
              "model", "kv_capacity", "unit_launch", "unit_environment")
    for field in fields:
        if state[field] != expected[field]:
            raise ValueError(f"gate/1 serving stack mismatch: {field}")
    return state


def preflight(source, output, control_weights):
    manifest, _, _ = gate2.frozen(source)
    state = stack(manifest)
    if control_weights.name != gate2.CONTROL_NAME or control_weights.stat().st_size != gate2.CONTROL_BYTES:
        raise ValueError("control filename or size differs from the published specification")
    reference = manifest["builds"]["reference"]
    control_sha = gate2.pinned(control_weights, gate2.CONTROL_SHA)
    q8_sha = gate2.pinned(Path(reference["launch"][2]), reference["gguf_sha256"])
    gate2.pinned(Path(reference["launch"][0]), reference["adapter_sha256"])
    libraries = {path: gate2.pinned(Path(path), digest)
                 for path, digest in manifest["builds"]["workbench_digests"].items()
                 if path.startswith("/models/engines/llama-mainline/")}
    binary = output / "reference-gate2"
    vocabulary = output / "control-vocab.txt"
    with vocabulary.open("x") as ids, (output / "control-vocab.log").open("x") as log:
        subprocess.run([binary, "vocab", control_weights], stdout=ids, stderr=log, check=True)
    vocab_sha = gate2.pinned(vocabulary, manifest["tokenizer"]["id_mapping"]["reference_id_map_sha256"])
    gates = {"control": control_sha, "control_path": str(control_weights), "q8": q8_sha,
             "llama_cpp_digests": libraries, "control_vocab_sha256": vocab_sha,
             "adapter_sha256": gate.sha(binary), "stack": state}
    gate2.pinned(MODEL_DIR / "tokenizer.json", manifest["tokenizer"]["file_sha256"])
    for key, record in manifest["coding"].items():
        gate2.pinned(gate.HERE / "tests" / f"{key}.py", record["test_sha256"])
    Interpreter(source.parent / "offline-root").verify()
    gate.write(output / "preflight.json", gates)


def stop_if_requested(output):
    if (output / "operator-stop").exists():
        raise ValueError("operator stopped the window at a request boundary")


@contextmanager
def adapter(output, arm, weights, *, binary="reference-gate2"):
    with (output / f"{arm}-engine.log").open("x") as log, subprocess.Popen(
        [output / binary, "serve", weights], stdin=subprocess.PIPE, stdout=subprocess.PIPE,
        stderr=log, text=True,
    ) as engine:
        try:
            ready = engine.stdout.readline().split()
            if ready != ["ready", "151552"]:
                raise ValueError(f"{arm} context capacity unavailable; see {arm}-engine.log")
            yield engine
            engine.stdin.close()
            if engine.wait(timeout=30):
                raise ValueError(f"{arm} engine failed at shutdown")
        finally:
            if engine.poll() is None:
                engine.terminate()
                try:
                    engine.wait(timeout=30)
                except subprocess.TimeoutExpired:
                    engine.kill()
                    engine.wait()


def force(engine, ids, reference):
    gate.validate_reference(reference)
    positions = [token for row in reference
                 for token in (row["argmax"], *(token_id for token_id, _ in row["top5"]))]
    engine.stdin.write(f"F {len(reference)} {len(ids)} " + " ".join(map(str, ids + positions)) + "\n")
    engine.stdin.flush()
    rows = [gate.get_reply(engine) for _ in reference]
    if gate.get_reply(engine)["tokens"] != [row["argmax"] for row in rows]:
        raise ValueError("control token IDs differ from recorded argmaxes")
    return rows


def coding_result(interpreter, tokenizer, record, key, tokens):
    output = tokenizer.decode(tokens, skip_special_tokens=False).removesuffix(
        "<|content_model_end_sampling|>")
    result = {"tokens": tokens, "text": output, "source": None, "test_sha256": record["test_sha256"],
              "exit_status": None, "stdout": "", "stderr": "", "passed": False}
    if not tokens or len(tokens) > gate2.CAP or gate.EOS in tokens[:-1]:
        raise ValueError(f"{key}: malformed coding token sequence")
    if tokens[-1] != gate.EOS:
        result["failure"] = "completion hit the output cap" if len(tokens) == gate2.CAP else "no EOS"
        return result
    try:
        result["source"] = gate.parse_function(output, record["function"])
    except (SyntaxError, ValueError) as exc:
        result["failure"] = str(exc)
        return result
    test = gate.HERE / "tests" / f"{key}.py"
    gate2.pinned(test, record["test_sha256"])
    return result | interpreter.check(result["source"], test.read_text(), record["function"])


def coding(source, output, arm, manifest, result, generate):
    tokenizer = gate.load_tokenizer(MODEL_DIR)
    interpreter = Interpreter(source.parent / "offline-root")
    interpreter.verify()
    for key, record in manifest["coding"].items():
        stop_if_requested(output)
        print(f"{gate.stamp()} {arm} coding {key}", flush=True)
        tokens = generate(key, record["ids"])
        result["coding"][key] = coding_result(interpreter, tokenizer, record, key, tokens)
        gate.write(output / f"{arm}-coding.json", result)


def collect(source, output, arm, control_weights):
    stop_if_requested(output)
    manifest, reference, _ = gate2.frozen(source)
    preflight_evidence = gate.read(output / "preflight.json")
    if preflight_evidence["control_path"] != str(control_weights) or preflight_evidence["control"] != gate2.CONTROL_SHA:
        raise ValueError("run preflight on the pinned control before collecting gate/2")
    gate2.pinned(output / "reference-gate2", preflight_evidence["adapter_sha256"])
    if arm == "nvfp4":
        q8 = gate2.coding_summary(output, "q8", manifest)
        if q8 is None or q8["passed"] != len(gate.TASKS):
            raise ValueError("Q8 did not qualify the coding fixture")
    filename = "control.json" if arm == "control" else f"{arm}-coding.json"
    path = output / filename
    result = {"arm": arm, "gate": gate2.VERSION, "status": "incomplete", "utc_start": gate.stamp(),
              "manifest_sha256": gate2.MANIFEST_SHA}
    if arm == "control":
        result.update(prompts={}, weights_sha256=preflight_evidence["control"], layer_visit_split=[36, 64],
                      context_capacity=151552)
    else:
        result.update(cap=gate2.CAP, coding={})
    with path.open("x"):
        pass
    gate.write(path, result)
    try:
        if arm == "control":
            with adapter(output, arm, control_weights) as engine:
                for key, prompt in manifest["prompts"].items():
                    stop_if_requested(output)
                    print(f"{gate.stamp()} control {key} ({len(prompt['ids'])} tokens)", flush=True)
                    rows = force(engine, prompt["ids"], reference["prompts"][key])
                    gate2.score_prompt(key, reference["prompts"][key], rows)
                    result["prompts"][key] = rows
                    gate.write(path, result)
        elif arm == "q8":
            with adapter(output, arm, manifest["builds"]["reference"]["launch"][2]) as engine:
                coding(source, output, arm, manifest, result, lambda _, ids:
                       gate.reference_request(engine, ids, "C", gate2.CAP))
        else:
            coding(source, output, arm, manifest, result, lambda key, ids:
                   gate.VLLM(f"{gate2.MANIFEST_SHA}:gate/2:coding:{key}").complete(ids, gate2.CAP)["token_ids"])
        result["status"] = "complete"
    except (OSError, ValueError, KeyError, TypeError, subprocess.SubprocessError) as exc:
        result["error"] = str(exc)
        raise
    finally:
        result["utc_end"] = gate.stamp()
        gate.write(path, result)


def main():
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=("preflight", "ready", "snapshot", "restore", "control", "q8",
                                           "nvfp4", "qualified"))
    parser.add_argument("source", type=Path)
    parser.add_argument("output", type=Path)
    parser.add_argument("control_weights", type=Path)
    args = parser.parse_args()
    if args.output.resolve() == args.source.resolve():
        parser.error("gate/2 requires a separate output directory")
    if args.action == "preflight":
        preflight(args.source, args.output, args.control_weights)
    elif args.action in ("ready", "snapshot", "restore", "qualified"):
        gate2.pinned(args.source / "manifest.json", gate2.MANIFEST_SHA)
        manifest = gate.read(args.source / "manifest.json")
        if args.action == "qualified":
            q8 = gate2.coding_summary(args.output, "q8", manifest)
            print(json.dumps(q8 is not None and q8["passed"] == len(gate.TASKS)))
        else:
            if args.action == "ready":
                evidence = gate.read(args.output / "preflight.json")
                if (evidence["control_path"] != str(args.control_weights)
                    or evidence["control"] != gate2.CONTROL_SHA
                    or args.control_weights.stat().st_size != gate2.CONTROL_BYTES):
                    raise ValueError("run preflight on the pinned control before opening the window")
                gate2.pinned(args.output / "reference-gate2", evidence["adapter_sha256"])
            if args.action == "restore":
                runtime.restore()
            print(json.dumps(stack(manifest)))
    else:
        collect(args.source, args.output, args.action, args.control_weights)


if __name__ == "__main__":
    main()
