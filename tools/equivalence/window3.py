#!/usr/bin/env python3
"""Run the single gate/3 coding window under the W38 Herdr guards."""
from pathlib import PurePosixPath
import signal
import subprocess

from gate3_coding import SLOTS
from window import INCUS, OwnerEvents, checked_snapshot, herdr_boundary, read_json, say
from window2 import WRAPPER, no_compute_processes, verify

ROOT = PurePosixPath("/models/results/w38-preflight.lhzNDQ")
GO_AHEAD = "W47 brief at 74021fd and sequencing in main at f0856f1"


def run(source, output):
    def command(action):
        return (*WRAPPER, str(output / "equivalence" / "gate3_coding.py"),
                action, str(source), str(output))

    for path in (source, output):
        mode = subprocess.check_output((*INCUS, "stat", "-c", "%a", str(path)), text=True, timeout=30)
        if mode.strip() != "700":
            raise ValueError(f"{path} must have mode 700")
    guards = OwnerEvents(output / "operator-stop")
    original = restored = None

    def boundary():
        herdr_boundary()
        terminals = read_json(("hc", "ls", "--json"))["terminals"]
        if any(row["address"] == "seat-6e91da" and row["state"] == "live" for row in terminals):
            raise ValueError("W46 is still live")
        if guards.stop.is_set():
            raise ValueError("owner guard interrupted the window")

    def restore():
        try:
            herdr_boundary()
        except (ValueError, OSError, subprocess.SubprocessError) as exc:
            say("closing window after guard change", str(exc))
            guards.request_stop("restore takes precedence when returning the engine")
        active = subprocess.run((*INCUS, "systemctl", "is-active", "--quiet", "serve-agent"),
                                timeout=15).returncode == 0
        if active:
            return checked_snapshot(command("snapshot"), require_idle=False)
        no_compute_processes()
        say(f"restoring original serve-agent launch; queues empty; go-ahead via {GO_AHEAD}")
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
        say(f"window start; go-ahead via {GO_AHEAD}")
        subprocess.run((*INCUS, "systemctl", "stop", "serve-agent"), check=True, timeout=105)
        restored = restore()
        verify(original, restored)
        for key in SLOTS:
            boundary()
            say("NVFP4 coding slot", key, "(report only)" if key == "cents" else "(qualified)")
            subprocess.run(command(key), check=True)
        boundary()
    finally:
        try:
            if original:
                final = restore()
                if restored is None and original["invocation"] == final["invocation"]:
                    say("original serve-agent still active; window entry was interrupted")
                else:
                    verify(original, final)
                    if restored and final["invocation"] != restored["invocation"]:
                        raise ValueError("serve-agent invocation changed during the coding slots")
                    if not guards.stop.is_set() and final["queue"] != {"running": 0.0, "waiting": 0.0}:
                        raise ValueError("serve-agent queue was busy at the end of the window")
        finally:
            if guards.live.is_set():
                say("window end")
            guards.close()


if __name__ == "__main__":
    run(ROOT / "inkling-equivalence-1", ROOT / "inkling-equivalence-3")
