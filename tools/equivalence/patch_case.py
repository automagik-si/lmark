"""Prepare, launch, or score an RFC-0058 isolated candidate in gpu-workbench."""
import argparse
import ctypes
import json
import os
from pathlib import Path
import select
import shutil
import subprocess
import sys
import time
import urllib.request

import gate
import runtime

PORT = 18138
ORIGIN = f"http://127.0.0.1:{PORT}"
VLLM_PREFIX = "http://127.0.0.1:8000"
SOURCE_UNIT = Path(runtime.SCRIPT)


def unit(case):
    return f"w38-{case.name}"


def prepare(baseline, case, keep):
    manifest_hash, manifest = gate.load_manifest(baseline)
    patches = manifest["builds"]["candidate"]["patches"]
    case.mkdir(mode=0o700, parents=True)
    overlay = case / "site"
    for package in ("vllm", "triton"):
        shutil.copytree(runtime.PACKAGES / package, overlay / package, symlinks=True,
                        copy_function=os.link, ignore=shutil.ignore_patterns("__pycache__"))
    reverted = []
    for index, patch in enumerate(patches, 1):
        src = overlay / patch["path"]
        if runtime.sha(src) != patch["sha256"]:
            raise ValueError(f"base patch digest changed: {src}")
        if index in keep:
            continue
        original = src.with_suffix(".py.orig")
        if runtime.sha(original) != patch["original_sha256"]:
            raise ValueError(f"original patch digest changed: {original}")
        src.rename(src.with_suffix(".py.patched"))
        shutil.copyfile(original, src)
        reverted.append((index, patch["path"], runtime.sha(src)))
    target = case / "gate"
    target.mkdir(mode=0o700)
    for filename in ("manifest.json", "manifest.sha256", "reference.json"):
        shutil.copyfile(baseline / filename, target / filename)
    (target / "operator-stop").symlink_to(baseline / "operator-stop")
    launch = SOURCE_UNIT.read_text()
    if launch.count("--host 0.0.0.0 --port 8000") != 1:
        raise ValueError("expected original host and port flags")
    launch = launch.replace("--host 0.0.0.0 --port 8000", f"--host 127.0.0.1 --port {PORT}")
    (case / "launch.sh").write_text(launch)
    (case / "launch.sh").chmod(0o700)
    gate.write(case / "isolation.json", {
        "manifest_sha256": manifest_hash, "kept_patches": sorted(keep), "reverted": reverted,
        "original_launch_sha256": runtime.sha(SOURCE_UNIT), "launch_sha256": runtime.sha(case / "launch.sh"),
        "adapter_sha256": runtime.sha(Path(__file__)), "loopback": ORIGIN,
    })


def start(case):
    import re
    log = case / "engine.log"
    log.touch(exist_ok=False)
    lib = ctypes.CDLL(None, use_errno=True)
    fd = lib.inotify_init1(os.O_CLOEXEC)
    if fd < 0 or lib.inotify_add_watch(fd, os.fsencode(log), 2) < 0:
        raise OSError(ctypes.get_errno(), "cannot subscribe to isolated engine log")
    env = runtime.ENGINE_ENV | {
        "PYTHONPATH": str(case / "site"), "PYTHONDONTWRITEBYTECODE": "1",
        "VLLM_CACHE_ROOT": str(case / "vllm-cache"), "TRITON_CACHE_DIR": str(case / "triton-cache"),
        "TORCHINDUCTOR_CACHE_DIR": str(case / "inductor-cache"),
    }
    try:
        subprocess.run(["systemd-run", "--quiet", f"--unit={unit(case)}",
                        *(f"--setenv={k}={v}" for k, v in env.items()),
                        "-p", f"StandardOutput=append:{log}", "-p", f"StandardError=append:{log}",
                        str(case / "launch.sh")], check=True)
        client = urllib.request.build_opener(urllib.request.ProxyHandler({}))
        started = False
        deadline = time.monotonic() + 420
        with log.open() as stream:
            while (left := deadline - time.monotonic()) > 0 and not started:
                for line in stream:
                    if re.search(r"EngineCore failed to start|WorkerProc hit an exception|Traceback \(most recent call last\)", line):
                        return 78
                    if "Application startup complete" in line:
                        started = True
                        break
                if not started:
                    if not select.select([fd], [], [], left)[0]:
                        break
                    os.read(fd, 4096)
        if not started:
            return 78
        with client.open(ORIGIN + "/v1/models", timeout=5) as response:
            (model,) = json.load(response)["data"]
        if model["id"] != runtime.MODEL or model["root"] != "/models/nvfp4" or model["max_model_len"] != 262144:
            raise ValueError("isolated model or limit differs from original")
        status = json.loads((case / "isolation.json").read_text())
        gate.write(case / "isolation.json", status | {"ready_utc": gate.stamp(),
                                                      "model": model["id"], "context": model["max_model_len"]})
        return 0
    finally:
        os.close(fd)


class IsolatedURL(urllib.request.BaseHandler):
    handler_order = 100

    def http_request(self, request):
        if request.full_url != VLLM_PREFIX + "/v1/completions":
            raise ValueError("unexpected isolation request")
        request.full_url = ORIGIN + "/v1/completions"
        return request


def collect(case, jail):
    class Candidate(gate.VLLM):
        def __init__(self, salt):
            super().__init__(salt)
            self.client.add_handler(IsolatedURL())

    gate.VLLM = Candidate
    args = argparse.Namespace(directory=case / "gate", model_dir=Path("/models/nvfp4"),
                              action="candidate", jail=jail)
    gate.collect(args)
    return gate.compare(case / "gate")


def main():
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=["prepare", "start", "collect"])
    parser.add_argument("case", type=Path)
    parser.add_argument("--baseline", type=Path)
    parser.add_argument("--jail", type=Path)
    parser.add_argument("--keep", type=int, nargs="*", default=[])
    args = parser.parse_args()
    if args.action == "prepare":
        prepare(args.baseline, args.case, set(args.keep))
        return 0
    if args.action == "start":
        return start(args.case)
    return collect(args.case, args.jail)


if __name__ == "__main__":
    sys.exit(main())
