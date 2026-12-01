#!/usr/bin/env python3
"""Rescore the frozen RFC-0058 rows using gate/3 inside gpu-workbench."""
import argparse
import math
import os
from pathlib import Path
import sys

import gate
import gate2
from gate2_run import stack

VERSION = "gate/3"
SPEC_COMMIT = "8acc87ab877897006513784421a6544529597e39"
TAU = 1e-6
TAUS = (1e-9, TAU, 1e-4)
MAX_RECORDED_MASS = 1 + 1e-5
CONTROL_ROWS_SHA = "1db75ce8d1618672e4bda9613bf80ea069b7f40128bcce73507ef8ddee2f3ca1"


def distribution(logprobs, tau):
    """Return normalized log probabilities and the raw residual."""
    if len(logprobs) != 5 or any(
        lp != -math.inf and (type(lp) not in (int, float) or not math.isfinite(lp) or lp > 0)
        for lp in logprobs
    ):
        raise ValueError("invalid recorded log probabilities")
    mass = math.fsum(map(math.exp, logprobs))
    if mass > MAX_RECORDED_MASS:
        raise ValueError(f"recorded mass {mass:.17g} exceeds {MAX_RECORDED_MASS}")
    residual = gate2.residual(logprobs)
    tail = max(residual, tau)
    log_total = math.log(math.fsum((mass, tail)))
    return tuple(lp - log_total for lp in (*logprobs, math.log(tail))), residual


def coarse_kl(reference, comparison, tau):
    ref, ref_tail = distribution(reference, tau)
    comp, comp_tail = distribution(comparison, tau)
    # Keep the comparison in log space so tiny positive mass stays distinct
    # from a zero reference-token bin on the comparison side.
    value = math.fsum(math.exp(p) * (p - q) if q != -math.inf else math.inf
                      for p, q in zip(ref, comp, strict=True) if p != -math.inf)
    return (max(0.0, value) if math.isfinite(value) else math.inf), ref_tail, comp_tail


def logprob(value):
    return -math.inf if value == "-inf" else value


def score_prompt(key, reference, comparison, tau):
    if not 1 <= len(reference) <= gate.STEPS or (
        len(reference) < gate.STEPS and reference[-1]["argmax"] != gate.EOS
    ) or any(row["argmax"] == gate.EOS for row in reference[:-1]):
        raise ValueError(f"{key}: invalid reference continuation")
    if len(reference) != len(comparison):
        raise ValueError(f"{key}: missing matched positions")
    positions = []
    for number, (ref, comp) in enumerate(zip(reference, comparison, strict=True), 1):
        ids, recorded = zip(*ref["top5"])
        if (len(ids) != 5 or len(set(ids)) != 5 or ref["argmax"] != ids[0]
            or any(type(token) is not int or token < 0 for token in ids)
            or set(comp["logprobs"]) != {str(token) for token in ids}
            or type(comp["argmax"]) is not int or comp["argmax"] < 0):
            raise ValueError(f"{key}/{number}: missing required IDs or invalid argmax")
        ref_logprobs = tuple(map(logprob, recorded))
        comp_logprobs = tuple(logprob(comp["logprobs"][str(token)]) for token in ids)
        position = {"prompt": key, "position": number, "reference_ids": ids,
                    "reference_argmax": ref["argmax"], "argmax": comp["argmax"]}
        try:
            value, ref_tail, comp_tail = coarse_kl(ref_logprobs, comp_logprobs, tau)
            position.update(kl_nats=value, reference_residual=ref_tail, comparison_residual=comp_tail)
        except ValueError as exc:
            position.update(kl_nats=math.inf, invalid=str(exc))
        positions.append(position)
    return positions


HIGH_RESIDUAL_BAR = 0.25


def summarize(positions, tau):
    both_floored = 0
    comparison_only = []
    invalid = []
    max_ref_residual = 0.0
    high_residual = 0
    for row in positions:
        if "invalid" in row:
            invalid.append(row)
        else:
            ref_res = row["reference_residual"]
            if ref_res > max_ref_residual:
                max_ref_residual = ref_res
            if ref_res > HIGH_RESIDUAL_BAR:
                high_residual += 1
            if row["comparison_residual"] < tau:
                if ref_res < tau:
                    both_floored += 1
                else:
                    comparison_only.append(ref_res)
    return gate2.summary(positions) | {
        "both_floored": both_floored,
        "comparison_only_floored": len(comparison_only),
        "largest_reference_residual_comparison_only": max(comparison_only, default=None),
        "max_reference_residual": max_ref_residual,
        "high_residual_positions": high_residual,
        "invalid_positions": invalid,
    }


def flip_groups(tables):
    return [group for group in gate.GROUPS
            if len({table["groups"][group]["pass"] for table in tables}) > 1]


def score(reference, candidate, control):
    tables = []
    for tau in TAUS:
        groups = {}
        for group, keys in gate.GROUPS.items():
            totals = {
                name: summarize([position for key in keys for position in score_prompt(
                    key, reference["prompts"][key], arm["prompts"][key], tau)], tau)
                for name, arm in (("candidate", candidate), ("control", control))
            }
            rules = gate2.group_rules(totals["candidate"], totals["control"])
            groups[group] = totals | {"rules": rules, "pass": all(rules.values())}
        tables.append({"tau": tau, "groups": groups, "pass": all(row["pass"] for row in groups.values())})
    primary = next(table for table in tables if table["tau"] == TAU)
    return {"numerical_pass": primary["pass"], "primary_tau": TAU, "tables": tables,
            "verdict_flip": len({table["pass"] for table in tables}) > 1,
            "group_verdict_flips": flip_groups(tables)}


def arm_rows(manifest, candidate_path, snapshot_path):
    """Rows collected on a declared D arm, bound to the snapshot of the launch that produced them."""
    snapshot = gate.read(snapshot_path)
    candidate = gate.read(candidate_path)
    gate2.check_arm("candidate", candidate, manifest["prompts"])
    required = ("arm", "field", "baseline", "candidate", "class", "arm_file_sha256", "invocation",
                "process_argv", "effective_config_sha256", "kv_capacity")
    if any(not snapshot.get(key) for key in required) or snapshot.get("booted") is False:
        raise ValueError("the arm snapshot does not describe a booted, declared arm")
    return candidate, {
        "name": snapshot["arm"], "field": snapshot["field"], "baseline": snapshot["baseline"],
        "candidate": snapshot["candidate"], "class": snapshot["class"],
        "arm_file_sha256": snapshot["arm_file_sha256"], "invocation": snapshot["invocation"],
        "effective_config_sha256": snapshot["effective_config_sha256"],
        "snapshot_sha256": gate.sha(snapshot_path), "candidate_rows_sha256": gate.sha(candidate_path),
    }, snapshot


def run(source, previous, output, arm_candidate=None, arm_snapshot=None):
    if any(output.resolve().is_relative_to(path.resolve()) for path in (source, previous)):
        raise ValueError("gate/3 requires a separate evidence directory")
    if (output / "numerical.json").exists() or (output / "preflight.json").exists():
        raise ValueError("gate/3 evidence already exists")
    if (arm_candidate is None) != (arm_snapshot is None):
        raise ValueError("arm rows are scored only together with the arm snapshot")
    manifest, reference, candidate = gate2.frozen(source)
    arm = None
    candidate_sha = gate2.CANDIDATE_SHA
    if arm_candidate is None:
        state = stack(manifest)
    else:
        # The reference, the Q4 control, the formula and the bars stay frozen; only the candidate rows change.
        candidate, arm, state = arm_rows(manifest, arm_candidate, arm_snapshot)
        candidate_sha = arm["candidate_rows_sha256"]
    stack_path = output / "preflight.json"
    gate.write(stack_path, {"utc": gate.stamp(), "stack": state})
    control_path = previous / "control.json"
    gate2.pinned(control_path, CONTROL_ROWS_SHA)
    control = gate.read(control_path)
    gate2.check_arm("control", control, manifest["prompts"])
    if control["weights_sha256"] != gate2.CONTROL_SHA:
        raise ValueError("control rows have the wrong GGUF digest")
    result = score(reference, candidate, control) | {
        "gate": VERSION, "spec_commit": SPEC_COMMIT, "max_recorded_mass": MAX_RECORDED_MASS,
        "manifest_sha256": gate2.MANIFEST_SHA, "reference_sha256": gate2.REFERENCE_SHA,
        "candidate_sha256": candidate_sha, "control_sha256": CONTROL_ROWS_SHA,
        "control_gguf_sha256": gate2.CONTROL_SHA, "preflight_sha256": gate.sha(stack_path),
        "settings": {"min_top1": gate2.MIN_TOP1, "margin_nats": gate2.MARGIN,
                     "ceiling_nats": gate2.CEILING, "p95": "nearest rank"},
    }
    if arm:
        result |= {"arm": arm, "frozen_candidate_sha256": gate2.CANDIDATE_SHA}
    gate.write(output / "numerical.json", gate2.json_values(result))
    label = f"{VERSION} (a)" + (f" on arm {arm['name']}" if arm else "")
    print(f"{label}: {'pass' if result['numerical_pass'] else 'fail'}", flush=True)
    return 0 if result["numerical_pass"] else 1


def main():
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("source", type=Path, help="frozen gate/1 evidence")
    parser.add_argument("previous", type=Path, help="frozen gate/2 evidence")
    parser.add_argument("output", type=Path, help="separate private gate/3 directory")
    parser.add_argument("--arm-candidate", type=Path, help="candidate rows collected on a declared D arm")
    parser.add_argument("--arm-snapshot", type=Path, help="the arm snapshot those rows were collected under")
    args = parser.parse_args()
    return run(args.source, args.previous, args.output, args.arm_candidate, args.arm_snapshot)


if __name__ == "__main__":
    sys.exit(main())
