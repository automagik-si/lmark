"""Read serving evidence or restore the verified serve-agent transient unit."""
import argparse
import hashlib
from pathlib import Path
import ctypes
import importlib.metadata
import json
import os
import re
import select
import shlex
import subprocess
import sys
import urllib.request

UNIT = "serve-agent"
SCRIPT = "/models/run/vllm-nvfp4-tp2-ep2-sm89.sh"
LOG = Path("/models/logs/serve-agent.log")
VENV = Path("/models/engines/vllm/.venv")
PACKAGES = VENV / "lib/python3.12/site-packages"
PATCH_LOG = Path("/models/engines/vllm/PATCHES.md")
ENGINE_ENV = {
    "MAX_LEN": "262144", "MAX_SEQS": "16", "KV_BYTES": "5600000000",
    "EXTRA": "--no-async-scheduling --enable-auto-tool-choice --tool-call-parser inkling "
             "--enable-prompt-tokens-details",
}
CLIENT = urllib.request.build_opener(urllib.request.ProxyHandler({}))
MODEL = "thinkingmachines/Inkling-2-Mini"


def shell(*argv):
    return subprocess.check_output(argv, text=True).strip()


def sha(path):
    with Path(path).open("rb") as file:
        return hashlib.file_digest(file, "sha256").hexdigest()


def get(path):
    with CLIENT.open(f"http://127.0.0.1:8000{path}", timeout=5) as response:
        return response.read().decode()


def snapshot():
    args = ("MainPID", "ExecStart", "ActiveState", "InvocationID", "Type", "Transient",
            "KillMode", "Restart", "StandardOutput", "StandardError")
    props = dict(line.split("=", 1) for line in shell(
        "systemctl", "show", UNIT, *(f"--property={arg}" for arg in args),
    ).splitlines())
    expected = {"ActiveState": "active", "Type": "simple", "Transient": "yes",
                "KillMode": "control-group", "Restart": "no",
                "StandardOutput": "append", "StandardError": "append"}
    if any(props.get(key) != value for key, value in expected.items()):
        raise ValueError("serve-agent properties differ from the authorized launch")
    argv = (Path("/proc") / props["MainPID"] / "cmdline").read_bytes().rstrip(b"\0").decode().split("\0")
    expected_argv = [str(VENV / "bin/python"), str(VENV / "bin/vllm"), "serve", "/models/nvfp4",
                     "--served-model-name", MODEL, "--host", "0.0.0.0", "--port", "8000",
                     "--tensor-parallel-size", "2", "--enable-expert-parallel", "--reasoning-parser", "inkling",
                     "--language-model-only", "--max-model-len", "262144", "--max-num-seqs", "16",
                     "--max-num-batched-tokens", "1024", "--gpu-memory-utilization", "0.98",
                     "--kv-cache-memory-bytes", "5600000000", *ENGINE_ENV["EXTRA"].split()]
    if argv != expected_argv or not props["ExecStart"].startswith(f"{{ path={SCRIPT} ; argv[]={SCRIPT} ;"):
        raise ValueError("serve-agent launch differs from the authorized launch")
    env = shlex.split(shell("systemctl", "show", UNIT, "-p", "Environment", "--value"))
    if env != [f"{key}={value}" for key, value in ENGINE_ENV.items()]:
        raise ValueError("serve-agent unit environment differs from the authorized launch")
    get("/health")
    (model,) = json.loads(get("/v1/models"))["data"]
    identity = {key: model[key] for key in ("id", "root", "max_model_len")}
    if identity != {"id": MODEL, "root": "/models/nvfp4", "max_model_len": 262144}:
        raise ValueError("unexpected serve-agent model identity")
    metrics = {}
    for metric in ("running", "waiting"):
        found = re.findall(rf"^vllm:num_requests_{metric}(?:\{{[^}}]*\}})? ([\d.]+)$", get("/metrics"), re.M)
        if len(found) != 1:
            raise ValueError(f"missing or ambiguous vLLM request counter: {metric}")
        metrics[metric] = float(found[0])
    start = "Initializing a V1 LLM engine"
    settings = ""
    capacity = ""
    with LOG.open() as lines:
        for line in lines:
            if start in line and "with config: " in line:
                settings = line.split("with config: ", 1)[1].strip()
            if "GPU KV cache size: " in line:
                capacity = line.split("GPU KV cache size: ", 1)[1].strip()
    if "speculative_config=None" not in settings or not capacity:
        raise ValueError("missing effective vLLM launch evidence")
    settings_sha256 = hashlib.sha256(settings.encode()).hexdigest()
    return {"invocation": props["InvocationID"], "model": identity, "unit_environment": ENGINE_ENV,
            "unit_launch": SCRIPT, "process_argv": argv, "effective_config_sha256": settings_sha256,
            "kv_capacity": capacity, "launch_sha256": {path: sha(path) for path in
                (SCRIPT, "/models/run/env.sh", "/models/run/try-serve.sh")},
            "queue": metrics}


def engine_evidence(args):
    lines = args.hashes.read_text().splitlines()
    weights = dict((name, h) for h, name in (line.split(maxsplit=1) for line in lines))
    q8 = sha(args.reference_weights)
    if q8 != "2da51788d43a17e1f033bec420fa83ba9cb87ac1f0130dc9135a4d2ed2678b68":
        raise ValueError("reference GGUF differs from the recorded conversion input")
    if weights.get("/models/nvfp4/model-00001-of-00001.safetensors") !=             "65e60f51aa1284d4fb022584908c315270334d991828bb774af60584523539d1":
        raise ValueError("candidate weight file differs from the common parent")
    patches = []
    for path in re.findall(r"^- \d{4}-\d{2}-\d{2} (.+?\.py):", PATCH_LOG.read_text(), re.M):
        patched = PACKAGES / path
        patches.append({"path": path, "sha256": sha(patched),
                        "original_sha256": sha(patched.with_suffix(".py.orig"))})
    if not patches:
        raise ValueError("ordered patch list is empty")
    before = snapshot()
    return {
        "candidate": before | {"engine_version": importlib.metadata.version("vllm"), "weight_format": "NVFP4",
                              "patches": patches, "patch_log_sha256": sha(PATCH_LOG),
                              "logprobs_mode": "raw_logprobs (installed default)",
                              "tokenizer_mode": "inkling"},
        "reference": {
            "engine_version": "llama.cpp 1.1.0-dev b12774 171527522610996f5f0acf12334e185156ca8f44",
            "launch": [str(args.reference_binary), "serve", str(args.reference_weights)],
            "adapter_sha256": sha(args.reference_binary), "weight_format": "UD-Q8_K_XL GGUF",
            "gguf_source": "unsloth/Inkling-2-Mini-GGUF@8078d149",
            "gguf_sha256": q8, "kv": "FP16", "context_capacity": 151552,
            "layer_visit_split": [36, 64], "swa_full": False, "prefill_chunk": 64,
            "transport": "local stdin/stdout",
        },
        "parent_checkpoint": {
            "repository": MODEL, "nvfp4_download_revision": "c9d028302cd0f035fdf8e7e91f089a4ce94d2195",
            "reference_base_revision": "ed40e7da",
            "shared_parent_weight_lfs_sha256": weights["/models/nvfp4/model-00001-of-00001.safetensors"],
        },
        "workbench_digests": weights, "test_interpreter": shell("/usr/bin/python3.12", "--version"),
    }


def restore():
    # Subscribe before starting systemd so a fast readiness line cannot be missed.
    lib = ctypes.CDLL(None, use_errno=True)
    fd = lib.inotify_init1(os.O_CLOEXEC)
    if fd < 0:
        raise OSError(ctypes.get_errno(), "inotify_init1")
    try:
        if lib.inotify_add_watch(fd, os.fsencode(LOG), 2) < 0:
            raise OSError(ctypes.get_errno(), "watch serve-agent log")
        with LOG.open() as logfile:
            logfile.seek(0, os.SEEK_END)
            command = ["systemd-run", "--quiet", f"--unit={UNIT}",
                       *(f"--setenv={k}={v}" for k, v in ENGINE_ENV.items()),
                       "-p", f"StandardOutput=append:{LOG}", "-p", f"StandardError=append:{LOG}", SCRIPT]
            subprocess.run(command, check=True)
            import time
            deadline = time.monotonic() + 300
            while (left := deadline - time.monotonic()) > 0:
                for line in logfile:
                    if "Application startup complete" in line:
                        return snapshot()
                    if "EngineCore failed to start" in line or "WorkerProc hit an exception" in line:
                        raise ValueError(f"serve-agent failed during startup; see {LOG}")
                if not select.select([fd], [], [], left)[0]:
                    break
                os.read(fd, 4096)
            return snapshot()
    finally:
        os.close(fd)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=["snapshot", "evidence", "restore"])
    parser.add_argument("--hashes", type=Path)
    parser.add_argument("--reference-binary", type=Path)
    parser.add_argument("--reference-weights", type=Path)
    args = parser.parse_args()
    result = {"snapshot": snapshot, "evidence": lambda: engine_evidence(args), "restore": restore}[args.action]()
    print(json.dumps(result, indent=2))


if __name__ == "__main__":
    sys.exit(main())
