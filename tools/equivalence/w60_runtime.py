#!/usr/bin/env python3
"""GPU window helper for RFC-0060 (C200 fit + matrix) and RFC-0061 (SM89 engines/overlays).

Reuses the frozen verification contract in `runtime.py` and `arm_runtime.py`
without mutating either file. Always restores and verifies frozen `serve-agent`.
"""
from __future__ import annotations

import argparse
import hashlib
import json
import os
from pathlib import Path
import secrets
import subprocess
import sys

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))

import arm_runtime
import capacity
import runtime


def launch_custom(unit: str, log: Path, env_delta: dict[str, str], timeout_s: int = 900) -> dict:
    """Stop serve-agent if active, launch a transient unit with FROZEN_ENV | env_delta, wait ready."""
    for name in {runtime.UNIT, unit}:
        if subprocess.run(("systemctl", "is-active", "--quiet", name)).returncode == 0:
            arm_runtime.stop(name)
    full_env = arm_runtime.merged(env_delta)
    with arm_runtime.CardMemory(interval_ms=250) as mem:
        offset = arm_runtime.start(unit, log, full_env)
        outcome, text = arm_runtime.wait_startup(log, offset, unit, limit=timeout_s)
        startup_mem = mem.close()
    ev = arm_runtime.launch_evidence(text)
    kv = None
    if ev.get("kv_capacity"):
        try:
            kv = arm_runtime.capacity(ev["kv_capacity"])
        except Exception:
            kv = None
    if outcome != "ready":
        arm_runtime.stop(unit)
        return {
            "unit": unit,
            "booted": False,
            "outcome": outcome,
            "refusal": arm_runtime.refusal(text),
            "launch": ev,
            "kv": kv,
            "startup_memory": startup_mem,
            "env": full_env,
        }
    usable = arm_runtime.card_usable()
    peaks = startup_mem.get("peak_mib_per_card", {})
    headroom = {
        idx: usable[idx]["usable_mib"] - peaks[idx]
        for idx in sorted(set(usable) & set(peaks))
    }
    return {
        "unit": unit,
        "booted": True,
        "outcome": outcome,
        "launch": ev,
        "kv": kv,
        "startup_memory": startup_mem,
        "usable_mib": usable,
        "startup_headroom_mib": headroom,
        "env": full_env,
    }


def admit_length(
    prompt_tokens: int,
    output_path: Path,
    log: Path,
    model_dir: Path = Path("/models/nvfp4"),
    output_tokens: int = 32,
) -> dict:
    """Build a deterministic `prompt_tokens`-token prompt via gate.long_prompt and admit it once."""
    import gate

    tokenizer = gate.load_tokenizer(model_dir)
    template = (model_dir / "chat_template.jinja").read_text()
    text, ids = gate.long_prompt(tokenizer, template, prompt_tokens, "early")
    fixture = gate.fixture(text, ids)
    before = runtime.get("/metrics")
    offset = log.stat().st_size if log.exists() else 0
    salt = f"w60-admit-{prompt_tokens}-{secrets.token_hex(8)}"
    result: dict = {
        "prompt": fixture,
        "max_tokens": output_tokens,
        "cache_salt": salt,
        "utc_start": gate.stamp(),
    }
    with arm_runtime.CardMemory(interval_ms=200) as mem:
        try:
            choice = gate.VLLM(salt).complete(ids, output_tokens)
            result.update(
                admitted=True,
                finish_reason=choice["finish_reason"],
                prompt_tokens=len(choice["prompt_token_ids"]),
                completion_tokens=len(choice["token_ids"]),
            )
        except Exception as exc:
            result.update(admitted=False, error=f"{type(exc).__name__}: {exc}"[:1000])
        result["memory"] = mem.close()
    result["utc_end"] = gate.stamp()
    written = ""
    if log.exists():
        with log.open(errors="replace") as fh:
            fh.seek(offset)
            written = fh.read()
    result["oom_lines"] = [
        line.strip()[:500]
        for line in written.splitlines()
        if any(m in line for m in capacity.OOM)
    ]
    after = runtime.get("/metrics")
    result["preemptions"] = (capacity.counter(after, "vllm:num_preemptions") or 0.0) - (
        capacity.counter(before, "vllm:num_preemptions") or 0.0
    )
    usable = arm_runtime.card_usable()
    peaks = result["memory"].get("peak_mib_per_card", {})
    headroom = {
        idx: usable[idx]["usable_mib"] - peaks[idx]
        for idx in sorted(set(usable) & set(peaks))
    }
    result["usable_mib"] = usable
    result["headroom_mib"] = headroom
    min_headroom = min(headroom.values()) if headroom else -1
    result["checks"] = {
        "admitted": bool(result.get("admitted")),
        "prompt_tokens": result.get("prompt_tokens") == prompt_tokens,
        "finished": result.get("finish_reason") in ("stop", "length"),
        "no_preemption": result.get("preemptions") == 0.0,
        "no_oom_line": not result["oom_lines"],
        "headroom_ge_150": min_headroom >= 150,
    }
    result["passed"] = all(result["checks"].values())
    output_path.parent.mkdir(parents=True, exist_ok=True)
    output_path.write_text(json.dumps(result, indent=2))
    return result


def restore_frozen(extra_units: list[str]) -> dict:
    for u in extra_units:
        if subprocess.run(("systemctl", "is-active", "--quiet", u)).returncode == 0:
            arm_runtime.stop(u)
    if subprocess.run(("systemctl", "is-active", "--quiet", runtime.UNIT)).returncode == 0:
        arm_runtime.stop(runtime.UNIT)
    runtime.restore()
    manifest = arm_runtime.frozen_manifest()
    stack = arm_runtime.frozen_stack(manifest)
    proof = arm_runtime.frozen_proof()
    return {
        "restored": True,
        "invocation": stack["invocation"],
        "effective_config_sha256": stack["effective_config_sha256"],
        "kv_capacity": stack["kv_capacity"],
        "untouched": proof["untouched"],
        "patch_count": len(proof["patches"]),
    }


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest="cmd", required=True)

    p_launch = sub.add_parser("launch-arm")
    p_launch.add_argument("--arm-json", type=Path, required=True)
    p_launch.add_argument("--output", type=Path, required=True)

    p_custom = sub.add_parser("launch-custom")
    p_custom.add_argument("--unit", required=True)
    p_custom.add_argument("--env-json", required=True, help="JSON object of env overrides")
    p_custom.add_argument("--output", type=Path, required=True)

    p_admit = sub.add_parser("admit")
    p_admit.add_argument("--tokens", type=int, required=True)
    p_admit.add_argument("--log", type=Path, required=True)
    p_admit.add_argument("--output", type=Path, required=True)

    p_stop = sub.add_parser("stop")
    p_stop.add_argument("--unit", required=True)

    p_restore = sub.add_parser("restore")
    p_restore.add_argument("--stop-units", default="")

    args = parser.parse_args(argv)
    if args.cmd == "launch-arm":
        spec = json.loads(args.arm_json.read_text())
        unit = spec["unit"]
        log = runtime.LOG.with_name(f"{unit}.log")
        res = launch_custom(unit, log, spec["env"])
        args.output.parent.mkdir(parents=True, exist_ok=True)
        args.output.write_text(json.dumps(res, indent=2))
        print(json.dumps(res, indent=2))
        return 0 if res["booted"] else 3
    if args.cmd == "launch-custom":
        env_delta = json.loads(args.env_json)
        log = runtime.LOG.with_name(f"{args.unit}.log")
        res = launch_custom(args.unit, log, env_delta)
        args.output.parent.mkdir(parents=True, exist_ok=True)
        args.output.write_text(json.dumps(res, indent=2))
        print(json.dumps(res, indent=2))
        return 0 if res["booted"] else 3
    if args.cmd == "admit":
        res = admit_length(args.tokens, args.output, args.log)
        print(json.dumps(res, indent=2))
        return 0 if res["passed"] else 4
    if args.cmd == "stop":
        arm_runtime.stop(args.unit)
        print(json.dumps({"stopped": args.unit}))
        return 0
    if args.cmd == "restore":
        extras = [u.strip() for u in args.stop_units.split(",") if u.strip()]
        res = restore_frozen(extras)
        print(json.dumps(res, indent=2))
        return 0 if res["untouched"] else 5
    return 1


if __name__ == "__main__":
    sys.exit(main())
