#!/usr/bin/env python3
"""Open one lead-authorized W38 window for the W50 patch 5 operation test."""
import argparse
import json
from pathlib import Path, PurePosixPath
import signal
import subprocess

from window import INCUS, PYTHON, OwnerEvents, checked_snapshot, herdr_boundary, say
from window2 import ROOT, WRAPPER, no_compute_processes, verify

SOURCE = ROOT / "inkling-equivalence-1"
W48 = ROOT / "inkling-equivalence-3"
HERE = Path(__file__).resolve().parent
STAGED = ("conv_mix_reference.py", "conv_mix_synthetic.py", "conv_mix_capture.py", "conv_mix_optest.py")


def stage():
    path = PurePosixPath(subprocess.check_output(
        (*INCUS, "mktemp", "-d", "/models/results/w50-pre-d.XXXXXX"), text=True, timeout=30,
    ).strip())
    if path.parent != PurePosixPath("/models/results") or not path.name.startswith("w50-pre-d."):
        raise ValueError("unexpected destination for W50 evidence")
    bundle = subprocess.check_output(("tar", "-C", str(HERE), "-cf", "-", *STAGED), timeout=30)
    subprocess.run((*INCUS, "tar", "-xf", "-", "-C", str(path)), input=bundle, check=True, timeout=30)
    return path


def run(output, approval, *, capture_only=False):
    script = str(output / "conv_mix_optest.py")
    snapshot_script = str(W48 / "equivalence/gate3_coding.py")
    env = (f"PYTHONPATH={W48 / 'equivalence'}", "TRITON_NO_PDL=1", "HF_HUB_OFFLINE=1",
           "TRANSFORMERS_OFFLINE=1", "VLLM_ENABLE_V1_MULTIPROCESSING=0", "PYTHONDONTWRITEBYTECODE=1",
           "CUDA_VISIBLE_DEVICES=0,1", "VLLM_WORKER_MULTIPROC_METHOD=spawn")
    unit = output.name.replace(".", "-")
    actions = ("capture",) if capture_only else ("synthetic", "capture")
    guards = OwnerEvents(output / "operator-stop")
    original = None

    def boundary():
        herdr_boundary()
        if guards.stop.is_set():
            raise ValueError("owner guard interrupted the window")

    def snapshot(action):
        return (*WRAPPER, snapshot_script, action, str(SOURCE), str(W48))

    def signal_stop(signum, _frame):
        guards.request_stop(f"operator signal {signum}")

    signal.signal(signal.SIGTERM, signal_stop)
    signal.signal(signal.SIGINT, signal_stop)
    try:
        for address, ready in guards.ready.items():
            if not ready.wait(timeout=15):
                raise ValueError(f"no initial owner status from {address}")
        boundary()
        original = checked_snapshot((*INCUS, "env", *env, "nice", "-n", "15", PYTHON,
                                     script, "entry", str(output), "--source", str(SOURCE)))
        guards.live.set()
        if guards.stop.is_set():
            raise ValueError("owner guard denied the engine window")
        say("window start; lead go-ahead", approval, "private evidence", str(output))
        subprocess.run((*INCUS, "systemctl", "stop", "serve-agent"), check=True, timeout=105)
        for action in actions:
            no_compute_processes()
            boundary()
            say("running", action)
            subprocess.run((*INCUS, "systemd-run", f"--unit={unit}-{action}", "--quiet", "--pipe",
                            "--wait", "--collect", "--property=KillMode=control-group",
                            "--property=RuntimeMaxSec=12min", "env", *env, "nice", "-n", "15",
                            PYTHON, script, action, str(output), "--source", str(SOURCE)),
                           check=True, timeout=750)
        no_compute_processes()
        boundary()
    finally:
        try:
            if original is not None:
                for action in actions:
                    name = f"{unit}-{action}"
                    active = subprocess.run((*INCUS, "systemctl", "is-active", "--quiet", name),
                                            timeout=15).returncode == 0
                    if active:
                        subprocess.run((*INCUS, "systemctl", "stop", name), check=True, timeout=105)
                active = subprocess.run((*INCUS, "systemctl", "is-active", "--quiet", "serve-agent"),
                                        timeout=15).returncode == 0
                if active:
                    final = checked_snapshot(snapshot("snapshot"), require_idle=False)
                else:
                    no_compute_processes()
                    final = checked_snapshot(snapshot("restore"), require_idle=False)
                if final["invocation"] == original["invocation"]:
                    for field in ("process_argv", "patches", "effective_config_sha256", "launch_sha256",
                                  "unit_environment", "model"):
                        if original[field] != final[field]:
                            raise ValueError(f"running agent stack changed: {field}")
                else:
                    verify(original, final)
                proven = checked_snapshot(snapshot("snapshot"), require_idle=False)
                if {k: v for k, v in final.items() if k != "queue"} != {
                    k: v for k, v in proven.items() if k != "queue"
                }:
                    raise ValueError("post-window stack readback differs from restoration")
        finally:
            if guards.live.is_set():
                say("window end")
            guards.close()

    # The file replay is CPU-only and runs after restoring serve-agent.
    subprocess.run((*INCUS, "env", *env, "CUDA_VISIBLE_DEVICES=", "nice", "-n", "15", PYTHON,
                    script, "check-captures", str(output)), check=True, timeout=300)
    verdict = True
    for arm in (("captured",) if capture_only else ("synthetic", "captured")):
        evidence = json.loads(subprocess.check_output((*INCUS, "cat", str(output / f"{arm}.json")), timeout=30))
        say(arm, "evidence", json.dumps(evidence, separators=(",", ":")))
        verdict = verdict and all("mismatch" not in row and "state_mismatch" not in row for row in evidence.values())
    if not verdict:
        raise ValueError("patch 5 mismatch; see the case evidence")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--lead-go", required=True, help="reference to the lead's explicit authorization")
    parser.add_argument("--capture-only", action="store_true", help="use the previously completed synthetic arm")
    args = parser.parse_args()
    run(stage(), args.lead_go, capture_only=args.capture_only)
