"""Collect and score fixture v2 in the authorized workbench window."""
import argparse
from dataclasses import asdict
import json
import os
from pathlib import Path

from detector import EOS
from sampled import NVFP4, MANIFEST_SHA, completion, fixture, nvfp4_request, nvfp4_tokens, q8_request, slots
from score import score
from preflight import JAIL, MODEL_DIR, Q8_WEIGHTS, SOURCE
from verify_fixture import HERE, gate, pin
import runtime
from gate2_run import adapter, stack, stop_if_requested
from gate3_coding import idle_stack
from offline import Interpreter


def q8_frozen(output):
    path = output / "q8.json"
    if not (output / "q8.json.sha256").exists():
        return None
    digest = (output / "q8.json.sha256").read_text().strip()
    pin(path, digest)
    if path.stat().st_mode & 0o222:
        raise ValueError("Q8 evidence is writable")
    return digest


def result(output, manifest, *, save=False):
    digest = q8_frozen(output)
    q8_path = output / "q8.json"
    q8 = gate.read(q8_path) if q8_path.exists() else None
    nvfp4_path = output / "nvfp4.json"
    nvfp4 = gate.read(nvfp4_path) if nvfp4_path.exists() else None
    if q8 and q8["status"] == "complete" and digest is None:
        raise ValueError("completed Q8 evidence was not frozen")
    if nvfp4 and (digest is None or nvfp4["q8_sha256"] != digest):
        raise ValueError("NVFP4 does not name the pinned Q8 evidence")
    summary = score(manifest, q8, nvfp4) | {"manifest_sha256": MANIFEST_SHA, "q8_sha256": digest,
                                          "nvfp4_sha256": gate.sha(nvfp4_path) if nvfp4 else None}
    if save:
        gate.write(output / "result.json", summary)
    return summary


def qualified(summary):
    q8 = summary["q8"] or {}
    bars = q8.get("bars")
    return bool(bars) and all(bars.values())


def adjudicate(attempt, tokens, tokenizer, interpreter, task, record):
    classification = completion(tokens)
    attempt.update(detector=asdict(classification), text=tokenizer.decode(tokens, skip_special_tokens=False),
                   passed=False, source=None, interpreter=None)
    if classification.kind != "complete":
        return
    final = tokenizer.decode(tokens[:-1], skip_special_tokens=False)
    try:
        attempt["source"] = gate.parse_function(final, record["function"])
    except (ValueError, SyntaxError) as exc:
        attempt["parser_error"] = str(exc)
        return
    test = HERE / "tests" / f"{task}.py"
    pin(test, record["test_sha256"])
    run = interpreter.check(attempt["source"], test.read_text(), record["function"])
    attempt.update(passed=run["passed"], interpreter=run)


def collect(output, manifest, preflight, preflight_sha, arm, request):
    tokenizer = gate.load_tokenizer(MODEL_DIR)
    interpreter = Interpreter(JAIL)
    path = output / f"{arm}.json"
    with path.open("x"):
        pass
    evidence = {"arm": arm, "main_commit": preflight["main_commit"], "manifest_sha256": MANIFEST_SHA,
                "preflight_sha256": preflight_sha, "utc_start": gate.stamp(), "status": "incomplete",
                "attempts": []}
    if arm == "nvfp4":
        evidence["q8_sha256"] = q8_frozen(output)
    else:
        evidence["adapter_sha256"] = preflight["q8"]["adapter_sha256"]
    gate.write(path, evidence)
    try:
        for task, seed, record in slots(manifest):
            stop_if_requested(output)
            ids = record["ids"]
            payload = (q8_request(ids, seed) if arm == "q8" else nvfp4_request(manifest, task, seed, ids))
            attempt = {"task": task, "seed": seed, "test_sha256": record["test_sha256"], "request": payload,
                       "utc_start": gate.stamp(), "status": "started"}
            evidence["attempts"].append(attempt)
            gate.write(path, evidence)
            print(f"{attempt['utc_start']} {arm} {task} seed {seed}", flush=True)
            try:
                reply = request(payload)
                attempt["engine_reply"] = reply
                tokens = reply["tokens"] if arm == "q8" else nvfp4_tokens(reply, ids)
                attempt.update(tokens=tokens, eos_retained=bool(tokens and tokens[-1] == EOS),
                               token_count=len(tokens))
                adjudicate(attempt, tokens, tokenizer, interpreter, task, record)
                attempt["status"] = "complete"
            except Exception as exc:
                attempt.update(status="invalid", error=f"{type(exc).__name__}: {exc}")
                raise
            finally:
                attempt["utc_end"] = gate.stamp()
                gate.write(path, evidence)
            print(f"{attempt['utc_end']} {arm} {task} seed {seed} {attempt['token_count']} tokens "
                  f"{attempt['detector']['kind']} passed={attempt['passed']}", flush=True)
        evidence["status"] = "complete"
    finally:
        evidence["utc_end"] = gate.stamp()
        gate.write(path, evidence)
    if arm == "q8":
        path.chmod(0o400)
        with (output / "q8.json.sha256").open("x") as digest:
            digest.write(gate.sha(path) + "\n")


def main():
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=("ready", "snapshot", "restore", "q8", "q8-qualified", "nvfp4", "score"))
    parser.add_argument("output", type=Path)
    parser.add_argument("preflight_sha")
    args = parser.parse_args()
    output = args.output.resolve()
    if output.parent != Path("/models/results") or not output.name.startswith("w53-fixture-v2."):
        parser.error("use a private W53 results directory on the workbench")
    manifest = fixture()
    pin(output / "preflight.json", args.preflight_sha)
    preflight = gate.read(output / "preflight.json")
    pin(SOURCE / "manifest.json", manifest["prior_manifest_sha256"])
    baseline = gate.read(SOURCE / "manifest.json")
    if args.action == "ready":
        pin(output / "reference-sampled", preflight["q8"]["adapter_sha256"])
        stop_if_requested(output)
        state = idle_stack(baseline)
        with (output / "window-entry.json").open("x"):
            pass
        gate.write(output / "window-entry.json", {"utc": gate.stamp(), "stack": state,
                                                "preflight_sha256": args.preflight_sha})
        print(json.dumps(state))
    elif args.action in ("snapshot", "restore"):
        if args.action == "restore":
            runtime.restore()
        state = stack(baseline)
        gate.write(output / "last-snapshot.json", {"utc": gate.stamp(), "stack": state})
        print(json.dumps(state))
    elif args.action in ("q8-qualified", "score"):
        summary = result(output, manifest, save=args.action == "score")
        if args.action == "q8-qualified":
            print(json.dumps(qualified(summary)))
        else:
            print(json.dumps(summary))
    else:
        pin(MODEL_DIR / "tokenizer.json", manifest["model_files_sha256"]["tokenizer.json"])
        if gate.read(output / "window-entry.json")["preflight_sha256"] != args.preflight_sha:
            raise ValueError("run guarded window entry before collection")
        stop_if_requested(output)
        if (output / f"{args.action}.json").exists():
            raise ValueError(f"{args.action} has already started")
        if args.action == "q8":
            pin(output / "reference-sampled", preflight["q8"]["adapter_sha256"])
            with adapter(output, "q8", Q8_WEIGHTS, binary="reference-sampled") as engine:
                def request(payload):
                    engine.stdin.write(payload)
                    engine.stdin.flush()
                    return gate.get_reply(engine)
                collect(output, manifest, preflight, args.preflight_sha, "q8", request)
        else:
            if not qualified(result(output, manifest)):
                raise ValueError("Q8 must qualify before NVFP4 collection")
            idle_stack(baseline)
            collect(output, manifest, preflight, args.preflight_sha, "nvfp4", NVFP4().complete)


if __name__ == "__main__":
    main()
