#!/usr/bin/env python3
"""RFC-0058 D DSpark check: emitted greedy token IDs against the non-speculative target.

`baseline` is the precondition. It reruns W48's five greedy coding prompts on the frozen
launch and requires an exact match with W48's saved rows. `speculative` refuses to send
a request unless that held, then collects the same five prompts on the DSpark arm and
compares token by token up to and including the first difference.
"""
import argparse
import json
import os
from pathlib import Path
import secrets
import sys

ROOT = Path("/models/results/w38-preflight.lhzNDQ")
SOURCE = ROOT / "inkling-equivalence-1"
W48 = ROOT / "inkling-equivalence-3" / "nvfp4-coding.json"
W48_SHA = "ca9406d5d6a32ee475ffe57a8a9e160afd0878b50bc2f118bde142ebdf143b01"
W48_TOKENS = 19760
SLOTS = ("intervals", "csv", "dependencies", "splice", "cents")
CAP = 8192
ARM = "dspark"


def first_difference(target, emitted):
    """Index of the first position where the sequences differ; None when they are identical."""
    for index, (left, right) in enumerate(zip(target, emitted)):
        if left != right:
            return index
    return None if len(target) == len(emitted) else min(len(target), len(emitted))


def compare(target, emitted):
    index = first_difference(target, emitted)
    row = {"match": index is None, "first_difference": index, "target_tokens": len(target),
           "emitted_tokens": len(emitted), "compared_positions": len(target) if index is None else index + 1}
    if index is not None:
        row["target_token"] = target[index] if index < len(target) else None
        row["emitted_token"] = emitted[index] if index < len(emitted) else None
    return row


def verdict(rows, slots=SLOTS):
    """Any difference on any prompt fails the check; a missing prompt leaves it incomplete."""
    if tuple(rows) != tuple(slots) or any("match" not in row for row in rows.values()):
        return "incomplete"
    return "pass" if all(row["match"] for row in rows.values()) else "fail"


def salt(side, key):
    # vLLM rejects slashes and at signs in a cache salt; a fresh nonce makes the request cold.
    return f"d-greedy:{side}:{key}:{secrets.token_hex(12)}"


def w48_targets(cap=CAP):
    import gate
    import gate2
    gate2.pinned(W48, W48_SHA)
    rows = gate.read(W48)
    if rows["status"] != "complete" or rows["cap"] != cap or tuple(rows["coding"]) != SLOTS:
        raise ValueError("W48's greedy rows are not the five complete slots at the 8,192 cap")
    targets = {key: rows["coding"][key]["tokens"] for key in SLOTS}
    if sum(map(len, targets.values())) != W48_TOKENS:
        raise ValueError("W48's greedy rows do not hold 19,760 tokens")
    return targets


def collect(output, side, complete, targets, prompts, cap=CAP):
    """One cold attempt per prompt in the frozen order, saved after every request."""
    import gate
    path = output / f"greedy-{side}.json"
    with path.open("x"):
        pass
    result = {"side": side, "cap": cap, "w48_sha256": W48_SHA, "utc_start": gate.stamp(),
              "status": "incomplete", "prompts": {}}
    gate.write(path, result)
    try:
        for key in SLOTS:
            if (output / "operator-stop").exists():
                raise ValueError("operator stopped the window at a request boundary")
            row = {"cache_salt": salt(side, key), "utc_start": gate.stamp()}
            result["prompts"][key] = row
            gate.write(path, result)
            choice = complete(row["cache_salt"], prompts[key], cap)
            row.update(compare(targets[key], choice["token_ids"]), tokens=choice["token_ids"],
                       finish_reason=choice["finish_reason"], utc_end=gate.stamp())
            gate.write(path, result)
            print(f"{row['utc_end']} {side} {key} {row['emitted_tokens']} tokens match={row['match']} "
                  f"first_difference={row['first_difference']}", flush=True)
        result["status"] = "complete"
    finally:
        result["verdict"] = verdict(result["prompts"])
        result["utc_end"] = gate.stamp()
        gate.write(path, result)
    return result


def require_baseline(output):
    """Lead ruling 6: without a frozen launch that reproduces W48, no DSpark request is sent."""
    path = output / "greedy-baseline.json"
    baseline = json.loads(path.read_text()) if path.exists() else {}
    if baseline.get("reproduced") is not True or baseline.get("status") != "complete":
        raise ValueError("the frozen launch did not reproduce W48's greedy rows: no DSpark request is sent")
    return baseline


def main():
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=("baseline", "speculative"))
    parser.add_argument("output", type=Path)
    args = parser.parse_args()
    import gate
    import gate2
    from gate3_coding import idle_stack
    import arm_runtime
    gate2.pinned(SOURCE / "manifest.json", gate2.MANIFEST_SHA)
    manifest = gate.read(SOURCE / "manifest.json")
    prompts = {key: manifest["coding"][key]["ids"] for key in SLOTS}
    targets = w48_targets()

    def complete(cache_salt, ids, cap):
        return gate.VLLM(cache_salt).complete(ids, cap)

    if args.action == "baseline":
        idle_stack(manifest)
        result = collect(args.output, "baseline", complete, targets, prompts)
        result["reproduced"] = result["verdict"] == "pass"
        gate.write(args.output / "greedy-baseline.json", result)
        print(f"baseline reproduces W48: {result['reproduced']}", flush=True)
        return 0 if result["reproduced"] else 1
    require_baseline(args.output)
    arm_runtime.idle_arm_stack(manifest, arm_runtime.load_arm(ARM))
    result = collect(args.output, "speculative", complete, targets, prompts)
    print(f"DSpark greedy token-ID match: {result['verdict']}", flush=True)
    return 0 if result["verdict"] == "pass" else 1


if __name__ == "__main__":
    sys.exit(main())
