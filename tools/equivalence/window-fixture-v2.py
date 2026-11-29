#!/usr/bin/env python3
"""Run the approved fixture v2 window under the W38 owner and compute guards."""
import argparse
from pathlib import PurePosixPath
import signal
import subprocess

from window import INCUS, OwnerEvents, checked_snapshot, herdr_boundary, read_json, say
from window2 import WRAPPER, no_compute_processes, verify


def run(output, preflight_sha, go_ahead):
    mode = subprocess.check_output((*INCUS, "stat", "-c", "%a", str(output)), text=True, timeout=30)
    if mode.strip() != "700":
        raise ValueError("fixture evidence directory must have mode 700")

    def command(action):
        return (*WRAPPER, str(output / "tools/equivalence/fixture-v2/run.py"),
                action, str(output), preflight_sha)

    guards = OwnerEvents(output / "operator-stop")
    original = restored = None

    def boundary():
        herdr_boundary()
        if guards.stop.is_set():
            raise ValueError("owner guard interrupted the window")

    def restore():
        active = subprocess.run((*INCUS, "systemctl", "is-active", "--quiet", "serve-agent"),
                                timeout=15).returncode == 0
        if active:
            return checked_snapshot(command("snapshot"), require_idle=False)
        no_compute_processes()
        say("restoring the original serve-agent launch")
        return checked_snapshot(command("restore"), require_idle=False)

    def signal_stop(signum, _frame):
        guards.request_stop(f"operator signal {signum}")

    signal.signal(signal.SIGTERM, signal_stop)
    signal.signal(signal.SIGINT, signal_stop)
    try:
        for address, ready in guards.ready.items():
            if not ready.wait(timeout=15):
                raise ValueError(f"no initial owner status from {address}")
        boundary()
        original = checked_snapshot(command("ready"))
        guards.live.set()
        boundary()
        say("window start; lead go-ahead", go_ahead)
        subprocess.run((*INCUS, "systemctl", "stop", "serve-agent"), check=True, timeout=105)
        no_compute_processes()
        boundary()
        subprocess.run(command("q8"), check=True)
        restored = restore()
        verify(original, restored)
        boundary()
        if read_json(command("q8-qualified")):
            if restored["queue"] != {"running": 0.0, "waiting": 0.0}:
                raise ValueError("serve-agent queue became busy before NVFP4")
            boundary()
            subprocess.run(command("nvfp4"), check=True)
            boundary()
        else:
            say("Q8 failed qualification; NVFP4 stage skipped")
    finally:
        try:
            if original:
                final = restore()
                if restored is None and original["invocation"] == final["invocation"]:
                    say("original serve-agent invocation stayed active")
                else:
                    verify(original, final)
                    if restored and restored["invocation"] != final["invocation"]:
                        raise ValueError("serve-agent invocation changed after restore")
                    if not guards.stop.is_set() and final["queue"] != {"running": 0.0, "waiting": 0.0}:
                        raise ValueError("serve-agent queue was busy at the end of the window")
        finally:
            if guards.live.is_set():
                say("window end")
            guards.close()


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("directory", type=PurePosixPath)
    parser.add_argument("--preflight-sha", required=True)
    parser.add_argument("--go-ahead", required=True, help="record the lead's explicit GPU approval")
    args = parser.parse_args()
    if args.directory.parent != PurePosixPath("/models/results") or not args.directory.name.startswith(
        "w53-fixture-v2."
    ):
        parser.error("use the private W53 workbench directory")
    run(args.directory, args.preflight_sha, args.go_ahead)
