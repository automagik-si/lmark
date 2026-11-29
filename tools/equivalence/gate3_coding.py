#!/usr/bin/env python3
"""Collect one NVFP4 attempt per frozen gate/3 coding task in gpu-workbench."""
import argparse
import json
import os
from pathlib import Path

import gate
import gate2
import gate3
import runtime
from gate2_run import MODEL_DIR, coding_result, stack, stop_if_requested
from offline import Interpreter

QUALIFIED = ("intervals", "csv", "dependencies", "splice")
SLOTS = (*QUALIFIED, "cents")
Q8_CODING_SHA = "3e5a9656efccaa404ef4c04e82933b27c6c5cdf762d524a54b056f9871caae4b"
IDLE = {"running": 0.0, "waiting": 0.0}


def idle_stack(manifest):
    state = stack(manifest)
    if state["queue"] != IDLE:
        raise ValueError(f"serve-agent queue is busy: {state['queue']}")
    unit = runtime.shell("systemctl", "show", runtime.UNIT, "-p", "ControlGroup", "--value")
    pids = runtime.shell("nvidia-smi", "--query-compute-apps=pid", "--format=csv,noheader").split()
    if not unit or not pids or any(
        f"0::{unit}" not in (Path("/proc") / pid / "cgroup").read_text().splitlines() for pid in set(pids)
    ):
        raise ValueError("GPU compute processes do not belong exclusively to serve-agent")
    return state


def ready(source, output, manifest):
    numerical = gate.read(output / "numerical.json")
    if (numerical["gate"] != gate3.VERSION or numerical["spec_commit"] != gate3.SPEC_COMMIT
        or numerical["manifest_sha256"] != gate2.MANIFEST_SHA or numerical["primary_tau"] != gate3.TAU
        or numerical["numerical_pass"] is not True):
        raise ValueError("gate/3 numerical pass is required")
    gate2.pinned(output / "preflight.json", numerical["preflight_sha256"])
    audit = gate.read(output / "cents-audit.json")
    previous = source.parent / "inkling-equivalence-2"
    gate2.pinned(previous / "q8-coding.json", Q8_CODING_SHA)
    q8 = gate2.coding_summary(previous, "q8", manifest)["tasks"]
    if (audit["gate"] != gate3.VERSION or audit["q8_coding_sha256"] != Q8_CODING_SHA
        or audit["cents_diagnosis"] != "repeating reasoning before any final answer"
        or {key for key, row in q8.items() if row["passed"]} != set(QUALIFIED)
        or q8["cents"]["tokens"] != gate2.CAP or q8["cents"]["failure"] != "completion hit the output cap"):
        raise ValueError("the frozen Q8 audit must qualify the four coding tasks")
    gate2.pinned(MODEL_DIR / "tokenizer.json", manifest["tokenizer"]["file_sha256"])
    gate2.pinned(MODEL_DIR / "chat_template.jinja", manifest["tokenizer"]["template_sha256"])
    for key, record in manifest["coding"].items():
        gate2.pinned(gate.HERE / "tests" / f"{key}.py", record["test_sha256"])
    interpreter_version = Interpreter(source.parent / "offline-root").verify()
    state = idle_stack(manifest)
    stop_if_requested(output)
    path = output / "window-entry.json"
    with path.open("x"):
        pass
    gate.write(path, {"utc": gate.stamp(), "stack": state, "interpreter": interpreter_version,
                      "numerical_sha256": gate.sha(output / "numerical.json"),
                      "cents_audit_sha256": gate.sha(output / "cents-audit.json")})
    return state


def collect(source, output, manifest, key):
    if not (output / "window-entry.json").is_file():
        raise ValueError("the guarded coding window must be opened first")
    path = output / "nvfp4-coding.json"
    if key == SLOTS[0]:
        with path.open("x"):
            pass
        result = {"gate": gate3.VERSION, "arm": "nvfp4", "status": "incomplete", "utc_start": gate.stamp(),
                  "manifest_sha256": gate2.MANIFEST_SHA, "cap": gate2.CAP, "coding": {}}
    else:
        result = gate.read(path)
    if (result["status"] != "incomplete" or tuple(result["coding"]) != SLOTS[:SLOTS.index(key)]
        or any(row["attempt_status"] != "complete" for row in result["coding"].values())):
        raise ValueError("each coding slot permits one attempt in the frozen order")
    interpreter = Interpreter(source.parent / "offline-root")
    tokenizer = gate.load_tokenizer(MODEL_DIR)
    idle_stack(manifest)
    stop_if_requested(output)
    record = manifest["coding"][key]
    attempt = {"utc_start": gate.stamp(), "attempt_status": "started", "qualified": key in QUALIFIED}
    result["coding"][key] = attempt
    gate.write(path, result)
    try:
        choice = gate.VLLM(f"{gate2.MANIFEST_SHA}:gate-3:coding:{key}").complete(record["ids"], gate2.CAP)
        attempt.update(coding_result(interpreter, tokenizer, record, key, choice["token_ids"]),
                       finish_reason=choice["finish_reason"], attempt_status="complete")
        if key == "cents":
            result.update(status="complete", utc_end=gate.stamp(),
                          qualified_passes=sum(result["coding"][task]["passed"] for task in QUALIFIED))
            result["verdict"] = "pass" if result["qualified_passes"] == len(QUALIFIED) else "differs"
    except Exception as exc:
        attempt["error"] = str(exc)
        raise
    finally:
        attempt["utc_end"] = gate.stamp()
        gate.write(path, result)
    print(json.dumps({field: attempt.get(field) for field in
                     ("passed", "failure", "exit_status", "utc_start", "utc_end", "finish_reason")}
                     | {"task": key, "tokens": len(attempt["tokens"])}))


def main():
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=("ready", "snapshot", "restore", *SLOTS))
    parser.add_argument("source", type=Path)
    parser.add_argument("output", type=Path)
    args = parser.parse_args()
    if args.output != args.source.parent / "inkling-equivalence-3" or (
        args.output.resolve() != args.output
    ):
        parser.error("gate/3 requires its separate workbench directory")
    gate2.pinned(args.source / "manifest.json", gate2.MANIFEST_SHA)
    manifest = gate.read(args.source / "manifest.json")
    if args.action == "ready":
        print(json.dumps(ready(args.source, args.output, manifest)))
    elif args.action == "restore":
        runtime.restore()
        print(json.dumps(stack(manifest)))
    elif args.action == "snapshot":
        print(json.dumps(stack(manifest)))
    else:
        collect(args.source, args.output, manifest, args.action)


if __name__ == "__main__":
    main()
