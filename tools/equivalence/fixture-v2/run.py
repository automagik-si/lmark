"""Collect and score fixture v2 in the authorized workbench window."""
import argparse
from dataclasses import asdict
import json
import os
from pathlib import Path

from detector import EOS
from sampled import NVFP4, MANIFEST_SHA, completion, fixture, nvfp4_request, nvfp4_tokens, q8_request, slots
from score import frozen_q8, score
from preflight import JAIL, MODEL_DIR, Q8_WEIGHTS, SOURCE
from verify_fixture import HERE, gate, pin
import runtime
from gate2_run import adapter, stack, stop_if_requested
from gate3_coding import idle_stack
from offline import Interpreter
import arm_runtime

W53 = Path("/models/results/w53-fixture-v2.UX0YZW")
W53_PREFLIGHT_SHA = "3a4408beec2aab4d3ddc4e99cd74885de0ee1047957d36f93fc7e398b9095687"


def arm_of(output):
    """The declared D arm an output directory belongs to, or None for the W53 collection."""
    if output.parent == Path("/models/results") and output.name.startswith("w53-fixture-v2."):
        return None
    window = output.parent
    if (output.name != "fixture-v2" or window.parent != Path("/models/results")
            or not window.name.startswith("d-") or "." not in window.name):
        raise ValueError("use a W53 results directory or <d-ARM.id>/fixture-v2 on the workbench")
    name = window.name.split(".", 1)[0].removeprefix("d-")
    if name == "probe":
        raise ValueError("the probe window collects no fixture-v2 slots")
    return arm_runtime.load_arm(name)


def seed(output, preflight_sha):
    """Give an arm directory the frozen W53 preflight and Q8 arm, both checked against their digests."""
    if preflight_sha != W53_PREFLIGHT_SHA:
        raise ValueError("an arm reuses the W53 preflight and its 40 verified requests")
    pin(W53 / "preflight.json", preflight_sha)
    digest = frozen_q8((W53 / "q8.json.sha256").read_text().strip())
    pin(W53 / "q8.json", digest)
    output.mkdir(mode=0o700)
    for name, mode in (("preflight.json", 0o400), ("q8.json", 0o400), ("q8.json.sha256", 0o400)):
        target = output / name
        with target.open("xb") as copy:
            copy.write((W53 / name).read_bytes())
        target.chmod(mode)
    pin(output / "q8.json", digest)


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
    if nvfp4 and "d_arm" in nvfp4:
        summary["d_arm"] = nvfp4["d_arm"]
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


def collect(output, manifest, preflight, preflight_sha, arm, request, d_arm=None):
    tokenizer = gate.load_tokenizer(MODEL_DIR)
    interpreter = Interpreter(JAIL)
    path = output / f"{arm}.json"
    with path.open("x"):
        pass
    evidence = {"arm": arm, "main_commit": preflight["main_commit"], "manifest_sha256": MANIFEST_SHA,
                "preflight_sha256": preflight_sha, "utc_start": gate.stamp(), "status": "incomplete",
                "attempts": []}
    if d_arm:
        # The candidate is still NVFP4; d_arm names the one serving field that differs from the frozen launch.
        evidence["d_arm"] = d_arm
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
    parser.add_argument("action", choices=("seed", "ready", "snapshot", "restore", "q8", "q8-qualified", "nvfp4",
                                           "score"))
    parser.add_argument("output", type=Path)
    parser.add_argument("preflight_sha")
    args = parser.parse_args()
    output = args.output.resolve()
    try:
        arm = arm_of(output)
    except ValueError as exc:
        parser.error(str(exc))
    if arm is None and args.action == "seed" or arm and args.action in ("q8", "restore"):
        parser.error("an arm seeds the frozen Q8 arm and never collects Q8; the window tool restores the engine")
    if args.action == "seed":
        seed(output, args.preflight_sha)
        print(json.dumps({"seeded": str(output), "preflight_sha256": args.preflight_sha}))
        return
    manifest = fixture()
    pin(output / "preflight.json", args.preflight_sha)
    preflight = gate.read(output / "preflight.json")
    pin(SOURCE / "manifest.json", manifest["prior_manifest_sha256"])
    baseline = gate.read(SOURCE / "manifest.json")
    if arm:
        # The arm's declared delta is the only accepted difference from the gate/1 stack.
        frozen_q8(q8_frozen(output))
        d_arm = {key: arm[key] for key in ("arm", "field", "baseline", "candidate", "class", "arm_file_sha256")}

        def live_stack():
            return arm_runtime.arm_stack(baseline, arm)

        def idle():
            return arm_runtime.idle_arm_stack(baseline, arm)
    else:
        d_arm = None

        def live_stack():
            return stack(baseline)

        def idle():
            return idle_stack(baseline)
    if args.action == "ready":
        if not arm:
            pin(output / "reference-sampled", preflight["q8"]["adapter_sha256"])
        stop_if_requested(output)
        state = idle()
        with (output / "window-entry.json").open("x"):
            pass
        gate.write(output / "window-entry.json", {"utc": gate.stamp(), "stack": state,
                                                "preflight_sha256": args.preflight_sha})
        print(json.dumps(state))
    elif args.action in ("snapshot", "restore"):
        if args.action == "restore":
            runtime.restore()
        state = live_stack()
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
            idle()
            collect(output, manifest, preflight, args.preflight_sha, "nvfp4", NVFP4().complete, d_arm)


if __name__ == "__main__":
    main()
