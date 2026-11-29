"""Operate controlled SM89 patch arms after an RFC-0058 threshold failure."""
import argparse
import json
from pathlib import PurePosixPath
import signal
import subprocess
import sys

from window import (INCUS, PYTHON, OwnerEvents, checked_snapshot, herdr_boundary,
                    say, verify_restore)

POLL_FREE_RUN = ("env", "PYTHONDONTWRITEBYTECODE=1", "nice", "-n", "15", PYTHON)


def stop_case(name):
    mode = subprocess.check_output((*INCUS, "systemctl", "show", name,
                                    "-p", "LoadState", "--value"), text=True).strip()
    if mode == "loaded":
        subprocess.run((*INCUS, "systemctl", "stop", name), check=True, timeout=105)


def run(baseline, names):
    workspace = baseline.parent
    patch = (*INCUS, *POLL_FREE_RUN, str(workspace / "equivalence/patch_case.py"))
    runtime = (*INCUS, *POLL_FREE_RUN, str(workspace / "equivalence/runtime.py"))
    observed = json.loads(subprocess.check_output((*INCUS, "cat", str(baseline / "result.json"))))
    numerical_failure = (set(observed["groups"]) == {"short", "8k", "150k"}
                         and any(not row["pass"] for row in observed["groups"].values()))
    if not numerical_failure and observed["verdict"] != "differs":
        raise ValueError("isolated reverts require a completed numerical or qualified coding failure")
    manifest = json.loads(subprocess.check_output((*INCUS, "cat", str(baseline / "manifest.json"))))
    patches = manifest["builds"]["candidate"]["patches"]
    all_patches = set(range(1, len(patches) + 1))
    arms = {}
    for name in names:
        if name == "full":
            keep = all_patches
        else:
            selector, raw_num = name.split("-")
            num = int(raw_num)
            if selector == "without" and num in all_patches:
                keep = all_patches - {num}
            elif selector == "prefix" and 0 <= num < len(patches):
                keep = set(range(1, num + 1))
            else:
                raise ValueError(f"invalid patch case {name}")
        case = workspace / "patch-isolation" / name
        subprocess.run((*patch, "prepare", str(case), "--baseline", str(baseline),
                        "--keep", *(str(n) for n in sorted(keep))), check=True)
        arms[name] = case

    owner = OwnerEvents(baseline / "operator-stop")
    original = None
    should_restore = False
    running = None
    signal.signal(signal.SIGTERM, lambda *_: owner.request_stop("operator interruption"))
    signal.signal(signal.SIGINT, lambda *_: owner.request_stop("operator interruption"))
    try:
        for address, ready in owner.ready.items():
            if not ready.wait(timeout=15):
                raise ValueError(f"missing owner event snapshot {address}")
        herdr_boundary()
        original = checked_snapshot((*runtime, "snapshot"))
        owner.live.set()
        if owner.stop.is_set():
            raise ValueError("owner interrupted before patch isolation")
        say("patch isolation window start; owner go-ahead via W38 brief at 7e14cef")
        should_restore = True
        subprocess.run((*INCUS, "systemctl", "stop", "serve-agent"), check=True, timeout=105)
        for name, case in arms.items():
            herdr_boundary()
            if owner.stop.is_set():
                raise ValueError("owner interrupted patch isolation")
            if subprocess.check_output((*INCUS, "nvidia-smi", "--query-compute-apps=pid",
                                        "--format=csv,noheader")).strip():
                raise ValueError("another GPU process is live")
            running = f"w38-{case.name}"
            say("patch case start", name)
            opened = subprocess.run((*patch, "start", str(case)), timeout=445)
            if opened.returncode == 78:
                say("patch case unbootable", name)
            elif opened.returncode:
                raise ValueError(f"patch case startup infrastructure exit {opened.returncode}")
            else:
                if owner.stop.is_set():
                    raise ValueError("owner interrupted before patch scoring")
                scored = subprocess.run((*patch, "collect", str(case),
                                         "--jail", str(workspace / "offline-root")))
                say("patch case result", name, scored.returncode)
            stop_case(running)
            running = None
    finally:
        try:
            if running:
                # A failed ExecStart may have already been unloaded by systemd.
                stop_case(running)
            if should_restore:
                try:
                    herdr_boundary()
                except ValueError as exc:
                    say("guard evidence on restore", exc)
                restored = checked_snapshot((*runtime, "restore"), require_idle=False)
                verify_restore(original, restored)
                say("patch isolation window end")
        finally:
            owner.close()
    return 0


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("baseline", type=PurePosixPath)
    parser.add_argument("cases", nargs="+")
    args = parser.parse_args()
    if (args.baseline.name != "inkling-equivalence-1" or args.baseline.parent.parent != PurePosixPath("/models/results")
        or not args.baseline.parent.name.startswith("w38-preflight.")):
        raise ValueError("invalid W38 baseline path")
    sys.exit(run(args.baseline, args.cases))
