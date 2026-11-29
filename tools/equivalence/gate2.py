#!/usr/bin/env python3
"""Score RFC-0058 gate/2 from frozen gate/1 rows and a fresh control."""
import argparse
import math
import os
from pathlib import Path
import sys

from gate import GROUPS, TASKS, finite, load_manifest, read, sha, validate_reference, write

VERSION = "gate/2"
SPEC_COMMIT = "6cf8e28"
MANIFEST_SHA = "7f87b072411efbd053f5bd234ef67f689ab7c954ce740429135c6348763ae311"
REFERENCE_SHA = "1481a82dfbeb6b7c6308e27d5b38b6e524c32a2c3d2731c16a7412e7c1b586ed"
CANDIDATE_SHA = "7b088249b3defa439b39f02b230cef53917a118b182cc6e3e68a653c312583d6"
CONTROL_NAME = "Inkling-2-Mini-UD-Q4_K_M.gguf"
CONTROL_REVISION = "8078d149"
CONTROL_BYTES = 16_610_544_608
CONTROL_SHA = "78fcedcf93c5d1bfe83e225513b71392bb52259be0eaa5f8899c856a2e5834ae"
CAP = 8192
MIN_TOP1 = 0.90
MARGIN = 0.02
CEILING = 0.10


def pinned(path, expected):
    actual = sha(path)
    if actual != expected:
        raise ValueError(f"{path.name}: expected SHA-256 {expected}, got {actual}")
    return actual


def frozen(directory):
    pinned(directory / "manifest.json", MANIFEST_SHA)
    pinned(directory / "reference.json", REFERENCE_SHA)
    pinned(directory / "candidate.json", CANDIDATE_SHA)
    _, manifest = load_manifest(directory)
    reference = read(directory / "reference.json")
    candidate = read(directory / "candidate.json")
    for name, arm in (("reference", reference), ("candidate", candidate)):
        check_arm(name, arm, manifest["prompts"])
    return manifest, reference, candidate


def check_arm(name, arm, prompts):
    if (arm["arm"] != name or arm["status"] != "complete"
        or arm["manifest_sha256"] != MANIFEST_SHA or set(arm["prompts"]) != set(prompts)):
        raise ValueError(f"{name}: incomplete arm or wrong frozen fixture")


def residual(logprobs):
    # Subtract the largest bin with expm1 to preserve a small positive tail.
    largest, *rest = sorted(logprobs, reverse=True)
    return max(0.0, -math.expm1(largest) - math.fsum(map(math.exp, rest)))


def coarse_kl(reference, comparison):
    """Return KL(reference || comparison) across five matched IDs and the residual."""
    terms = []
    for ref_lp, comp_lp in zip(reference, comparison, strict=True):
        if ref_lp == -math.inf:
            continue
        if comp_lp == -math.inf:
            return math.inf
        terms.append(math.exp(ref_lp) * (ref_lp - comp_lp))
    ref_tail = residual(reference)
    if ref_tail:
        comp_tail = residual(comparison)
        if not comp_tail:
            return math.inf
        terms.append(ref_tail * (math.log(ref_tail) - math.log(comp_tail)))
    return max(0.0, math.fsum(terms))


def score_prompt(key, reference, comparison):
    validate_reference(reference)
    if len(reference) != len(comparison):
        raise ValueError(f"{key}: missing matched positions")
    positions = []
    for number, (ref, comp) in enumerate(zip(reference, comparison, strict=True), 1):
        ids, ref_logprobs = zip(*ref["top5"])
        if (set(comp["logprobs"]) != {str(token) for token in ids}
            or type(comp["argmax"]) is not int or comp["argmax"] < 0):
            raise ValueError(f"{key}/{number}: missing required IDs or invalid argmax")
        comp_logprobs = []
        for token in ids:
            value = comp["logprobs"][str(token)]
            if value == "-inf":
                comp_logprobs.append(-math.inf)
            elif type(value) in (int, float) and math.isfinite(value) and value <= 0:
                comp_logprobs.append(value)
            else:
                raise ValueError(f"{key}/{number}/{token}: invalid logprob")
        positions.append({
            "prompt": key, "position": number, "reference_ids": ids,
            "reference_argmax": ref["argmax"], "argmax": comp["argmax"],
            "kl_nats": coarse_kl(ref_logprobs, comp_logprobs),
        })
    return positions


def summary(positions):
    ordered = sorted(positions, key=lambda row: row["kl_nats"], reverse=True)
    values = [row["kl_nats"] for row in ordered]
    count = len(values)
    matches = sum(row["argmax"] == row["reference_argmax"] for row in positions)
    return {
        "positions": count, "top1_matches": matches, "top1_agreement": matches / count,
        "mean_kl_nats": math.fsum(values) / count,
        "p95_kl_nats": values[count - math.ceil(0.95 * count)], "max_kl_nats": values[0],
        "largest_positions": ordered[:5],
    }


def group_rules(candidate, control):
    return {
        "top1": candidate["top1_agreement"] >= MIN_TOP1,
        "relative": candidate["mean_kl_nats"] <= control["mean_kl_nats"] + MARGIN,
        "absolute": candidate["mean_kl_nats"] <= CEILING,
        "finite_max": all(math.isfinite(arm["max_kl_nats"]) for arm in (candidate, control)),
    }


def coding_summary(directory, arm, manifest):
    path = directory / f"{arm}-coding.json"
    if not path.exists():
        return None
    evidence = read(path)
    if (evidence["arm"] != arm or evidence["status"] != "complete"
        or evidence["manifest_sha256"] != MANIFEST_SHA or evidence["cap"] != CAP
        or set(evidence["coding"]) != set(TASKS)):
        raise ValueError(f"{arm}: incomplete coding run or wrong fixture")
    results = {}
    for key, outcome in evidence["coding"].items():
        if outcome["test_sha256"] != manifest["coding"][key]["test_sha256"]:
            raise ValueError(f"{key}: wrong coding test digest")
        results[key] = {field: outcome[field] for field in ("passed", "exit_status")}
        results[key].update(tokens=len(outcome["tokens"]), failure=outcome.get("failure"))
    return {"tasks": results, "passed": sum(row["passed"] for row in results.values())}


def verdict(groups_pass, reference_passes, candidate_passes):
    if reference_passes != len(TASKS) or candidate_passes is None:
        return "inconclusive"
    return "pass" if groups_pass and candidate_passes == len(TASKS) else "differs"


def json_values(value):
    if isinstance(value, dict):
        return {key: json_values(item) for key, item in value.items()}
    if isinstance(value, list):
        return [json_values(item) for item in value]
    return finite(value) if type(value) is float else value


def score(source, output):
    report = {
        "gate": VERSION, "spec_commit": SPEC_COMMIT, "manifest_sha256": MANIFEST_SHA,
        "reference_sha256": REFERENCE_SHA, "candidate_sha256": CANDIDATE_SHA,
        "control_gguf_sha256": CONTROL_SHA, "verdict": "inconclusive",
        "settings": {"min_top1": MIN_TOP1, "margin_nats": MARGIN, "ceiling_nats": CEILING,
                     "coding_cap": CAP, "p95": "nearest rank"},
    }
    try:
        manifest, reference, candidate = frozen(source)
        control_path = output / "control.json"
        control = read(control_path)
        check_arm("control", control, manifest["prompts"])
        if control["weights_sha256"] != CONTROL_SHA:
            raise ValueError("control rows have the wrong GGUF digest")
        report["control_sha256"] = sha(control_path)
        groups = {}
        report["groups"] = groups
        for group, keys in GROUPS.items():
            totals = {}
            for name, arm in (("candidate", candidate), ("control", control)):
                positions = [position for key in keys for position in score_prompt(
                    key, reference["prompts"][key], arm["prompts"][key])]
                totals[name] = summary(positions)
            rules = group_rules(totals["candidate"], totals["control"])
            groups[group] = totals | {"rules": rules, "pass": all(rules.values())}
        report["coding"] = {arm: coding_summary(output, arm, manifest) for arm in ("q8", "nvfp4")}
        q8, nvfp4 = (report["coding"][arm] for arm in ("q8", "nvfp4"))
        report["verdict"] = verdict(all(row["pass"] for row in groups.values()),
                                    q8["passed"] if q8 else None, nvfp4["passed"] if nvfp4 else None)
        if not q8 or q8["passed"] != len(TASKS):
            report["reason"] = "Q8 did not qualify the coding fixture"
        elif not nvfp4:
            report["reason"] = "NVFP4 coding did not complete"
    except (ValueError, OSError, KeyError, TypeError) as exc:
        report["reason"] = str(exc)
    write(output / "result.json", json_values(report))
    print(f"{VERSION}: {report['verdict']}", flush=True)
    return {"pass": 0, "differs": 1, "inconclusive": 2}[report["verdict"]]


if __name__ == "__main__":
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("source", type=Path, help="frozen gate/1 evidence directory")
    parser.add_argument("output", type=Path, help="private gate/2 directory")
    args = parser.parse_args()
    if args.output.resolve() == args.source.resolve():
        parser.error("gate/2 requires a separate output directory")
    sys.exit(score(args.source, args.output))
