"""Operate the single W52 retry window from an hc-run terminal on the build host."""
import argparse
from pathlib import Path, PurePosixPath
import signal
import subprocess
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "equivalence"))
from window import INCUS, PYTHON, OwnerEvents, checked_snapshot, herdr_boundary, say
from window2 import no_compute_processes, verify

from collect import UNIT

GO_AHEAD = "W52 brief at 95491f9 via lead seat-15b239"
EQUIVALENCE = "/models/results/w38-preflight.lhzNDQ/equivalence"


def operate(output):
    remote = (*INCUS, "env", "PYTHONDONTWRITEBYTECODE=1", f"PYTHONPATH={EQUIVALENCE}",
              "nice", "-n", "15", PYTHON, str(output / "decodeprofile/collect.py"), str(output))
    guards = OwnerEvents(output / "operator-stop")
    original = None
    diagnostic_attempted = False
    stopped = False

    def signal_stop(signum, _frame):
        guards.request_stop(f"operator signal {signum}")

    def boundary():
        herdr_boundary()
        if guards.stop.is_set():
            raise ValueError("owner guard interrupted the window")

    def run(action, *args):
        subprocess.run((*remote, action, *args), check=True)

    signal.signal(signal.SIGINT, signal_stop)
    signal.signal(signal.SIGTERM, signal_stop)
    try:
        for address, ready in guards.ready.items():
            if not ready.wait(timeout=15):
                raise ValueError(f"no initial event snapshot from {address}")
        boundary()
        original = checked_snapshot((*remote, "snapshot"))
        boundary()
        guards.live.set()
        if guards.stop.is_set():
            raise ValueError("owner guard denied the engine window")
        say(f"window start; zero running and waiting; go-ahead via {GO_AHEAD}")
        subprocess.run((*INCUS, "systemctl", "stop", "serve-agent"), check=True, timeout=105)
        stopped = True
        no_compute_processes()
        boundary()
        say(f"starting diagnostic engine; queues empty; go-ahead via {GO_AHEAD}")
        diagnostic_attempted = True
        run("start")
        for count in (8192, 150000):
            for phase in ("prime", "before", "trace", "after"):
                boundary()
                say(f"context {count}, phase {phase}")
                run("request", f"--count={count}", f"--phase={phase}")
        boundary()
    finally:
        try:
            if guards.live.is_set():
                # Attempt the systemd stop even if the collector cannot shut down Nsight.
                try:
                    if diagnostic_attempted:
                        run("stop")
                finally:
                    if diagnostic_attempted:
                        subprocess.run((*INCUS, "systemctl", "stop", UNIT), timeout=105)
                        diagnostic = subprocess.run(
                            (*INCUS, "systemctl", "is-active", "--quiet", UNIT), timeout=15)
                        if diagnostic.returncode == 0:
                            raise ValueError("diagnostic unit remains active after stop")
                    try:
                        herdr_boundary()
                    except (ValueError, OSError, subprocess.SubprocessError) as exc:
                        say(f"guard changed; restoring the owner's engine now: {exc}")
                    active = subprocess.run((*INCUS, "systemctl", "is-active", "--quiet", "serve-agent"),
                                            timeout=15).returncode == 0
                    if active:
                        final = checked_snapshot((*remote, "snapshot"), require_idle=False)
                        if stopped or final["invocation"] != original["invocation"]:
                            verify(original, final)
                    else:
                        no_compute_processes()
                        say(f"restoring serve-agent; diagnostic exited and queues empty; go-ahead via {GO_AHEAD}")
                        final = checked_snapshot((*remote, "restore"), require_idle=False)
                        verify(original, final)
                    readback = checked_snapshot((*remote, "snapshot"), require_idle=False)
                    if readback != final | {"queue": readback["queue"]}:
                        raise ValueError("post-restore readback differs")
                    say("window end")
        finally:
            guards.close()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("output", type=PurePosixPath)
    args = parser.parse_args()
    if args.output.parent != PurePosixPath("/models/results") or not args.output.name.startswith("w52-decode."):
        parser.error("expected a private W52 workbench directory")
    operate(args.output)


if __name__ == "__main__":
    main()
