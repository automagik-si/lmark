#!/usr/bin/env python3
"""Launch, snapshot and restore one declared RFC-0058 D arm of serve-agent.

runtime.py is pinned by the frozen gate/1 manifest (source_sha256), so the arm
delta lives here: runtime.py stays byte-identical and still owns the frozen
launch. An arm is one file in arms/<name>.json. `snapshot --arm` fails unless
the live argv differs from the frozen argv by exactly the declared field.

An RFC-0059 route is an arm file with `"rfc": "0059"`: a DSpark launch at
262,144 that changes the variables its route names, and runs as its own unit
instead of serve-agent. `snapshot --arm` holds it to exactly that delta.

A route may also declare the conv-tail fix (RFC-0059 amendment): the files of
`overlay/conv-tail-fix`, installed outside the engine's site-packages in a
directory named after the fix's SHA-256 and put on PYTHONPATH by that unit
only. The frozen launch has no PYTHONPATH, so it cannot import them.
"""
import argparse
import ctypes
import hashlib
import json
import os
from pathlib import Path
import re
import select
import shlex
import subprocess
import sys
import threading
import time

import capacity as arithmetic
import runtime

HERE = Path(__file__).resolve().parent
ARMS = HERE / "arms"
SOURCE = Path("/models/results/w38-preflight.lhzNDQ/inkling-equivalence-1")
FROZEN_ENV = dict(runtime.ENGINE_ENV)
SCRIPT_SHA = "0a94efbbd11528e4e5951dba5b9126900420db909d68c436698b2f94ba43e072"
# The variables /models/run/vllm-nvfp4-tp2-ep2-sm89.sh turns into argv. Any
# other variable in an arm reaches the engine through its process environment.
SCRIPT_KEYS = ("MAX_LEN", "MAX_SEQS", "BATCH", "GPU_UTIL", "KV_BYTES", "EXTRA", "SPEC")
SPEC_CONFIG = '{"method":"dspark","num_speculative_tokens":7,"draft_sample_method":"probabilistic"}'
CLASSES = ("output-identical", "output-changing pending evidence", "own row pending evidence",
           "output-changing until shown lossless; new system row")
MAX_LEN = 262144
KV_BYTES = 5600000000
# RFC-0059 section 1: the unit variables each route changes, and nothing else. Route C is the lead's
# clarification of 2026-11-30: A and B together, gated as route B.
ROUTES = {"A": ("SPEC", "MAX_SEQS", "KV_BYTES"), "B": ("SPEC", "INKLING_CONV_TAIL", "KV_BYTES"),
          "C": ("SPEC", "INKLING_CONV_TAIL", "MAX_SEQS", "KV_BYTES")}
ROUTE_FIELD = "rfc0059_route"
ROUTE_REGATE = {"A": ["gate3a", "fixture-v2"], "B": ["gate3a", "prefix-cache-150k", "fixture-v2"],
                "C": ["gate3a", "prefix-cache-150k", "fixture-v2"]}
# The conv-tail fix: one module, loaded through the vllm.general_plugins entry point beside it.
OVERLAY_SOURCE = HERE / "overlay" / "conv-tail-fix"
OVERLAY_MODULE = "lmark_conv_tail_fix.py"
OVERLAY_ROOT = Path("/models/overlays")
FIX_LINE = re.compile(r"^\((\S+) pid=(\d+)\).*lmark conv-tail fix ([0-9a-f]{64})"
                      r"(: conv-state layers use | installed in pid|: conv-state KV groups managed by )", re.M)
READY = "Application startup complete"
FAILED = ("EngineCore failed to start", "WorkerProc hit an exception")
REFUSALS = ("To serve at least one request", "No available memory for the cache blocks", "peer access",
            "CUDART error", "out of memory", "OutOfMemoryError", "CUDA error", "ValueError", "RuntimeError",
            "AssertionError", "NotImplementedError", "Killed")
KV_LINE = re.compile(r"KV cache size: ([\d,]+) tokens, Maximum concurrency for ([\d,]+) tokens per request: "
                     r"([\d.]+)x")
PROPERTIES = {"ActiveState": "active", "Type": "simple", "Transient": "yes", "KillMode": "control-group",
              "Restart": "no", "StandardOutput": "append", "StandardError": "append"}


def launch_argv(env):
    """The argv the pinned launch script builds from a unit environment."""
    def value(key, default):
        return env.get(key) or default

    argv = [str(runtime.VENV / "bin/python"), str(runtime.VENV / "bin/vllm"), "serve", "/models/nvfp4",
            "--served-model-name", runtime.MODEL, "--host", "0.0.0.0", "--port", "8000",
            "--tensor-parallel-size", "2", "--enable-expert-parallel", "--reasoning-parser", "inkling",
            "--language-model-only", "--max-model-len", value("MAX_LEN", "8448"),
            "--max-num-seqs", value("MAX_SEQS", "32"), "--max-num-batched-tokens", value("BATCH", "1024"),
            "--gpu-memory-utilization", value("GPU_UTIL", "0.98"),
            "--kv-cache-memory-bytes", value("KV_BYTES", "4700000000"), *env.get("EXTRA", "").split()]
    if env.get("SPEC", "0") == "1":
        argv += ["--speculative-config", SPEC_CONFIG]
    return argv


def options(argv):
    """Map each --flag after `vllm serve <model>` to its value, or True for a switch."""
    found = {}
    tokens = argv[4:]
    index = 0
    while index < len(tokens):
        flag = tokens[index]
        if not flag.startswith("--") or flag in found:
            raise ValueError(f"unexpected launch token: {flag}")
        index += 1
        if index < len(tokens) and not tokens[index].startswith("--"):
            found[flag] = tokens[index]
            index += 1
        else:
            found[flag] = True
    return found


def argv_delta(baseline, candidate):
    if baseline[:4] != candidate[:4]:
        raise ValueError("the launch program or model path differs")
    old, new = options(baseline), options(candidate)
    return {"removed": {flag: old[flag] for flag in old if flag not in new},
            "added": {flag: new[flag] for flag in new if flag not in old},
            "changed": {flag: [old[flag], new[flag]] for flag in old if flag in new and old[flag] != new[flag]}}


def merged(env):
    return FROZEN_ENV | env


def load_arm(name, directory=ARMS):
    if not re.fullmatch(r"[a-z0-9][a-z0-9-]*", name):
        raise ValueError(f"invalid arm name: {name!r}")
    path = directory / f"{name}.json"
    arm = json.loads(path.read_text())
    if arm.get("rfc") == "0059":
        return load_route(path, name, arm)
    fields = {"arm", "rfc0058_row", "field", "baseline", "candidate", "class", "env", "argv_delta", "regate"}
    if set(arm) != fields or arm["arm"] != name:
        raise ValueError(f"{path.name}: expected exactly the fields {sorted(fields)} for arm {name}")
    env = arm["env"]
    if (arm["class"] not in CLASSES or type(env) is not dict or len(env) != 1
            or any(type(item) is not str for pair in env.items() for item in pair)
            or any(type(arm[key]) is not str or not arm[key] for key in ("field", "baseline", "candidate"))):
        raise ValueError(f"{path.name}: one string env variable and a known class are required")
    (key, value), = env.items()
    if FROZEN_ENV.get(key) == value:
        raise ValueError(f"{path.name}: the env delta equals the frozen launch")
    delta = argv_delta(launch_argv(FROZEN_ENV), launch_argv(merged(env)))
    if delta != arm["argv_delta"]:
        raise ValueError(f"{path.name}: declared argv delta {arm['argv_delta']} is not what the launch "
                         f"script builds: {delta}")
    if (key in SCRIPT_KEYS) != any(delta.values()):
        raise ValueError(f"{path.name}: a script variable must change argv and any other must not")
    return arm | {"arm_file_sha256": hashlib.sha256(path.read_bytes()).hexdigest()}


def overlay():
    """The conv-tail fix as committed here: each file's SHA-256, and the directory it is installed in."""
    files = {str(path.relative_to(OVERLAY_SOURCE)): hashlib.sha256(path.read_bytes()).hexdigest()
             for path in sorted(OVERLAY_SOURCE.rglob("*")) if path.is_file() and "__pycache__" not in path.parts}
    digest = files[OVERLAY_MODULE]
    return {"name": OVERLAY_SOURCE.name, "module": OVERLAY_MODULE, "sha256": digest, "files": files,
            "pythonpath": str(OVERLAY_ROOT / f"lmark-{OVERLAY_SOURCE.name}.{digest[:16]}")}


def fixed(env):
    """Whether a unit environment loads the conv-tail fix."""
    return "PYTHONPATH" in env


def installed_overlay(declared):
    """The digests of the installed fix. Anything but the declared files, or other content, is refused."""
    root = Path(declared["pythonpath"])
    found = {str(path.relative_to(root)): hashlib.sha256(path.read_bytes()).hexdigest()
             for path in sorted(root.rglob("*")) if path.is_file() and "__pycache__" not in path.parts}
    if found != declared["files"]:
        raise ValueError(f"{root} does not hold exactly the declared conv-tail fix: {found}")
    return found


def install_overlay(declared):
    """Copy the fix into its own directory, never over an existing file, and verify what is there."""
    if declared != overlay():
        raise ValueError("the declared conv-tail fix is not the one staged with this tool")
    root = Path(declared["pythonpath"])
    for name in declared["files"]:
        target = root / name
        target.parent.mkdir(mode=0o755, parents=True, exist_ok=True)
        if not target.exists():
            with target.open("xb") as file:
                file.write((OVERLAY_SOURCE / name).read_bytes())
            target.chmod(0o444)
    return installed_overlay(declared)


def fix_evidence(text, declared):
    """What the last launch in a serve log says about the fix: where it was installed and where it acts."""
    start = text.rfind("non-default args: ")
    events = {": conv-state layers use ": "layer-config", " installed in pid": "installed",
              ": conv-state KV groups managed by ": "manager"}
    rows = [{"process": process, "pid": int(pid), "sha256": digest, "event": events[event]}
            for process, pid, digest, event in FIX_LINE.findall(text[max(start, 0):])]
    # Each worker says so when patch 6 asks for its conv-state layer config; the engine core, which
    # schedules the KV blocks, when it builds the fixed manager.
    workers = sorted({row["process"] for row in rows if row["event"] == "layer-config"})
    cores = sorted({row["process"] for row in rows if row["event"] == "manager"
                    and row["process"].startswith("EngineCore")})
    return {"sha256": declared["sha256"], "lines": rows, "workers_using_the_fix": workers,
            "engine_core_managing": cores,
            "proves_fix_loaded": len(workers) >= 2 and bool(cores)
            and {row["sha256"] for row in rows} == {declared["sha256"]}}


FROZEN_IMPORTS = """
import importlib.util, json, sys
from importlib.metadata import entry_points
from vllm.v1.core.single_type_kv_cache_manager import (
    DFlashSlidingWindowManager, SingleTypeKVCacheManager, SlidingWindowManager)
from vllm.models.inkling.nvidia import sconv_swa_attn as patch6
manager = patch6._ConvTailManager
print(json.dumps({
    "fix_module_found": importlib.util.find_spec("lmark_conv_tail_fix") is not None,
    "general_plugins": sorted(point.name for point in entry_points(group="vllm.general_plugins")),
    "overlay_on_sys_path": [path for path in sys.path if "overlay" in path],
    "patch6_file": patch6.__file__,
    "manager_bases": [base.__qualname__ for base in manager.__bases__],
    "layer_config": manager.layer_config.__func__.__qualname__,
    "layer_config_is_the_engines": manager.layer_config.__func__ is SingleTypeKVCacheManager.layer_config.__func__,
    "dflash_layer_config_wrapped": "layer_config" in vars(DFlashSlidingWindowManager),
    "retention": manager.reachable_block_mask.__func__.__qualname__,
    "hit": manager.find_longest_cache_hit.__func__.__qualname__}))
"""


def frozen_proof():
    """The frozen launch is untouched by the fix: six patch digests, no PYTHONPATH, no fix line in its log,
    and in its own environment the engine's Python finds no fix and imports patch 6's unfixed manager."""
    props, argv, unit_env, environment = unit_state(runtime.UNIT)
    text = runtime.LOG.read_text(errors="replace")
    lines = FIX_LINE.findall(text[max(text.rfind("non-default args: "), 0):])
    env = {key: environment[key] for key in ("PATH", "HOME", "LANG") if key in environment} | FROZEN_ENV | {
        "CUDA_VISIBLE_DEVICES": "", "PYTHONDONTWRITEBYTECODE": "1"}
    done = subprocess.run((argv[0], "-c", FROZEN_IMPORTS), env=env, cwd="/", capture_output=True, text=True,
                          timeout=300, check=True)
    imports = json.loads(done.stdout.strip().splitlines()[-1])
    proof = {"unit": runtime.UNIT, "invocation": props["InvocationID"], "unit_environment": unit_env,
             "pythonpath_in_unit_environment": any(item.startswith("PYTHONPATH=") for item in unit_env),
             "pythonpath_in_process": environment.get("PYTHONPATH"),
             "inkling_conv_tail_in_process": environment.get("INKLING_CONV_TAIL"),
             "fix_lines_in_the_launch_log": len(lines), "patches": patches(),
             "patch_log_sha256": runtime.sha(runtime.PATCH_LOG), "imports": imports}
    proof["untouched"] = (
        not proof["pythonpath_in_unit_environment"] and proof["pythonpath_in_process"] is None and not lines
        and unit_env == [f"{key}={value}" for key, value in FROZEN_ENV.items()]
        and imports["fix_module_found"] is False and not imports["overlay_on_sys_path"]
        and not any("lmark" in name for name in imports["general_plugins"])
        and imports["layer_config_is_the_engines"] is True and imports["dflash_layer_config_wrapped"] is False
        and imports["manager_bases"] == ["DFlashSlidingWindowManager"]
        and imports["retention"].startswith("DFlashSlidingWindowManager.")
        and imports["hit"] == "_ConvTailManager.find_longest_cache_hit")
    return proof


def load_route(path, name, arm):
    """An RFC-0059 route launch: DSpark at 262,144 with the variables its route names."""
    keys = {"arm", "rfc", "route", "unit", "field", "baseline", "candidate", "class", "fields", "env",
            "argv_delta", "regate"}
    declared = arm.get("overlay")
    if declared is not None:
        # RFC-0059 amendment: the fix loads from PYTHONPATH in this unit and nowhere else.
        if arm.get("route") != "C" or declared != overlay() or arm["env"].get("PYTHONPATH") != declared["pythonpath"]:
            raise ValueError(f"{path.name}: `overlay` is the committed conv-tail fix, on route C, and "
                             f"PYTHONPATH is its directory {overlay()['pythonpath']}")
        keys = keys | {"overlay"}
    if set(arm) != keys or arm["arm"] != name or arm["route"] not in ROUTES:
        raise ValueError(f"{path.name}: expected exactly the fields {sorted(keys)} for route launch {name}")
    env = arm["env"]
    if (type(env) is not dict or tuple(env) != ROUTES[arm["route"]] + (("PYTHONPATH",) if declared else ())
            or any(type(value) is not str for value in env.values())
            or env["SPEC"] != "1" or env.get("INKLING_CONV_TAIL", "1") != "1"
            or not all(re.fullmatch(r"[1-9]\d*", env[key]) for key in ("KV_BYTES", "MAX_SEQS") if key in env)):
        raise ValueError(f"{path.name}: route {arm['route']} sets exactly {ROUTES[arm['route']]}, as strings")
    if any(FROZEN_ENV.get(key) == value for key, value in env.items()):
        raise ValueError(f"{path.name}: a route variable equals the frozen launch")
    if (arm["field"] != ROUTE_FIELD or arm["class"] != CLASSES[3] or arm["regate"] != ROUTE_REGATE[arm["route"]]
            or any(type(arm[key]) is not str or not arm[key] for key in ("baseline", "candidate"))
            or not re.fullmatch(r"lmark-[a-z0-9-]+", str(arm["unit"]))):
        raise ValueError(f"{path.name}: a route is a new system row with the RFC-0059 re-gate and its own unit")
    declared = arm["fields"]
    if (type(declared) is not list or [row.get("variable") for row in declared if type(row) is dict] != list(env)
            or any(set(row) != {"variable", "field", "baseline", "candidate"} or row["candidate"] != env[
                row["variable"]] or row["baseline"] != FROZEN_ENV.get(row["variable"], "unset") for row in declared)):
        raise ValueError(f"{path.name}: `fields` names every changed variable with its frozen and route value")
    delta = argv_delta(launch_argv(FROZEN_ENV), launch_argv(merged(env)))
    if delta != arm["argv_delta"]:
        raise ValueError(f"{path.name}: declared argv delta {arm['argv_delta']} is not what the launch "
                         f"script builds: {delta}")
    return arm | {"arm_file_sha256": hashlib.sha256(path.read_bytes()).hexdigest()}


def unit_of(arm):
    """The unit an arm runs as: serve-agent for an RFC-0058 arm, its own unit for an RFC-0059 route."""
    return arm.get("unit", runtime.UNIT)


def log_of(arm):
    unit = unit_of(arm)
    return runtime.LOG if unit == runtime.UNIT else runtime.LOG.with_name(f"{unit}.log")


def unit_state(unit):
    props = dict(line.split("=", 1) for line in runtime.shell(
        "systemctl", "show", unit, *(f"--property={key}" for key in ("MainPID", "ExecStart", "InvocationID",
                                                                     *PROPERTIES))).splitlines())
    if any(props.get(key) != value for key, value in PROPERTIES.items()):
        raise ValueError(f"{unit} properties differ from an authorized launch")
    if not props["ExecStart"].startswith(f"{{ path={runtime.SCRIPT} ; argv[]={runtime.SCRIPT} ;"):
        raise ValueError(f"{unit} does not run the pinned launch script")
    process = Path("/proc") / props["MainPID"]
    argv = (process / "cmdline").read_bytes().rstrip(b"\0").decode().split("\0")
    environment = dict(item.split("=", 1) for item in
                       (process / "environ").read_bytes().decode(errors="replace").split("\0") if "=" in item)
    unit_env = shlex.split(runtime.shell("systemctl", "show", unit, "-p", "Environment", "--value"))
    return props, argv, unit_env, environment


def worker_environment(unit, keys, proc=Path("/proc")):
    """What /proc shows of the named variables in every GPU worker process of a unit.

    The API server is the unit's main process; the model runs in worker processes it spawns, and the
    patched model code reads INKLING_CONV_TAIL there. vLLM renames its engine and worker processes
    (VLLM::Worker_TP0_EP0), and that overwrites the environment block the process started with:
    /proc/<pid>/environ then reads as NUL bytes over the inherited block (seen on the frozen launch,
    where KV_BYTES is not visible in a worker either). So each row says how much of the block is
    zeroed, and None for a variable means "not visible in /proc", not "unset".
    """
    group = runtime.shell("systemctl", "show", unit, "-p", "ControlGroup", "--value")
    pids = sorted(set(runtime.shell("nvidia-smi", "--query-compute-apps=pid", "--format=csv,noheader").split()),
                  key=int)
    rows = {}
    for pid in pids:
        process = proc / pid
        if not group or f"0::{group}" not in (process / "cgroup").read_text().splitlines():
            raise ValueError(f"GPU compute process {pid} does not belong to {unit}")
        raw = (process / "environ").read_bytes()
        environment = dict(item.split("=", 1) for item in raw.decode(errors="replace").split("\0") if "=" in item)
        rows[pid] = {"process": (process / "comm").read_text().strip(), "environ_bytes": len(raw),
                     "zeroed_prefix_bytes": len(raw) - len(raw.lstrip(b"\0")),
                     "visible_names": sorted(environment), "variables": {key: environment.get(key) for key in keys}}
    return rows


def workers_agree(rows, expected):
    """No worker contradicts the declared variables: each reads the value, or its block is zeroed."""
    return bool(rows) and all(
        row["variables"].get(key) == value or (row["variables"].get(key) is None and row["zeroed_prefix_bytes"] > 0)
        for row in rows.values() for key, value in expected.items())


def conv_tail_layout(env, kv):
    """The KV line as proof that the workers ran with INKLING_CONV_TAIL=1.

    The KV layout is built from the specs the worker's model layers return, so the startup line is a
    reading of the worker. With the drafter, the route's byte budget holds one 262,144-token request
    only if the six conv groups are tail-only; without conv-tail the launch is refused.
    """
    length, budget = int(env["MAX_LEN"]), int(env["KV_BYTES"])
    drafter = env.get("SPEC") == "1"
    with_tail = arithmetic.predict(length, kv_bytes=budget, dspark=drafter, conv_tail=True, conv_tail_fix=fixed(env))
    without = arithmetic.predict(length, kv_bytes=budget, dspark=drafter, conv_tail=False)
    layout = {"kv_tokens": kv["tokens"] if kv else None, "kv_tokens_with_conv_tail": with_tail["kv_tokens"],
              "boots_without_conv_tail": without["boots"], "kv_tokens_without_conv_tail": without["kv_tokens"],
              "proves_conv_tail": bool(kv) and kv["tokens"] == with_tail["kv_tokens"]
              and kv["tokens"] != without["kv_tokens"] and not without["boots"]}
    if fixed(env):
        # The fix keeps 17 more blocks per conv group, so the same byte budget reads as fewer tokens.
        unfixed = arithmetic.predict(length, kv_bytes=budget, dspark=drafter, conv_tail=True)
        layout |= {"kv_tokens_without_the_fix": unfixed["kv_tokens"],
                   "proves_conv_tail_fix": layout["proves_conv_tail"] and kv["tokens"] != unfixed["kv_tokens"]}
    return layout


def launch_evidence(text):
    """Read the last launch in a serve log: its config line, startup arguments and KV capacity."""
    found = {"settings": "", "non_default_args": "", "kv_capacity": "", "kv_groups": "", "all_reduce": []}
    for line in text.splitlines():
        if "non-default args: " in line:
            found = {"settings": "", "non_default_args": line.split("non-default args: ", 1)[1].strip(),
                     "kv_capacity": "", "kv_groups": "", "all_reduce": []}
        elif "Initializing a V1 LLM engine" in line and "with config: " in line:
            found["settings"] = line.split("with config: ", 1)[1].strip()
        elif "KV cache size: " in line:
            found["kv_capacity"] = line.split("KV cache size: ", 1)[1].strip()
        elif "kv cache group sizes " in line:
            found["kv_groups"] = line.split("kv cache group sizes ", 1)[1].strip()
        elif "all-reduce backends" in line:
            backends = line.split("] ", 1)[-1].strip()
            if backends not in found["all_reduce"]:
                found["all_reduce"].append(backends)
    return found


def capacity(line):
    """Parse `N tokens, Maximum concurrency for L tokens per request: Cx`."""
    match = KV_LINE.search("KV cache size: " + line)
    if not match:
        raise ValueError(f"unreadable KV capacity line: {line!r}")
    tokens, length, concurrency = match.groups()
    return {"tokens": int(tokens.replace(",", "")), "max_model_len": int(length.replace(",", "")),
            "concurrency": float(concurrency)}


def refusal(text, limit=20):
    """The lines of a failed launch that state why it stopped, oldest first, without repeats."""
    lines = []
    for line in text.splitlines():
        if any(marker in line for marker in REFUSALS + FAILED):
            line = re.sub(r"^\([^)]*\) ", "", line.strip())[:900]
            if line not in lines:
                lines.append(line)
    return lines[:limit]


def queue():
    metrics = {}
    text = runtime.get("/metrics")
    for metric in ("running", "waiting"):
        found = re.findall(rf"^vllm:num_requests_{metric}(?:\{{[^}}]*\}})? ([\d.]+)$", text, re.M)
        if len(found) != 1:
            raise ValueError(f"missing or ambiguous vLLM request counter: {metric}")
        metrics[metric] = float(found[0])
    return metrics


def snapshot(arm=None):
    """Capacity proof 1 and 2 for a declared arm; the frozen snapshot without one."""
    if arm is None:
        return runtime.snapshot()
    env = merged(arm["env"])
    unit, route = unit_of(arm), arm.get("route")
    props, argv, unit_env, environment = unit_state(unit)
    frozen_argv = launch_argv(FROZEN_ENV)
    if argv != launch_argv(env) or argv_delta(frozen_argv, argv) != arm["argv_delta"]:
        raise ValueError(f"{unit} argv does not differ from the frozen argv by exactly {arm['field']}")
    if sorted(unit_env) != sorted(f"{key}={value}" for key, value in env.items()):
        raise ValueError(f"{unit} unit environment differs from the frozen launch plus the declared field")
    passthrough = {key: value for key, value in arm["env"].items() if key not in SCRIPT_KEYS}
    if any(environment.get(key) != value for key, value in passthrough.items()):
        raise ValueError("the declared environment variable did not reach the engine process")
    workers = worker_environment(unit, passthrough) if route and passthrough else {}
    if passthrough and route and not workers_agree(workers, passthrough):
        raise ValueError(f"a GPU worker contradicts the declared environment variable: {workers}")
    launch_sha256 = {path: runtime.sha(path) for path in
                     (runtime.SCRIPT, "/models/run/env.sh", "/models/run/try-serve.sh")}
    if launch_sha256[runtime.SCRIPT] != SCRIPT_SHA:
        raise ValueError("the launch script differs from the one the arm argv was derived from")
    runtime.get("/health")
    (model,) = json.loads(runtime.get("/v1/models"))["data"]
    identity = {key: model[key] for key in ("id", "root", "max_model_len")}
    if identity != {"id": runtime.MODEL, "root": "/models/nvfp4", "max_model_len": MAX_LEN}:
        raise ValueError(f"the arm does not serve {MAX_LEN} tokens: {identity}")
    evidence = launch_evidence(log_of(arm).read_text(errors="replace"))
    settings = evidence["settings"]
    speculative = "speculative_config=None" not in settings
    if not settings or speculative != (bool(route) or arm["field"] == "speculative_config"):
        raise ValueError("the effective speculative config does not match the declared arm")
    # Only a route declares a KV byte budget; every RFC-0058 arm keeps the frozen one.
    kv_bytes = int(env["KV_BYTES"]) if route else KV_BYTES
    if (f"'kv_cache_memory_bytes': {kv_bytes}" not in evidence["non_default_args"]
            or "dtype=torch.bfloat16" not in settings or "kv_cache_dtype=auto" not in settings):
        raise ValueError("the arm changed the KV byte budget or the BF16 KV dtype")
    kv = capacity(evidence["kv_capacity"])
    if kv["max_model_len"] != MAX_LEN or kv["tokens"] < MAX_LEN or kv["concurrency"] < 1.0:
        raise ValueError(f"the arm's KV capacity is below one {MAX_LEN}-token request: {kv}")
    layout = conv_tail_layout(env, kv) if route and "INKLING_CONV_TAIL" in passthrough else None
    if layout and not layout["proves_conv_tail"]:
        raise ValueError(f"the KV line is not the conv-tail layout of the declared launch: {layout}")
    fix = None
    if arm.get("overlay"):
        fix = fix_evidence(log_of(arm).read_text(errors="replace"), arm["overlay"]) | {
            "pythonpath": arm["overlay"]["pythonpath"], "installed_files": installed_overlay(arm["overlay"])}
        if not (fix["proves_fix_loaded"] and layout and layout.get("proves_conv_tail_fix")):
            raise ValueError(f"the conv-tail fix is not proven in the engine log and the KV line: {fix} {layout}")
    declared = {key: arm[key] for key in ("rfc", "route", "fields", "overlay") if key in arm}
    declared |= {"conv_tail_fix": fix} if fix else {}
    return declared | {"arm": arm["arm"], "unit": unit, "field": arm["field"], "baseline": arm["baseline"],
            "candidate": arm["candidate"], "class": arm["class"], "arm_file_sha256": arm["arm_file_sha256"],
            "argv_delta": arm["argv_delta"], "process_environment": passthrough,
            "worker_environment": workers, "conv_tail_layout": layout,
            "invocation": props["InvocationID"], "model": identity, "unit_environment": env,
            "unit_launch": runtime.SCRIPT, "process_argv": argv, "frozen_argv": frozen_argv,
            "effective_config": settings, "effective_config_sha256": hashlib.sha256(settings.encode()).hexdigest(),
            "non_default_args": evidence["non_default_args"], "kv_capacity": evidence["kv_capacity"],
            "kv_capacity_parsed": kv, "kv_groups": evidence["kv_groups"], "all_reduce": evidence["all_reduce"],
            "launch_sha256": launch_sha256, "queue": queue()}


def patches():
    names = re.findall(r"^- \d{4}-\d{2}-\d{2} (.+?\.py):", runtime.PATCH_LOG.read_text(), re.M)
    return [{"path": name, "sha256": runtime.sha(runtime.PACKAGES / name),
             "original_sha256": runtime.sha((runtime.PACKAGES / name).with_suffix(".py.orig"))} for name in names]


def arm_stack(manifest, arm):
    """The arm snapshot on the gate/1 stack: same six patches and launch files, one declared field."""
    expected = manifest["builds"]["candidate"]
    state = snapshot(arm)
    state["patches"] = patches()
    for field in ("patches", "launch_sha256", "unit_launch", "model"):
        if state[field] != expected[field]:
            raise ValueError(f"gate/1 serving stack mismatch on the arm: {field}")
    if state["frozen_argv"] != expected["process_argv"]:
        raise ValueError("the frozen argv this tool derives differs from the gate/1 argv")
    return state


def idle_arm_stack(manifest, arm):
    state = arm_stack(manifest, arm)
    if state["queue"] != {"running": 0.0, "waiting": 0.0}:
        raise ValueError(f"serve-agent queue is busy: {state['queue']}")
    unit = runtime.shell("systemctl", "show", unit_of(arm), "-p", "ControlGroup", "--value")
    pids = runtime.shell("nvidia-smi", "--query-compute-apps=pid", "--format=csv,noheader").split()
    if not unit or not pids or any(
        f"0::{unit}" not in (Path("/proc") / pid / "cgroup").read_text().splitlines() for pid in set(pids)
    ):
        raise ValueError(f"GPU compute processes do not belong exclusively to {unit_of(arm)}")
    return state


def card_usable():
    """MiB a card can actually hold: memory.total minus the driver's memory.reserved.

    memory.used + memory.free + memory.reserved is memory.total, and an allocation fails when
    memory.free reaches zero, so headroom counts from here and not from memory.total.
    """
    rows = runtime.shell("nvidia-smi", "--query-gpu=index,memory.total,memory.reserved",
                         "--format=csv,noheader,nounits")
    cards = {}
    for line in rows.splitlines():
        index, total, reserved = (part.strip() for part in line.split(","))
        cards[index] = {"total_mib": int(total), "reserved_mib": int(reserved),
                        "usable_mib": int(total) - int(reserved)}
    return cards


class CardMemory:
    """Peak memory.used per card, read from one streaming nvidia-smi process."""

    def __init__(self, interval_ms=500):
        self.peak = {}
        self.samples = 0
        self.process = subprocess.Popen(
            ("nvidia-smi", "--query-gpu=index,memory.used", "--format=csv,noheader,nounits",
             f"--loop-ms={interval_ms}"), stdout=subprocess.PIPE, text=True)
        self.thread = threading.Thread(target=self.read, daemon=True)
        self.thread.start()

    def read(self):
        for line in self.process.stdout:
            self.record(line)

    def record(self, line):
        try:
            index, used = (part.strip() for part in line.split(","))
            self.peak[index] = max(self.peak.get(index, 0), int(used))
        except ValueError:
            return
        self.samples += 1

    def close(self):
        self.process.terminate()
        self.process.wait(timeout=10)
        self.thread.join(timeout=10)
        return {"peak_mib_per_card": dict(sorted(self.peak.items())), "samples": self.samples,
                "source": "nvidia-smi memory.used"}

    def __enter__(self):
        return self

    def __exit__(self, *_):
        if self.process.poll() is None:
            self.close()


def wait_startup(log, offset, unit, limit=900, quiet=2, idle=5):
    """Follow one launch's log from offset. Return its outcome and the text it wrote."""
    lib = ctypes.CDLL(None, use_errno=True)
    fd = lib.inotify_init1(os.O_CLOEXEC)
    if fd < 0:
        raise OSError(ctypes.get_errno(), "inotify_init1")
    try:
        if lib.inotify_add_watch(fd, os.fsencode(log), 2) < 0:
            raise OSError(ctypes.get_errno(), f"watch {log}")
        text = ""
        outcome = None
        settle = None
        deadline = time.monotonic() + limit
        with log.open(errors="replace") as lines:
            lines.seek(offset)
            while True:
                text += lines.read()
                now = time.monotonic()
                if outcome is None:
                    if READY in text:
                        return "ready", text
                    if any(marker in text for marker in FAILED):
                        outcome = "failed"
                    elif now >= deadline:
                        return "timeout", text
                    elif select.select([fd], [], [], min(idle, max(0.1, deadline - now)))[0]:
                        os.read(fd, 4096)
                        continue
                    elif subprocess.run(("systemctl", "is-active", "--quiet", unit)).returncode != 0:
                        # The log went quiet and the unit is gone: it exited without a failure line.
                        outcome = "exited"
                    else:
                        continue
                    settle = now + 20
                # Let the traceback finish: return once the log has been quiet for `quiet` seconds.
                if now >= settle or not select.select([fd], [], [], quiet)[0]:
                    return outcome, text + lines.read()
                os.read(fd, 4096)
    finally:
        os.close(fd)


def start(unit, log, env):
    """Start the pinned launch script as a transient unit. Return the log offset of this launch."""
    log.parent.mkdir(parents=True, exist_ok=True)
    with log.open("a"):
        pass
    offset = log.stat().st_size
    subprocess.run(("systemd-run", "--quiet", f"--unit={unit}",
                    *(f"--setenv={key}={value}" for key, value in env.items()),
                    "-p", f"StandardOutput=append:{log}", "-p", f"StandardError=append:{log}", runtime.SCRIPT),
                   check=True)
    return offset


def stop(unit):
    subprocess.run(("systemctl", "stop", unit), timeout=105)
    subprocess.run(("systemctl", "reset-failed", unit), stderr=subprocess.DEVNULL)
    if subprocess.run(("systemctl", "is-active", "--quiet", unit)).returncode == 0:
        raise ValueError(f"{unit} is still active")
    active = runtime.shell("nvidia-smi", "--query-compute-apps=pid", "--format=csv,noheader")
    if active:
        raise ValueError(f"GPU compute still active after stopping {unit}: {active}")


def frozen_manifest():
    import gate
    import gate2
    gate2.pinned(SOURCE / "manifest.json", gate2.MANIFEST_SHA)
    return gate.read(SOURCE / "manifest.json")


def frozen_stack(manifest):
    from gate2_run import stack
    return stack(manifest)


def launch(arm, manifest):
    """Start the arm's unit with the frozen environment plus the arm's delta. Return its snapshot."""
    unit, log = unit_of(arm), log_of(arm)
    for name in {runtime.UNIT, unit}:
        if subprocess.run(("systemctl", "is-active", "--quiet", name)).returncode == 0:
            raise ValueError(f"{name} is active; the window stops it before an arm launch")
    if arm.get("overlay"):
        install_overlay(arm["overlay"])
    with CardMemory() as memory:
        offset = start(unit, log, merged(arm["env"]))
        outcome, text = wait_startup(log, offset, unit)
        startup_memory = memory.close()
    if outcome != "ready":
        stop(unit)
        return {"arm": arm["arm"], "booted": False, "outcome": outcome, "refusal": refusal(text),
                "launch": launch_evidence(text), "startup_memory": startup_memory,
                "unit_environment": merged(arm["env"]), "process_argv": launch_argv(merged(arm["env"])),
                "argv_source": "derived from the pinned launch script"}
    return arm_stack(manifest, arm) | {"booted": True, "startup_memory": startup_memory}


def main():
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=("launch", "snapshot", "restore", "stop", "show", "ready", "frozen-proof"))
    parser.add_argument("--arm", help="arm name in arms/<name>.json")
    parser.add_argument("--output", type=Path, help="private results directory, for ready")
    args = parser.parse_args()
    arm = load_arm(args.arm) if args.arm else None
    if args.action == "show":
        if arm is None:
            parser.error("show needs --arm")
        result = arm | {"unit_environment": merged(arm["env"]), "process_argv": launch_argv(merged(arm["env"]))}
    elif args.action == "stop":
        unit = unit_of(arm) if arm else runtime.UNIT
        stop(unit)
        result = {"stopped": unit}
    elif args.action == "launch":
        if arm is None:
            parser.error("launch needs --arm; the frozen launch is `restore`")
        result = launch(arm, frozen_manifest())
    elif args.action == "snapshot":
        result = arm_stack(frozen_manifest(), arm) if arm else frozen_stack(frozen_manifest())
    elif args.action == "frozen-proof":
        result = frozen_proof()
        print(json.dumps(result, indent=2))
        return 0 if result["untouched"] else 5
    elif args.action == "ready":
        # Window entry: the frozen stack, idle, with GPU compute owned by serve-agent only.
        import gate
        from gate3_coding import idle_stack
        if arm is not None or args.output is None:
            parser.error("ready takes --output and no arm: a window always starts from the frozen launch")
        if (args.output / "operator-stop").exists():
            raise ValueError("operator stopped the window at a request boundary")
        result = idle_stack(frozen_manifest())
        path = args.output / "window-entry.json"
        with path.open("x"):
            pass
        gate.write(path, {"utc": gate.stamp(), "stack": result})
    else:
        # restore always starts the frozen ENGINE_ENV, whatever arm ran before it.
        if arm is not None:
            parser.error("restore takes no arm: it always starts the frozen launch")
        runtime.restore()
        result = frozen_stack(frozen_manifest())
    print(json.dumps(result, indent=2))
    return 0 if result.get("booted", True) else 3


if __name__ == "__main__":
    sys.exit(main())
