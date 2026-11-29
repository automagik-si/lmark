#!/usr/bin/env python3
"""Run the two RFC-0058 arms under the Herdr guard in the approved container."""
import argparse
from datetime import datetime, timezone
import json
import os
from pathlib import Path, PurePosixPath
import signal
import subprocess
import sys
import threading

INCUS = ("incus", "exec", "-T", "gpu-host-os:gpu-workbench", "--project", "arcak-svc", "--")
GUARDS = ("seat-235ed3", "seat-0e3257")
PYTHON = "/models/engines/vllm/.venv/bin/python"
LIB = "/models/engines/llama-mainline"
LD = f"{LIB}/llama-b12774:{LIB}/cudart-llama-b12774-bin-ubuntu-cuda-13.5-x64"


def say(*message):
    print(datetime.now(timezone.utc).isoformat(timespec="seconds"), *message, flush=True)


def read_json(command):
    return json.loads(subprocess.check_output(command, timeout=30))


def herdr_boundary():
    for address in GUARDS:
        terminal = read_json(("hc", "get", address, "--json"))
        state = (terminal.get("status") or {}).get("state")
        say("owner guard", address, state)
        if state not in ("idle", "done", "blocked"):
            raise ValueError(f"owner guard {address} is {state!r}")
    terminals = read_json(("hc", "ls", "--json"))["terminals"]
    runs = [t["address"] for t in terminals if t["state"] == "live" and "/" not in t["address"]
            and ((t.get("name") or "").startswith("lm-") or "lmark" in (t.get("labels") or {}))]
    if runs:
        raise ValueError(f"lmark run terminal live: {runs}")
    say("no lmark run terminals live")


class OwnerEvents:
    def __init__(self, remote_stop):
        self.remote_stop = remote_stop
        self.live = threading.Event()
        self.stop = threading.Event()
        self.done = threading.Event()
        self.ready = {address: threading.Event() for address in GUARDS}
        self.procs = []
        for address in GUARDS:
            proc = subprocess.Popen(("hc", "events", "--terminal", address, "--json"),
                                    stdout=subprocess.PIPE, text=True)
            self.procs.append(proc)
            threading.Thread(target=self.follow, args=(proc, address), daemon=True).start()

    def request_stop(self, reason):
        if not self.stop.is_set():
            say(reason)
            self.stop.set()
            if self.live.is_set():
                subprocess.run((*INCUS, "touch", str(self.remote_stop)), check=True, timeout=30)

    def follow(self, proc, address):
        try:
            for line in proc.stdout:
                message = json.loads(line)
                if "terminals" in message:
                    terminal = next(t for t in message["terminals"] if t["address"] == address)
                    self.ready[address].set()
                    state = (terminal.get("status") or {}).get("state")
                    if state not in ("idle", "done", "blocked"):
                        self.request_stop(f"owner guard {address}: {state!r}")
                    continue
                event = message.get("params") or {}
                if event.get("type") == "status":
                    data = event["data"]
                    state = (data.get("status") or data).get("state")
                    if state == "working":
                        self.request_stop(f"owner guard {address} began working")
                if message.get("method") == "missed" or event.get("type") == "missed":
                    self.request_stop(f"owner guard {address} event stream lost events")
        finally:
            if not self.done.is_set():
                self.request_stop(f"owner guard {address} event stream closed")

    def close(self):
        self.done.set()
        for proc in self.procs:
            proc.terminate()
        for proc in self.procs:
            proc.wait(timeout=10)


def checked_snapshot(command, require_idle=True):
    state = json.loads(subprocess.check_output(command, timeout=360))
    say("engine evidence", json.dumps(state, separators=(",", ":")))
    if require_idle and state["queue"] != {"running": 0.0, "waiting": 0.0}:
        raise ValueError(f"engine queue is busy: {state['queue']}")
    return state


def run(stage, artifact, runtime):
    mode = subprocess.check_output((*INCUS, "stat", "-c", "%a", str(artifact)), text=True).strip()
    if mode != "700":
        raise ValueError("frozen artifact directory must be private")
    guards = OwnerEvents(artifact / "operator-stop")
    original = None
    needs_restore = False
    restored = None

    def signal_stop(signum, _frame):
        guards.request_stop(f"operator signal {signum}")

    signal.signal(signal.SIGTERM, signal_stop)
    signal.signal(signal.SIGINT, signal_stop)
    try:
        for address, ready in guards.ready.items():
            if not ready.wait(timeout=15):
                raise ValueError(f"no initial event snapshot from {address}")
        herdr_boundary()
        original = checked_snapshot((*runtime, "snapshot"))
        if guards.stop.is_set():
            raise ValueError("guard denied the engine window")
        guards.live.set()
        say("window start; owner go-ahead via W38 brief at 7e14cef")
        needs_restore = True
        subprocess.run((*INCUS, "systemctl", "stop", "serve-agent"), check=True, timeout=105)
        active_compute = subprocess.check_output((*INCUS, "nvidia-smi", "--query-compute-apps=pid",
                                                  "--format=csv,noheader"), text=True).strip()
        if active_compute:
            raise ValueError("GPU compute process remained after stopping serve-agent")
        if guards.stop.is_set():
            raise ValueError("owner guard interrupted; reference never started")
        subprocess.run((*stage, "reference", str(artifact),
                        "--reference-binary", str(artifact.parent / "reference"),
                        "--reference-weights", str(artifact.parent / "reference.gguf")), check=True)
        try:
            herdr_boundary()
        except ValueError as exc:
            guards.request_stop(str(exc))
        say("restoring serve-agent; reference has exited")
        restored = checked_snapshot((*runtime, "restore"), require_idle=False)
        needs_restore = False
        verify_restore(original, restored)
        if guards.stop.is_set():
            raise ValueError("owner guard interrupted; candidate never started")
        if restored["queue"] != {"running": 0.0, "waiting": 0.0}:
            raise ValueError("engine became busy before the candidate stage")
        subprocess.run((*stage, "candidate", str(artifact)), check=True)
        return subprocess.run((*stage, "compare", str(artifact))).returncode
    finally:
        try:
            if needs_restore:
                # A restore attempted through systemd can succeed even if its
                # health observation fails. Do not restart a healthy live unit.
                active = subprocess.run((*INCUS, "systemctl", "is-active", "--quiet", "serve-agent"),
                                        timeout=15).returncode == 0
                if active:
                    restored = checked_snapshot((*runtime, "snapshot"), require_idle=False)
                else:
                    say("restoring serve-agent on exit")
                    restored = checked_snapshot((*runtime, "restore"), require_idle=False)
                verify_restore(original, restored)
            elif restored:
                restored = checked_snapshot((*runtime, "snapshot"), require_idle=False)
                verify_restore(original, restored)
        finally:
            guards.close()


def verify_restore(original, restored):
    match_fields = ("model", "unit_environment", "unit_launch", "process_argv",
                    "launch_sha256", "kv_capacity", "effective_config_sha256")
    changed = [field for field in match_fields if original[field] != restored[field]]
    if changed or original["invocation"] == restored["invocation"]:
        raise ValueError(f"restore evidence did not match baseline: {changed}")
    say("serve-agent verified", restored["invocation"], restored["model"]["max_model_len"])


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("artifact", type=PurePosixPath)
    args = parser.parse_args()
    if args.artifact.name != "inkling-equivalence-1" or not args.artifact.parent.name.startswith("w38-preflight."):
        raise ValueError("use the private frozen W38 artifact directory")
    workspace = args.artifact.parent
    if workspace.parent != PurePosixPath("/models/results"):
        raise ValueError("expected workbench /models/results")
    wrapper = (*INCUS, "env", "PYTHONDONTWRITEBYTECODE=1", f"LD_LIBRARY_PATH={LD}",
               "CUDA_VISIBLE_DEVICES=0,1", "nice", "-n", "15", PYTHON)
    stage_script = str(workspace / "equivalence/gate.py")
    runtime_script = str(workspace / "equivalence/runtime.py")
    stage = (*wrapper, stage_script, "--jail", str(workspace / "offline-root"))
    runtime = (*wrapper, runtime_script)
    try:
        return run(stage, args.artifact, runtime)
    finally:
        say("window end")


if __name__ == "__main__":
    sys.exit(main())
