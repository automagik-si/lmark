#!/usr/bin/env python3
"""Run one launch of the RFC-0058 D probe window inside gpu-workbench. No timing.

A probe is a capacity check, not a D result. Each one saves the startup KV line or the
refusal text, peak card memory, the effective config and the argv. `frozen` restores the
agent-serving launch and sends the one 262,080-token admission request. `dspark-8448`
is the lead's diagnostic (ruling 1): boot and draft acceptance only, not a D arm.

`--plan dspark-diag-window` is the W56 short-context diagnostic: the same five prompts on a
non-speculative and a DSpark launch at 8,448, with the engine's decode time per request and
a token-by-token comparison. Its frozen step restores and verifies; it sends no request.
"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import time

import arm_runtime
import capacity
import dspark_greedy
import runtime

HERE = Path(__file__).resolve().parent
PLAN = HERE / "arms" / "probe-window.json"
# Each plan runs only in a directory staged for its window.
PLANS = {"probe-window": "d-probe.", "dspark-diag-window": "d-diag."}
UNIT = "d-probe"
KINDS = ("boot", "diagnostic", "frozen")
LABELS = {"boot": "capacity probe, no timing; not a D result",
          "diagnostic": "diagnostic (lead ruling 1), no timing; not a D arm",
          "frozen": "frozen launch, full-length admission request, no timing"}
SPEC_COUNTERS = ("vllm:spec_decode_num_drafts", "vllm:spec_decode_num_draft_tokens",
                 "vllm:spec_decode_num_accepted_tokens", "vllm:spec_decode_num_verified_tokens")
POSITION = re.compile(r'^vllm:spec_decode_num_(accepted|verified)_tokens_per_pos(?:_total)?\{([^}]*)\} ([\d.eE+-]+)$',
                      re.M)
# One request at a time, so the difference of each sum over a request is that request's value.
TIMINGS = {"decode_seconds": "vllm:request_decode_time_seconds_sum",
           "prefill_seconds": "vllm:request_prefill_time_seconds_sum",
           "first_token_seconds": "vllm:time_to_first_token_seconds_sum",
           "inference_seconds": "vllm:request_inference_time_seconds_sum",
           "e2e_seconds": "vllm:e2e_request_latency_seconds_sum",
           "decode_intervals": "vllm:inter_token_latency_seconds_count",
           "generation_tokens": "vllm:generation_tokens",
           "requests": "vllm:request_decode_time_seconds_count"}


def load_plan(path=PLAN, arms=arm_runtime.ARMS):
    """The ordered probes, each resolved to the environment delta it launches with."""
    plan = json.loads(path.read_text())
    probes = []
    for probe in plan["probes"]:
        if probe["kind"] not in KINDS or ("arm" in probe) == ("env" in probe):
            raise ValueError(f"{probe.get('name')}: a probe names one kind and either an arm or an env delta")
        env = arm_runtime.load_arm(probe["arm"], arms)["env"] if "arm" in probe else probe["env"]
        probes.append(probe | {"env": env})
    names = [probe["name"] for probe in probes]
    if (len(set(names)) != len(names) or probes[-1]["kind"] != "frozen" or probes[-1]["env"]
            or [probe["kind"] for probe in probes].count("frozen") != 1):
        raise ValueError("probe names must be unique and the window must end on the frozen launch")
    for probe in probes:
        other = probe.get("compare_with")
        if other is not None and other not in names[:names.index(probe["name"])]:
            raise ValueError(f"{probe['name']}: compare_with names a probe that does not run before it")
    return probes


def prediction(probe):
    """The D plan's prediction for a probe, with the page arithmetic where the plan gives a formula."""
    predicted = dict(probe["prediction"])
    formula = predicted.pop("formula", None)
    if formula:
        # A value the plan states outright wins over the arithmetic (for example an unknown boot).
        predicted = capacity.predict(int(arm_runtime.merged(probe["env"])["MAX_LEN"]), **formula) | predicted
    return predicted


def reading(predicted, booted, kv):
    """Compare what a launch did with what the D plan predicted for it."""
    expected = predicted.get("boots")
    if expected is None:
        verdict = "no prediction"
    else:
        verdict = "agrees" if expected == booted else "contradicts"
    result = {"predicted_boots": expected, "booted": booted, "boot_prediction": verdict}
    if booted and kv and "kv_tokens" in predicted:
        result.update(predicted_kv_tokens=predicted["kv_tokens"], kv_tokens=kv["tokens"],
                      kv_tokens_difference=kv["tokens"] - predicted["kv_tokens"],
                      formula="exact" if kv["tokens"] == predicted["kv_tokens"] else "off")
    return result


def spec_metrics(text):
    """The engine's speculative-decoding counters, summed over label sets, and the raw lines."""
    counters = {name.rsplit("num_", 1)[1]: capacity.counter(text, name) for name in SPEC_COUNTERS}
    positions = {"accepted": {}, "verified": {}}
    for kind, labels, value in POSITION.findall(text):
        position = re.search(r'position="(\d+)"', labels)
        if position:
            row = positions[kind]
            row[position[1]] = row.get(position[1], 0.0) + float(value)
    return {"counters": counters, "per_position": positions,
            "lines": [line for line in text.splitlines() if line.startswith("vllm:spec_decode")]}


def acceptance(before, after):
    """Draft acceptance over an interval, from two readings of the engine's counters."""
    def delta(name):
        start, end = before["counters"].get(name), after["counters"].get(name)
        return None if end is None else end - (start or 0.0)

    drafts, draft_tokens, accepted = delta("drafts"), delta("draft_tokens"), delta("accepted_tokens")
    result = {"drafts": drafts, "draft_tokens": draft_tokens, "accepted_tokens": accepted,
              "verified_tokens": delta("verified_tokens"), "acceptance_rate": None,
              "mean_accepted_per_draft": None, "per_position_rate": {}}
    if draft_tokens:
        result["acceptance_rate"] = accepted / draft_tokens
    if drafts:
        result["mean_accepted_per_draft"] = accepted / drafts
        for position, value in sorted(after["per_position"]["accepted"].items(), key=lambda item: int(item[0])):
            result["per_position_rate"][position] = (
                value - before["per_position"]["accepted"].get(position, 0.0)) / drafts
    return result


def timing(before, after, tokens):
    """One request's engine timings, from two readings of /metrics around it.

    The engine's decode time runs from the first output token to the last, so the rate
    counts the tokens after the first.
    """
    row = {}
    for key, name in TIMINGS.items():
        start, end = capacity.counter(before, name), capacity.counter(after, name)
        row[key] = None if end is None else end - (start or 0.0)
    row["decode_tokens_per_s"] = (tokens - 1) / row["decode_seconds"] if row["decode_seconds"] else None
    row["source"] = "engine /metrics, difference of each sum around the one request"
    return row


def compare_runs(target, emitted):
    """Token IDs and decode speed of one diagnostic launch against another, prompt by prompt."""
    rows = {}
    for key in dspark_greedy.SLOTS:
        left, right = target.get("requests", {}).get(key, {}), emitted.get("requests", {}).get(key, {})
        if "tokens" not in left or "tokens" not in right:
            continue
        row = dspark_greedy.compare(left["tokens"], right["tokens"])
        base = (left.get("timing") or {}).get("decode_tokens_per_s")
        rate = (right.get("timing") or {}).get("decode_tokens_per_s")
        row.update(target_decode_tokens_per_s=base, emitted_decode_tokens_per_s=rate,
                   decode_speed_ratio=rate / base if base and rate else None,
                   wall_ratio=left["wall_seconds"] / right["wall_seconds"]
                   if left.get("wall_seconds") and right.get("wall_seconds") else None)
        rows[key] = row
    ratios = sorted(row["decode_speed_ratio"] for row in rows.values() if row["decode_speed_ratio"])
    return {"target": target["probe"]["name"], "emitted": emitted["probe"]["name"], "prompts": rows,
            "verdict": dspark_greedy.verdict(rows),
            "decode_speed_ratio": {"values": ratios, "min": ratios[0], "max": ratios[-1],
                                   "median": ratios[len(ratios) // 2]} if len(ratios) == len(dspark_greedy.SLOTS)
            else None}


def observed_argv(unit):
    try:
        return arm_runtime.unit_state(unit)[1]
    except (ValueError, OSError, KeyError, subprocess.SubprocessError):
        return None


def diagnose(output, record, gate, manifest):
    """Five W48 coding prompts, greedy, cap 1,024; acceptance from the engine's own counters."""
    cap = record["probe"]["requests"]["max_tokens"]
    targets = dspark_greedy.w48_targets()
    before = spec_metrics(runtime.get("/metrics"))
    record["requests"] = rows = {}
    record["spec_metrics_before"] = before
    for key in dspark_greedy.SLOTS:
        if (output / "operator-stop").exists():
            raise ValueError("operator stopped the window at a request boundary")
        text = runtime.get("/metrics")
        first = spec_metrics(text)
        row = {"cache_salt": dspark_greedy.salt("diagnostic", key), "utc_start": gate.stamp()}
        rows[key] = row
        started = time.monotonic()
        try:
            choice = gate.VLLM(row["cache_salt"]).complete(manifest["coding"][key]["ids"], cap)
        except Exception as exc:
            # A request the drafter cannot serve is a reading of this diagnostic, not a harness fault.
            row.update(utc_end=gate.stamp(), error=f"{type(exc).__name__}: {exc}"[:2000])
            record["diagnostic_error"] = f"{key}: {row['error']}"
            record["unit_active_after_error"] = subprocess.run(
                ("systemctl", "is-active", "--quiet", UNIT)).returncode == 0
            print(f"{row['utc_end']} diagnostic {key} failed: {row['error'][:300]}", flush=True)
            return
        wall = time.monotonic() - started
        tokens = choice["token_ids"]
        text_after = runtime.get("/metrics")
        last = spec_metrics(text_after)
        row.update(utc_end=gate.stamp(), tokens=tokens, finish_reason=choice["finish_reason"],
                   prompt_tokens=len(manifest["coding"][key]["ids"]), wall_seconds=wall,
                   timing=timing(text, text_after, len(tokens)),
                   spec_counters={"before": first["counters"], "after": last["counters"]},
                   acceptance=acceptance(first, last),
                   # Informational only: the diagnostic runs at MAX_LEN 8448 and is not the greedy check.
                   w48_prefix=dspark_greedy.compare(targets[key][:cap], tokens))
        print(f"{row['utc_end']} diagnostic {key} {len(tokens)} tokens "
              f"decode_tokens_per_s={row['timing']['decode_tokens_per_s']} "
              f"acceptance={row['acceptance']['acceptance_rate']}", flush=True)
    after = spec_metrics(runtime.get("/metrics"))
    record.update(spec_metrics_after=after, acceptance=acceptance(before, after))


def launch_probe(output, probe, gate):
    env = arm_runtime.merged(probe["env"])
    name = probe["name"]
    log = output / f"{name}.serve.log"
    record = {"probe": probe, "label": LABELS[probe["kind"]], "unit": UNIT, "unit_environment": env,
              "expected_argv": arm_runtime.launch_argv(env), "prediction": prediction(probe),
              "utc_start": gate.stamp(), "status": "started"}
    path = output / f"{name}.json"
    with path.open("x"):
        pass
    gate.write(path, record)
    if subprocess.run(("systemctl", "is-active", "--quiet", runtime.UNIT)).returncode == 0:
        raise ValueError("serve-agent is active; the window stops it before a probe launch")
    try:
        with arm_runtime.CardMemory() as memory:
            offset = arm_runtime.start(UNIT, log, env)
            outcome, text = arm_runtime.wait_startup(log, offset, UNIT)
            booted = outcome == "ready"
            evidence = arm_runtime.launch_evidence(text)
            argv = observed_argv(UNIT)
            record.update(
                outcome=outcome, booted=booted, launch=evidence, process_argv=argv,
                argv_matches_expected=None if argv is None else argv == record["expected_argv"],
                effective_config_sha256=hashlib.sha256(evidence["settings"].encode()).hexdigest()
                if evidence["settings"] else None,
                startup_kv_line=evidence["kv_capacity"] or None, serve_log=str(log))
            kv = arm_runtime.capacity(evidence["kv_capacity"]) if evidence["kv_capacity"] else None
            record["kv_capacity_parsed"] = kv
            if booted:
                (model,) = json.loads(runtime.get("/v1/models"))["data"]
                record["model"] = {key: model[key] for key in ("id", "root", "max_model_len")}
                record["queue"] = arm_runtime.queue()
                record["memory_at_ready"] = dict(sorted(memory.peak.items()))
                if probe["kind"] == "diagnostic":
                    diagnose(output, record, gate, arm_runtime.frozen_manifest())
                    if probe.get("compare_with"):
                        record["comparison"] = compare_runs(
                            gate.read(output / f"{probe['compare_with']}.json"), record)
            else:
                record["refusal"] = arm_runtime.refusal(text)
            record["memory"] = memory.close()
        record["reading"] = reading(record["prediction"], booted, kv)
        record["status"] = "complete"
    except Exception as exc:
        record["error"] = f"{type(exc).__name__}: {exc}"[:2000]
        raise
    finally:
        try:
            arm_runtime.stop(UNIT)
        finally:
            record["utc_end"] = gate.stamp()
            gate.write(path, record)
    return record


def frozen_probe(output, probe, gate):
    """Restore the agent-serving launch, verify it against gate/1, then prove full-length admission."""
    path = output / f"{probe['name']}.json"
    record = {"probe": probe, "label": LABELS["frozen"], "unit": runtime.UNIT, "prediction": prediction(probe),
              "utc_start": gate.stamp(), "status": "started"}
    with path.open("x"):
        pass
    gate.write(path, record)
    try:
        if subprocess.run(("systemctl", "is-active", "--quiet", UNIT)).returncode == 0:
            raise ValueError("a probe unit is still active")
        manifest = arm_runtime.frozen_manifest()
        with arm_runtime.CardMemory() as memory:
            if subprocess.run(("systemctl", "is-active", "--quiet", runtime.UNIT)).returncode != 0:
                runtime.restore()
                record["restored"] = True
            record["startup_memory"] = memory.close()
        state = arm_runtime.frozen_stack(manifest)
        kv = arm_runtime.capacity(state["kv_capacity"])
        record.update(stack=state, booted=True, startup_kv_line=state["kv_capacity"], kv_capacity_parsed=kv,
                      process_argv=state["process_argv"],
                      effective_config_sha256=state["effective_config_sha256"],
                      reading=reading(record["prediction"], True, kv))
        gate.write(path, record)
        if probe.get("admission", True):
            record["admission_exit"] = capacity.run(output)
            admission = gate.read(output / "capacity.json")
            record["admission"] = {key: admission.get(key) for key in
                                   ("utc_start", "utc_end", "admitted", "finish_reason", "prompt_tokens",
                                    "preemptions", "oom_lines", "memory", "checks", "passed", "error")}
        else:
            record["queue"] = arm_runtime.queue()
        record["status"] = "complete"
    except Exception as exc:
        record["error"] = f"{type(exc).__name__}: {exc}"[:2000]
        raise
    finally:
        record["utc_end"] = gate.stamp()
        gate.write(path, record)
    return record


def summary(record):
    keys = ("label", "outcome", "booted", "startup_kv_line", "refusal", "memory", "startup_memory", "reading",
            "acceptance", "comparison", "diagnostic_error", "admission", "utc_start", "utc_end", "error")
    return {"probe": record["probe"]["name"]} | {key: record[key] for key in keys if key in record}


def main():
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("name", help="a probe name from the plan, or `list`")
    parser.add_argument("output", type=Path, nargs="?")
    parser.add_argument("--plan", choices=sorted(PLANS), default="probe-window", help="plan file in arms/")
    args = parser.parse_args()
    probes = load_plan(HERE / "arms" / f"{args.plan}.json")
    if args.name == "list":
        print(json.dumps([{"name": probe["name"], "kind": probe["kind"], "env": probe["env"],
                           "prediction": prediction(probe)} for probe in probes], indent=2))
        return 0
    (probe,) = [probe for probe in probes if probe["name"] == args.name] or [None]
    if probe is None or args.output is None:
        parser.error("name a probe from the plan and the private results directory")
    output = args.output.resolve()
    if output.parent != Path("/models/results") or not output.name.startswith(PLANS[args.plan]):
        parser.error(f"use the private {PLANS[args.plan]}<id> results directory staged for this plan")
    if (output / "operator-stop").exists():
        raise ValueError("operator stopped the window at a request boundary")
    import gate
    record = (frozen_probe if probe["kind"] == "frozen" else launch_probe)(output, probe, gate)
    print(json.dumps(summary(record), indent=2))
    return 0


if __name__ == "__main__":
    sys.exit(main())
