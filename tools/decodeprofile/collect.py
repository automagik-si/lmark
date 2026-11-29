"""Run W49 preflight and capture steps inside gpu-workbench."""
import argparse
import ctypes
import importlib.metadata
import json
import os
from pathlib import Path
import re
import select
import subprocess
from time import monotonic, perf_counter_ns
import urllib.request
import uuid

import overlay
import runtime

MANIFEST = Path("/models/results/w38-preflight.lhzNDQ/inkling-equivalence-1/manifest.json")
MANIFEST_SHA = "7f87b072411efbd053f5bd234ef67f689ab7c954ce740429135c6348763ae311"
PROMPTS = (8192, 150000)
UNIT = "w49-decode-profile"
GPU_UTIL = "0.97"
NSYS = "/usr/local/bin/nsys"
LAUNCH_OPTIONS = ("--trace=cuda,nvtx,osrt,nccl", "--cuda-graph-trace=node", "--nccl-trace=api,gpu",
                  "--cuda-event-trace=true", "--osrt-threshold=1000", "--wait=all")
START_OPTIONS = ("--sample=none", "--cpuctxsw=process-tree")
STOP = "operator-stop"


def write(path, data):
    with path.open("x") as stream:
        json.dump(data, stream, indent=2)
        stream.write("\n")


def frozen():
    if runtime.sha(MANIFEST) != MANIFEST_SHA:
        raise ValueError("gate/1 manifest differs from its recorded digest")
    manifest = json.loads(MANIFEST.read_text())
    for count in PROMPTS:
        prompt = manifest["prompts"][f"trace-{count}"]
        assert len(prompt["ids"]) == prompt["count"] == count
        assert runtime.hashlib.sha256(json.dumps(prompt["ids"], separators=(",", ":")).encode()).hexdigest() == prompt["ids_sha256"]
    return manifest


def snapshot():
    candidate = runtime.snapshot()
    baseline = frozen()["builds"]["candidate"]
    candidate["engine_version"] = importlib.metadata.version("vllm")
    candidate["patches"] = [p | {"sha256": runtime.sha(runtime.PACKAGES / p["path"]),
                                 "original_sha256": runtime.sha((runtime.PACKAGES / p["path"]).with_suffix(".py.orig"))}
                            for p in baseline["patches"]]
    for key in ("model", "unit_environment", "unit_launch", "process_argv", "launch_sha256",
                "kv_capacity", "effective_config_sha256", "engine_version", "patches"):
        if candidate[key] != baseline[key]:
            raise ValueError(f"agent-serving {key} differs from gate/1")
    return candidate


def preflight(output):
    manifest = frozen()
    snapshot()
    overlay.prepare(output, manifest)
    write(output / "preflight.json", {"provisional": True, "fixture_sha256": MANIFEST_SHA,
          "prompt_id_sha256": {count: manifest["prompts"][f"trace-{count}"]["ids_sha256"] for count in PROMPTS},
          "model_weight_sha256": manifest["builds"]["parent_checkpoint"]["shared_parent_weight_lfs_sha256"],
          "nsys": runtime.shell(NSYS, "--version"), "launch_options": LAUNCH_OPTIONS,
          "start_options": START_OPTIONS, "diagnostic_gpu_memory_utilization": GPU_UTIL,
          "warmup": "one identical 65-token request per context",
          "cache": "prefix cache on, unique salt per window and context, fixed across warmup and three passes",
          "source_sha256": {file.name: runtime.sha(file) for file in Path(__file__).parent.glob("*.py")},
          "topology": runtime.shell("nvidia-smi", "topo", "-m"),
          "read_p2p": runtime.shell("nvidia-smi", "topo", "-p2p", "r")})


def wait_started(log, action):
    log.touch(exist_ok=False)
    lib = ctypes.CDLL(None, use_errno=True)
    fd = lib.inotify_init1(os.O_CLOEXEC)
    if fd < 0:
        raise OSError(ctypes.get_errno(), "inotify_init1")
    try:
        if lib.inotify_add_watch(fd, os.fsencode(log), 2) < 0:
            raise OSError(ctypes.get_errno(), "watch diagnostic engine log")
        action()
        deadline = monotonic() + 480
        with log.open() as lines:
            while (remaining := deadline - monotonic()) > 0:
                for line in lines:
                    if any(marker in line for marker in ("EngineCore failed to start",
                                                          "WorkerProc hit an exception",
                                                          "Traceback (most recent call last)")):
                        raise ValueError("diagnostic startup failed; see engine.log")
                    if "Application startup complete" in line:
                        return
                if not select.select([fd], [], [], remaining)[0]:
                    break
                os.read(fd, 4096)
        raise TimeoutError("diagnostic startup timed out; see engine.log")
    finally:
        os.close(fd)


def queues():
    metrics = runtime.get("/metrics")
    for key in ("running", "waiting"):
        values = re.findall(rf"^vllm:num_requests_{key}(?:\{{[^}}]*\}})? ([\d.]+)$", metrics, re.M)
        if len(values) != 1 or float(values[0]) != 0:
            raise ValueError(f"expected empty {key} queue")


def session(output):
    return f"w49-{output.suffix[1:]}"


def start(output):
    if (output / STOP).exists():
        raise ValueError("owner guard interrupted before launch")
    baseline = frozen()["builds"]["candidate"]
    log = output / "engine.log"
    env = runtime.ENGINE_ENV | {"GPU_UTIL": GPU_UTIL, "PYTHONPATH": str(output / "site"), "PYTHONDONTWRITEBYTECODE": "1",
                                "W46_OUTPUT": str(output)}
    command = ["systemd-run", "--quiet", f"--unit={UNIT}",
               *(f"--setenv={k}={v}" for k, v in env.items()),
               "-p", f"StandardOutput=append:{log}", "-p", f"StandardError=append:{log}",
               NSYS, "launch", f"--session={session(output)}", *LAUNCH_OPTIONS, runtime.SCRIPT]
    wait_started(log, lambda: subprocess.run(command, check=True, timeout=30))
    runtime.get("/health")
    (model,) = json.loads(runtime.get("/v1/models"))["data"]
    assert {key: model[key] for key in baseline["model"]} == baseline["model"]
    queues()
    group = runtime.shell("systemctl", "show", UNIT, "--property=ControlGroup", "--value")
    pids = (Path("/sys/fs/cgroup") / group.lstrip("/") / "cgroup.procs").read_text().split()
    argv = baseline["process_argv"].copy()
    utilization = argv.index("--gpu-memory-utilization") + 1
    argv[utilization] = GPU_UTIL
    observed = [pid for pid in pids if Path(f"/proc/{pid}/cmdline").exists()
                and Path(f"/proc/{pid}/cmdline").read_bytes().decode(errors="replace").rstrip("\0").split("\0") == argv]
    if len(observed) != 1:
        raise ValueError("expected 0.97 diagnostic process argv not found in diagnostic cgroup")
    settings = [line.split("with config: ", 1)[1].strip() for line in log.read_text().splitlines()
                if "Initializing a V1 LLM engine" in line and "with config: " in line]
    (config,) = settings
    digest = runtime.hashlib.sha256(config.encode()).hexdigest()
    if digest != baseline["effective_config_sha256"] or not any(
            f"GPU KV cache size: {baseline['kv_capacity']}" in line for line in log.read_text().splitlines()):
        raise ValueError("diagnostic effective configuration changed")
    write(output / "diagnostic.json", {"provisional": True, "pid": int(observed[0]),
          "effective_config_sha256": digest, "argv": argv, "model": baseline["model"],
          "kv_capacity": baseline["kv_capacity"], "unit": UNIT, "session": session(output)})


def nsys(output, action, *options):
    subprocess.run([NSYS, action, f"--session={session(output)}", *options], check=True, timeout=90)


def stop(output):
    sessions = runtime.shell(NSYS, "sessions", "list").splitlines()
    if any(line.split()[-1:] == [session(output)] for line in sessions):
        # Shutdown can return 128 + SIGTERM when the target exits as requested.
        result = subprocess.run([NSYS, "shutdown", f"--session={session(output)}"], timeout=30)
        if result.returncode not in (0, 143, -15):
            raise ValueError(f"diagnostic Nsight shutdown returned {result.returncode}")
    subprocess.run(["systemctl", "stop", UNIT], check=True, timeout=100)


def request(output, count, phase):
    if (output / STOP).exists():
        raise ValueError("owner guard interrupted before request")
    queues()
    tag = f"w46-{count}-{phase}"
    ids = frozen()["prompts"][f"trace-{count}"]["ids"]
    # The primer and all passes use the same salt, isolated from other contexts and windows.
    salt = uuid.uuid5(uuid.NAMESPACE_URL, f"{output}/{count}").hex
    payload = {"model": runtime.MODEL, "prompt": ids, "max_tokens": 65, "temperature": 0,
               "seed": 17, "top_p": 1, "top_k": 0, "min_p": 0, "repetition_penalty": 1,
               "presence_penalty": 0, "frequency_penalty": 0, "stop": [], "stop_token_ids": [],
               "ignore_eos": False, "min_tokens": 0, "add_special_tokens": False,
               "return_token_ids": True, "skip_special_tokens": False, "cache_salt": salt,
               "request_id": tag}
    req = urllib.request.Request("http://127.0.0.1:8000/v1/completions", data=json.dumps(payload).encode(),
                                 headers={"Content-Type": "application/json"})
    if phase == "trace":
        nsys(output, "start", *START_OPTIONS, f"--output={output / tag}")
    try:
        start_ns = perf_counter_ns()
        with runtime.CLIENT.open(req, timeout=360) as response:
            raw = json.load(response)
        elapsed_ns = perf_counter_ns() - start_ns
        (choice,) = raw["choices"]
        usage = raw["usage"]
        assert choice["prompt_token_ids"] == ids and usage["prompt_tokens"] == count
        cached = usage["prompt_tokens_details"]["cached_tokens"]
        write(output / f"{tag}.http.json", {"provisional": True, "prompt_tokens": count,
              "request_ns": start_ns, "response_elapsed_ns": elapsed_ns, "cache_salt": salt,
              "cached_tokens": cached, "ids": choice["token_ids"], "finish_reason": choice["finish_reason"],
              "stop_reason": choice.get("stop_reason")})
        if phase == "prime":
            assert cached == 0
        else:
            assert cached > 0
        print(f"{tag}: prompt {count}, cache {cached}, output {len(choice['token_ids'])}", flush=True)
    finally:
        if phase == "trace":
            nsys(output, "stop")


def main():
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("output", type=Path)
    parser.add_argument("action", choices=("preflight", "snapshot", "start", "request", "stop", "restore"))
    parser.add_argument("--count", type=int, choices=PROMPTS)
    parser.add_argument("--phase", choices=("prime", "before", "trace", "after"))
    args = parser.parse_args()
    output = args.output
    if output.parent != Path("/models/results") or not output.name.startswith("w49-decode.") or output.stat().st_mode & 0o777 != 0o700:
        raise ValueError("expected a private W49 workbench directory")
    if args.action == "snapshot":
        print(json.dumps(snapshot()))
    elif args.action == "restore":
        runtime.restore()
        print(json.dumps(snapshot()))
    elif args.action == "request":
        if args.phase is None or args.count is None:
            parser.error("request requires --count and --phase")
        request(output, args.count, args.phase)
    else:
        {"preflight": preflight, "start": start, "stop": stop}[args.action](output)


if __name__ == "__main__":
    main()
