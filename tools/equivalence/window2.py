#!/usr/bin/env python3
"""Run the gate/2 engine window from the Herdr build host."""
import argparse
import json
from pathlib import PurePosixPath
import signal
import subprocess
import sys

from window import (INCUS, LD, PYTHON, OwnerEvents, checked_snapshot, herdr_boundary,
                    read_json, say, verify_restore)

ROOT = PurePosixPath("/models/results/w38-preflight.lhzNDQ")
WRAPPER = (*INCUS, "env", "PYTHONDONTWRITEBYTECODE=1", f"LD_LIBRARY_PATH={LD}",
           "CUDA_VISIBLE_DEVICES=0,1", "nice", "-n", "15", PYTHON)
GO_AHEAD = "W45 brief at 877f839"


def no_compute_processes():
    active = subprocess.check_output((*INCUS, "nvidia-smi", "--query-compute-apps=pid",
                                      "--format=csv,noheader"), text=True, timeout=30).strip()
    if active:
        raise ValueError(f"GPU compute still active: {active}")
    say("no GPU compute processes")


def verify(original, restored):
    verify_restore(original, restored)
    if restored["patches"] != original["patches"] or restored["model"]["max_model_len"] != 262144:
        raise ValueError("restored patch digests or model length differ from baseline")


def run(source, output, control):
    tools = output / "equivalence"
    stage = (*WRAPPER, str(tools / "gate2_run.py"))

    def command(action):
        return (*stage, action, str(source), str(output), str(control))

    for path in (source, output):
        mode = subprocess.check_output((*INCUS, "stat", "-c", "%a", str(path)), text=True, timeout=30)
        if mode.strip() != "700":
            raise ValueError(f"{path} must have mode 700")
    guards = OwnerEvents(output / "operator-stop")
    original = restored = None

    def signal_stop(signum, _frame):
        guards.request_stop(f"operator signal {signum}")

    signal.signal(signal.SIGTERM, signal_stop)
    signal.signal(signal.SIGINT, signal_stop)

    def boundary():
        herdr_boundary()
        if guards.stop.is_set():
            raise ValueError("owner guard interrupted the window")

    def restore():
        try:
            herdr_boundary()
        except (ValueError, OSError, subprocess.SubprocessError) as exc:
            say("closing window after guard change", str(exc))
            guards.request_stop("restore takes precedence when returning the engine")
        # If an earlier restore command completed but its readback failed, only verify.
        active = subprocess.run((*INCUS, "systemctl", "is-active", "--quiet", "serve-agent"),
                                timeout=15).returncode == 0
        if active:
            return checked_snapshot(command("snapshot"), require_idle=False)
        no_compute_processes()
        say(f"restoring serve-agent; diagnostic arms exited and queues empty; go-ahead via {GO_AHEAD}")
        return checked_snapshot(command("restore"), require_idle=False)

    try:
        for address, ready in guards.ready.items():
            if not ready.wait(timeout=15):
                raise ValueError(f"no initial event snapshot from {address}")
        boundary()
        original = checked_snapshot(command("ready"))
        guards.live.set()
        if guards.stop.is_set():
            raise ValueError("owner guard denied the engine window")
        say(f"window start; owner go-ahead via {GO_AHEAD}")
        subprocess.run((*INCUS, "systemctl", "stop", "serve-agent"), check=True, timeout=105)
        no_compute_processes()
        boundary()
        say(f"starting Q4 control; queues empty; go-ahead via {GO_AHEAD}")
        subprocess.run(command("control"), check=True)
        no_compute_processes()
        boundary()
        say(f"starting Q8 coding; queues empty; go-ahead via {GO_AHEAD}")
        subprocess.run(command("q8"), check=True)
        restored = restore()
        verify(original, restored)
        boundary()
        if read_json(command("qualified")):
            if restored["queue"] != {"running": 0.0, "waiting": 0.0}:
                raise ValueError("engine queue became busy before the coding stage")
            say("starting NVFP4 coding on verified serve-agent")
            subprocess.run(command("nvfp4"), check=True)
            boundary()
        return 0
    finally:
        try:
            if original:
                final = restore() if restored is None else checked_snapshot(command("snapshot"), require_idle=False)
                if restored is None and original["invocation"] == final["invocation"]:
                    say("original serve-agent still active after window entry was interrupted")
                else:
                    verify(original, final)
            if guards.live.is_set():
                say("window end")
        finally:
            guards.close()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("control", type=PurePosixPath)
    args = parser.parse_args()
    return run(ROOT / "inkling-equivalence-1", ROOT / "inkling-equivalence-2", args.control)


if __name__ == "__main__":
    sys.exit(main())
