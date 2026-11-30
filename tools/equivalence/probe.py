#!/usr/bin/env python3
"""Run one launch of the RFC-0058 D probe window inside gpu-workbench. No timing.

A probe is a capacity check, not a D result. Each one saves the startup KV line or the
refusal text, peak card memory, the effective config and the argv. `frozen` restores the
agent-serving launch and sends the one 262,080-token admission request. `dspark-8448`
is the lead's diagnostic (ruling 1): boot and draft acceptance only, not a D arm.

`--plan dspark-diag-window` is the W56 short-context diagnostic: the same five prompts on a
non-speculative and a DSpark launch at 8,448, with the engine's decode time per request and
a token-by-token comparison. Its frozen step restores and verifies; it sends no request.

`--plan dspark-fit-window` is the RFC-0059 probe window: DSpark at 262,144 on route A
(lower MAX_SEQS, more KV) and route B (conv-tail, less KV). A `route` probe takes the
readings of RFC-0059 section 1 and says whether the launch fits; the frozen step then
applies the choice rule (A if it fits, else B) and writes `choice.json`.

`--plan dspark-route-c-window` is the lead's clarification of 2026-11-30: route C, both changes
at once, at MAX_SEQS 4, then 2, then 1. The first launch that fits is the choice; if none fits,
RFC-0059 closes. A route probe also reads the route's environment variables in the live GPU worker
processes; where /proc no longer shows a worker's inherited environment, the KV line is the reading.

`--plan dspark-route-c-fix-window` is the RFC-0059 amendment: route C at MAX_SEQS 4 with the conv-tail
prefix-cache fix. Its one route probe is the first stage of the gate window (`--require-fit`: a
launch that does not fit ends the window), so it runs in the gate's own directory.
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
PLANS = {"probe-window": "d-probe.", "dspark-diag-window": "d-diag.", "dspark-fit-window": "d-fit.",
         "dspark-route-c-window": "d-fitc.", "dspark-route-c-fix-window": "d-dspark-fit-c-fix-seqs4."}
UNIT = "d-probe"
KINDS = ("boot", "diagnostic", "route", "frozen")
LABELS = {"boot": "capacity probe, no timing; not a D result",
          "diagnostic": "diagnostic (lead ruling 1), no timing; not a D arm",
          "route": "RFC-0059 route probe (DSpark new system row; greedy check failed, W56), no agent run timed",
          "frozen": "frozen launch, full-length admission request, no timing"}
# W56's two launches at 8,448: the numbers a route probe's five short prompts are read against.
W56 = Path("/models/results/d-diag.yuEjxA")
W56_SHA = {"dspark-8448": "ae9292ab8e1286ea3bc492b6e0ee9a25b05d61dd2f24f84e5f7bc82576203038",
           "nospec-8448": "ef0882e85548fd1edfbac9bb391b3da31200381232e7f80bcf703b1704af1174"}
CHOICE_RULE = ("RFC-0059 section 1: route A if it fits (the largest MAX_SEQS probed that fits), else route B; "
               "if neither fits, the RFC closes with that result")
ROUTE_C_RULE = ("RFC-0059 clarification of 2026-11-30: route C at the largest MAX_SEQS probed that fits; "
                "if none fits, RFC-0059 closes")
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
        arm = arm_runtime.load_arm(probe["arm"], arms) if "arm" in probe else {"env": probe["env"]}
        if (probe["kind"] == "route") != ("route" in arm):
            raise ValueError(f"{probe.get('name')}: a route probe names an RFC-0059 route launch, and only it does")
        probes.append(probe | {"env": arm["env"]} | ({"route": arm["route"]} if "route" in arm else {})
                      | ({"overlay": arm["overlay"]} if "overlay" in arm else {}))
    names = [probe["name"] for probe in probes]
    if (len(set(names)) != len(names) or probes[-1]["kind"] != "frozen" or probes[-1]["env"]
            or [probe["kind"] for probe in probes].count("frozen") != 1):
        raise ValueError("probe names must be unique and the window must end on the frozen launch")
    for probe in probes:
        earlier = names[:names.index(probe["name"])]
        other = probe.get("compare_with")
        if other is not None and other not in earlier:
            raise ValueError(f"{probe['name']}: compare_with names a probe that does not run before it")
        if any(name not in earlier for name in probe.get("unless_fit", ())):
            raise ValueError(f"{probe['name']}: unless_fit names a probe that does not run before it")
    return probes


def prediction(probe):
    """The D plan's prediction for a probe, with the page arithmetic where the plan gives a formula."""
    predicted = dict(probe["prediction"])
    formula = predicted.pop("formula", None)
    if probe["kind"] == "route":
        # A route's arithmetic follows from its own launch values, so the plan cannot drift from them.
        env = arm_runtime.merged(probe["env"])
        formula = {"kv_bytes": int(env["KV_BYTES"]), "dspark": env.get("SPEC") == "1",
                   "conv_tail": env.get("INKLING_CONV_TAIL") == "1", "conv_tail_fix": arm_runtime.fixed(env)}
        predicted["memory"] = capacity.predict_memory(formula["kv_bytes"], int(env["MAX_SEQS"]),
                                                      formula["conv_tail"])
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


def w56_record(name):
    """One of W56's two saved launches, checked against its digest."""
    import gate
    import gate2
    gate2.pinned(W56 / f"{name}.json", W56_SHA[name])
    return gate.read(W56 / f"{name}.json")


def memory_reading(predicted, peak):
    """Card 0's peak against the predicted peak (MiB). A launch that dies stops below what it needed."""
    used = peak.get("0")
    return {"predicted_peak_mib": predicted["peak_mib"], "predicted_headroom_mib": predicted["headroom_mib"],
            "peak_mib": used, "difference_mib": None if used is None else used - predicted["peak_mib"]}


def route_readings(output, record, gate, log):
    """RFC-0059 section 1 on a booted route launch: KV line, argv and environment, admission, five prompts."""
    probe, env, kv = record["probe"], record["unit_environment"], record["kv_capacity_parsed"]
    settings = record["launch"]["settings"]
    checks = record["checks"] = {
        "kv_line": bool(kv) and kv["max_model_len"] == arm_runtime.MAX_LEN
        and kv["tokens"] >= arm_runtime.MAX_LEN and kv["concurrency"] >= 1.0,
        "max_model_len": record["model"]["max_model_len"] == arm_runtime.MAX_LEN,
        "argv": record["argv_matches_expected"] is True,
        "drafter_and_bf16_kv": "method='dspark'" in settings and "dtype=torch.bfloat16" in settings
        and "kv_cache_dtype=auto" in settings}
    passthrough = {key: value for key, value in probe["env"].items() if key not in arm_runtime.SCRIPT_KEYS}
    try:
        _, _, unit_env, environment = arm_runtime.unit_state(UNIT)
    except (ValueError, OSError, KeyError, subprocess.SubprocessError) as exc:
        unit_env, environment = None, {}
        record["unit_state_error"] = f"{type(exc).__name__}: {exc}"[:600]
    record["observed_unit_environment"] = unit_env
    record["process_environment"] = {key: environment.get(key) for key in passthrough}
    checks["unit_environment"] = unit_env is not None and sorted(unit_env) == sorted(
        f"{key}={value}" for key, value in env.items())
    checks["process_environment"] = record["process_environment"] == passthrough
    # The patched model code runs in the GPU workers, so read the variable there too, before any request.
    # vLLM zeroes the inherited environment block of a worker, so /proc may show nothing: the row says so,
    # and the KV line, built from the workers' own layer specs, is then the reading of the worker.
    try:
        workers = arm_runtime.worker_environment(UNIT, passthrough)
    except (ValueError, OSError, subprocess.SubprocessError) as exc:
        workers = {}
        record["worker_environment_error"] = f"{type(exc).__name__}: {exc}"[:600]
    record["worker_environment"] = workers
    checks["worker_environment"] = arm_runtime.workers_agree(workers, passthrough)
    if "INKLING_CONV_TAIL" in passthrough:
        record["conv_tail_layout"] = arm_runtime.conv_tail_layout(env, kv)
        checks["conv_tail_layout"] = record["conv_tail_layout"]["proves_conv_tail"]
    if probe.get("overlay"):
        # The fix's own lines in this launch's log, from the engine core and both workers, and its KV layout.
        checks["conv_tail_fix"] = (record["conv_tail_fix"]["proves_fix_loaded"]
                                   and record["conv_tail_layout"].get("proves_conv_tail_fix") is True)
    gate.write(output / f"{probe['name']}.json", record)
    name = f"{probe['name']}-capacity"
    try:
        record["admission_exit"] = capacity.run(output, name=name, log=log)
    except Exception as exc:  # an engine that dies on the request is the reading
        record["admission_error"] = f"{type(exc).__name__}: {exc}"[:2000]
    saved = output / f"{name}.json"
    admission = gate.read(saved) if saved.exists() else {}
    record["admission"] = {key: admission.get(key) for key in
                           ("utc_start", "utc_end", "admitted", "finish_reason", "prompt_tokens", "preemptions",
                            "oom_lines", "memory", "checks", "passed", "error")}
    checks["admission"] = admission.get("passed") is True
    if subprocess.run(("systemctl", "is-active", "--quiet", UNIT)).returncode == 0:
        diagnose(output, record, gate, arm_runtime.frozen_manifest())
        record["w56"] = {side: compare_runs(w56_record(side), record) for side in W56_SHA}
    rows = record.get("requests", {})
    checks["short_prompts"] = (tuple(rows) == dspark_greedy.SLOTS and all("tokens" in row for row in rows.values())
                               and "diagnostic_error" not in record
                               and bool((record.get("acceptance") or {}).get("draft_tokens")))


def choose(output, probes, gate):
    """Apply the RFC-0059 choice rule to the saved route records. A route's probes run largest MAX_SEQS first.

    A plan probes either routes A and B (A wins if it fits) or route C alone.
    """
    rows = []
    for probe in probes:
        if probe["kind"] != "route":
            continue
        path = output / f"{probe['name']}.json"
        record = gate.read(path) if path.exists() else {}
        rows.append({"probe": probe["name"], "arm": probe["arm"], "route": probe["route"],
                     "status": record.get("status"), "fits": record.get("fits"),
                     "checks": record.get("checks"), "headroom_mib": record.get("headroom_mib")})
    complete = all(row["status"] in ("complete", "skipped") for row in rows)
    chosen = next((row for route in ("A", "B", "C") for row in rows
                   if row["route"] == route and row["fits"] is True), None) if complete else None
    rule = ROUTE_C_RULE if {row["route"] for row in rows} == {"C"} else CHOICE_RULE
    return {"rule": rule, "complete": complete, "probes": rows,
            "route": chosen["route"] if chosen else None, "arm": chosen["arm"] if chosen else None}


def skip_probe(output, probe, gate):
    """A route launch is not tried once a larger MAX_SEQS of the same route has fitted."""
    fitted = [name for name in probe.get("unless_fit", ())
              if (output / f"{name}.json").exists() and gate.read(output / f"{name}.json").get("fits") is True]
    if not fitted:
        return None
    record = {"probe": probe, "label": LABELS[probe["kind"]], "status": "skipped", "fits": None,
              "skipped_because": f"{fitted[0]} fits", "utc_start": gate.stamp(), "utc_end": gate.stamp()}
    path = output / f"{probe['name']}.json"
    with path.open("x"):
        pass
    gate.write(path, record)
    return record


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
    if probe.get("overlay"):
        record["overlay_installed"] = arm_runtime.install_overlay(probe["overlay"])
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
            if probe.get("overlay"):
                record["conv_tail_fix"] = arm_runtime.fix_evidence(text, probe["overlay"]) | {
                    "pythonpath": probe["overlay"]["pythonpath"], "installed_files": record["overlay_installed"]}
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
                elif probe["kind"] == "route":
                    gate.write(path, record)
                    route_readings(output, record, gate, log)
            else:
                record["refusal"] = arm_runtime.refusal(text)
            record["memory"] = memory.close()
        record["reading"] = reading(record["prediction"], booted, kv)
        if probe["kind"] == "route":
            # Headroom is what stays allocatable at the peak, over the whole launch, requests included:
            # memory.total minus memory.reserved minus the peak memory.used.
            cards, peak = arm_runtime.card_usable(), record["memory"]["peak_mib_per_card"]
            record["card_memory"] = cards
            record["headroom_mib"] = {card: cards[card]["usable_mib"] - used for card, used in peak.items()}
            checks = record.setdefault("checks", {})
            checks["booted"] = booted
            checks["headroom"] = bool(peak) and min(record["headroom_mib"].values()) >= capacity.HEADROOM_MIB
            record["reading"] |= memory_reading(record["prediction"]["memory"], peak)
            record["fits"] = all(checks.values())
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
    keys = ("label", "status", "skipped_because", "outcome", "booted", "startup_kv_line", "refusal", "memory",
            "conv_tail_fix",
            "startup_memory", "reading", "checks", "headroom_mib", "fits", "acceptance", "comparison",
            "diagnostic_error", "admission", "admission_error", "choice", "utc_start", "utc_end", "error")
    return {"probe": record["probe"]["name"]} | {key: record[key] for key in keys if key in record}


def main():
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("name", help="a probe name from the plan, or `list`")
    parser.add_argument("output", type=Path, nargs="?")
    parser.add_argument("--plan", choices=sorted(PLANS), default="probe-window", help="plan file in arms/")
    parser.add_argument("--require-fit", action="store_true", help="exit 4 unless the route launch fits")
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
    record = skip_probe(output, probe, gate) or (
        frozen_probe if probe["kind"] == "frozen" else launch_probe)(output, probe, gate)
    if probe["kind"] == "frozen" and any(item["kind"] == "route" for item in probes):
        # The engine is restored and verified; now the choice follows mechanically from the saved records.
        record["choice"] = choose(output, probes, gate)
        with (output / "choice.json").open("x"):
            pass
        gate.write(output / "choice.json", record["choice"])
    print(json.dumps(summary(record), indent=2))
    return 4 if args.require_fit and record.get("fits") is not True else 0


if __name__ == "__main__":
    sys.exit(main())
