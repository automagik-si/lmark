#!/usr/bin/env python3
"""Run an RFC-0059 route launch as the unit serve-agent for one timed series, inside gpu-workbench.

The pinned runner reads the engine's argv, KV line and config only from the unit `serve-agent`
and /models/logs/serve-agent.log (RFC-0059, "Series engine unit"). A DSpark series therefore
starts its route launch under that name, on one instance for the whole series, and restores the
frozen launch at the end. `series-d59.sh` on the build host calls these actions in order:

  series_engine.py enter <dir>                 the frozen launch, verified and idle: saved as the baseline
  series_engine.py start <dir> --arm <route>   stop it, start the route launch as serve-agent, verify
  series_engine.py verify <dir> --arm <route> --tag <name>
                                               the same invocation, argv, config and KV line as at start; the
                                               queue is recorded (the owner's terminals share this launch
                                               during the series, and the runner waits for them itself)
  series_engine.py restore <dir>               stop the route launch, restore and verify the frozen launch

Nothing here times anything or sends a completion request, so the series starts on a cold prefix cache.

A route launch with the conv-tail fix (RFC-0059 amendment) is also held to the fix: `start` installs and
verifies the overlay, and every `verify` re-reads the installed files' SHA-256 and the fix's lines in the
launch log. `restore` then proves the frozen launch cannot load it.
"""
import argparse
import json
import os
from pathlib import Path
import re
import subprocess
import sys

import arm_runtime
import runtime

PREFIX = "d-series-d59."
IDLE = {"running": 0.0, "waiting": 0.0}
RESTORE_FIELDS = ("model", "unit_environment", "unit_launch", "process_argv", "launch_sha256", "kv_capacity",
                  "effective_config_sha256", "patches")
LAUNCH_FIELDS = ("process_argv", "unit_environment", "effective_config_sha256", "kv_capacity", "patches",
                 "launch_sha256", "arm_file_sha256")
# Present only on a launch that declares the conv-tail fix; then they must not change either.
FIX_FIELDS = ("overlay", "conv_tail_fix")


def series_arm(name):
    """A route launch file, run under the name the runner reads instead of its own unit."""
    arm = arm_runtime.load_arm(name)
    if arm.get("rfc") != "0059":
        raise ValueError(f"{name} is not an RFC-0059 route launch")
    return arm | {"unit": runtime.UNIT}


def save(directory, name, record):
    """Write a new record; never overwrite one."""
    import gate
    path = directory / f"{name}.json"
    with path.open("x"):
        pass
    gate.write(path, {"utc": gate.stamp()} | record)
    return record


def load(directory, name):
    import gate
    return gate.read(directory / f"{name}.json")


def active(unit=runtime.UNIT):
    return subprocess.run(("systemctl", "is-active", "--quiet", unit)).returncode == 0


def enter(directory):
    from gate3_coding import idle_stack
    state = idle_stack(arm_runtime.frozen_manifest())
    return save(directory, "series-entry", {"stack": state})["stack"]


def start(directory, arm):
    entry = load(directory, "series-entry")["stack"]
    manifest = arm_runtime.frozen_manifest()
    # Only the launch the entry verified is stopped: anything else on the unit is not ours to replace.
    live = arm_runtime.frozen_stack(manifest)
    if live["invocation"] != entry["invocation"] or live["queue"] != IDLE:
        raise ValueError("serve-agent is not the idle frozen launch the series entered on")
    arm_runtime.stop(runtime.UNIT)
    state = arm_runtime.launch(arm, manifest)
    if state.get("booted") and state["queue"] != IDLE:
        raise ValueError(f"the route launch is busy before the series: {state['queue']}")
    return save(directory, "series-launch", {"stack": state})["stack"]


def verify(directory, arm, tag):
    """The unit is still the launch the series started: same invocation, argv, config and KV line."""
    if not re.fullmatch(r"[a-z0-9][a-z0-9-]*", tag):
        raise ValueError(f"invalid tag: {tag!r}")
    launch = load(directory, "series-launch")["stack"]
    state = arm_runtime.arm_stack(arm_runtime.frozen_manifest(), arm)
    changed = [field for field in ("invocation", *LAUNCH_FIELDS) if state[field] != launch[field]]
    changed += [field for field in FIX_FIELDS if state.get(field) != launch.get(field)]
    if arm.get("overlay") and (state.get("conv_tail_fix") or {}).get("sha256") != arm["overlay"]["sha256"]:
        changed.append("conv_tail_fix_sha256")
    record = {"tag": tag, "invocation": state["invocation"], "process_argv": state["process_argv"],
              "conv_tail_fix_sha256": (state.get("conv_tail_fix") or {}).get("sha256"),
              "conv_tail_fix_files": (state.get("conv_tail_fix") or {}).get("installed_files"),
              "effective_config_sha256": state["effective_config_sha256"], "kv_capacity": state["kv_capacity"],
              "queue": state["queue"], "queue_idle": state["queue"] == IDLE, "changed": changed,
              "ok": not changed}
    save(directory, f"verify-{tag}", record)
    if changed:
        raise ValueError(f"serve-agent is not the series launch any more: {changed}")
    return record


def restore(directory):
    """Bring back the frozen launch and hold it to the entry baseline. Safe to call at any point."""
    entry = load(directory, "series-entry")["stack"]
    manifest = arm_runtime.frozen_manifest()
    state = None
    if active():
        try:
            state = arm_runtime.frozen_stack(manifest)
        except (ValueError, OSError, KeyError, subprocess.SubprocessError):
            # serve-agent is the route launch, or unhealthy: stop it and start the frozen launch.
            arm_runtime.stop(runtime.UNIT)
    restarted = state is None
    if restarted:
        runtime.restore()
        state = arm_runtime.frozen_stack(manifest)
    changed = [field for field in RESTORE_FIELDS if state[field] != entry[field]]
    proof = arm_runtime.frozen_proof()
    if not proof["untouched"]:
        changed.append("frozen_proof")
    record = {"stack": state, "restarted": restarted, "entry_invocation": entry["invocation"], "changed": changed,
              "frozen_proof": proof,
              "ok": not changed and state["model"]["max_model_len"] == arm_runtime.MAX_LEN}
    name = "series-restore"
    while (directory / f"{name}.json").exists():
        name += "-again"
    save(directory, name, record)
    if not record["ok"]:
        raise ValueError(f"the restored launch differs from the entry baseline: {changed}")
    return record


def main():
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("action", choices=("enter", "start", "verify", "restore", "show"))
    parser.add_argument("directory", type=Path, help="the private series directory staged on the workbench")
    parser.add_argument("--arm", help="route launch in arms/<name>.json")
    parser.add_argument("--tag", help="name of a verification, for example before-1")
    args = parser.parse_args()
    directory = args.directory.resolve()
    if directory.parent != Path("/models/results") or not directory.name.startswith(PREFIX):
        parser.error(f"use the private {PREFIX}<id> directory staged for the series")
    if args.action in ("start", "verify", "show") and not args.arm:
        parser.error(f"{args.action} needs --arm")
    arm = series_arm(args.arm) if args.arm else None
    if args.action == "show":
        env = arm_runtime.merged(arm["env"])
        result = {"arm": arm["arm"], "unit": arm["unit"], "log": str(arm_runtime.log_of(arm)),
                  "unit_environment": env, "process_argv": arm_runtime.launch_argv(env)}
    elif args.action == "enter":
        result = enter(directory)
    elif args.action == "start":
        result = start(directory, arm)
    elif args.action == "verify":
        if not args.tag:
            parser.error("verify needs --tag")
        result = verify(directory, arm, args.tag)
    else:
        result = restore(directory)
    print(json.dumps(result, indent=2))
    return 0 if result.get("booted", True) else 3


if __name__ == "__main__":
    sys.exit(main())
