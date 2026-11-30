"""Score complete paired fixture v2 arms at the preregistered thresholds."""
from collections import Counter
from dataclasses import asdict

from confidence import paired_adverse_upper, rate_interval
from sampled import MANIFEST_SHA, completion, slots

STALLS = {"loop", "cap"}
# The frozen fixture-v2 Q8 evidence (W53). Every D arm is scored against these 40 slots.
FROZEN_Q8_SHA = "f69219c9fb1afe684fd4c162203dacf2e6f1b4b72082ec60b85bdb25293875cf"


def frozen_q8(digest):
    """A D arm re-gate reuses the frozen Q8 arm; it never collects or substitutes one."""
    if digest != FROZEN_Q8_SHA:
        raise ValueError("a D arm is scored only against the frozen fixture-v2 Q8 evidence")
    return digest


def arm_summary(manifest, arm, evidence):
    if evidence is None:
        return None
    if evidence["arm"] != arm or evidence["manifest_sha256"] != MANIFEST_SHA:
        raise ValueError(f"unexpected {arm} evidence identity")
    expected = list(slots(manifest))
    attempts = evidence["attempts"]
    if len(attempts) > len(expected):
        raise ValueError(f"too many {arm} attempts")
    for row, (task, seed, record) in zip(attempts, expected):
        if (row["task"], row["seed"], row["test_sha256"]) != (task, seed, record["test_sha256"]):
            raise ValueError(f"{arm} attempts do not match the frozen slot order")
    complete = [row for row in attempts if row["status"] == "complete"]
    for row in complete:
        classification = completion(row["tokens"])
        if (row["detector"] != asdict(classification) or type(row["passed"]) is not bool
                or (classification.kind in STALLS and row["passed"])):
            raise ValueError(f"inconsistent {arm} slot evidence")
    result = {"valid": len(complete), "attempted": len(attempts), "total": len(expected)}
    if len(complete) != len(expected) or evidence["status"] != "complete":
        return result
    counts = Counter(row["detector"]["kind"] for row in complete)
    passes_by_task = {task: 0 for task in manifest["tasks"]}
    for row in complete:
        passes_by_task[row["task"]] += int(row["passed"])
    passed = sum(passes_by_task.values())
    stalled = counts["loop"] + counts["cap"]
    n = len(expected)
    return result | {"passed": passed, "loop": counts["loop"], "cap": counts["cap"],
                     "passes_by_task": passes_by_task, "pass_rate": passed / n,
                     "loop_or_cap_rate": stalled / n, "pass_rate_ci95": rate_interval(passed, n),
                     "loop_or_cap_rate_ci95": rate_interval(stalled, n)}


def q8_bars(manifest, q8):
    limits = manifest["gates"]["q8"]
    return {"pass_rate": q8["pass_rate"] >= limits["min_pass_rate"],
            "loop_or_cap_rate": q8["loop_or_cap_rate"] <= limits["max_loop_or_cap_rate"],
            "per_task": min(q8["passes_by_task"].values()) >= limits["min_passes_each_task"]}


def difference(pairs):
    n = len(pairs)
    adverse = sum(left and not right for left, right in pairs)
    favorable = sum(right and not left for left, right in pairs)
    return {"adverse": adverse, "favorable": favorable, "point": (adverse - favorable) / n,
            "upper": paired_adverse_upper(adverse, favorable, n)}


def score(manifest, q8_evidence=None, nvfp4_evidence=None):
    q8 = arm_summary(manifest, "q8", q8_evidence)
    nvfp4 = arm_summary(manifest, "nvfp4", nvfp4_evidence)
    result = {"verdict": "inconclusive", "q8": q8, "nvfp4": nvfp4}
    if q8 is None or "pass_rate" not in q8:
        return result
    q8["bars"] = q8_bars(manifest, q8)
    if not all(q8["bars"].values()):
        result["verdict"] = "unqualified"
        return result
    if nvfp4 is None or "pass_rate" not in nvfp4:
        return result
    pairs = list(zip(q8_evidence["attempts"], nvfp4_evidence["attempts"], strict=True))
    passes = difference([(q["passed"], v["passed"]) for q, v in pairs])
    stalls = difference([(v["detector"]["kind"] in STALLS, q["detector"]["kind"] in STALLS)
                         for q, v in pairs])
    result["q8_minus_nvfp4_pass_rate"] = passes
    result["nvfp4_minus_q8_loop_or_cap_rate"] = stalls
    limits = manifest["gates"]["nvfp4"]
    nvfp4["bars"] = {
        "pass_rate": nvfp4["pass_rate"] >= limits["min_pass_rate"],
        "loop_or_cap_rate": nvfp4["loop_or_cap_rate"] <= limits["max_loop_or_cap_rate"],
        "pass_rate_difference": passes["upper"] <= limits["max_q8_minus_nvfp4_pass_rate_upper"],
        "loop_or_cap_rate_difference": stalls["upper"] <= limits["max_nvfp4_minus_q8_loop_or_cap_rate_upper"],
    }
    result["verdict"] = "pass" if all(nvfp4["bars"].values()) else "fail"
    return result
