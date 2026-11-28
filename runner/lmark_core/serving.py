"""The serving block (RFC-0002 section 3), read from the engine: /v1/models through the relay, and read-only commands
in the inference container (`incus exec -T gpu-host-os:gpu-workbench --project arcak-svc -- ...`). Nothing here starts,
stops or reconfigures anything."""
import json
import subprocess
import urllib.request

INCUS = ["incus", "exec", "-T", "gpu-host-os:gpu-workbench", "--project", "arcak-svc", "--"]
RELAY_MODELS = "http://127.0.0.1:18000/v1/models"

# Runs inside the container with the system python3. Read-only: cat, stat, sha256 of files, systemctl show.
REMOTE = r'''
import glob, hashlib, json, os, re, subprocess
def sha(p):
    try:
        h = hashlib.sha256()
        with open(p, "rb") as f:
            for b in iter(lambda: f.read(1 << 20), b""): h.update(b)
        return h.hexdigest()
    except OSError:
        return None
def sh(*a):
    try: return subprocess.run(a, capture_output=True, text=True, timeout=60).stdout
    except Exception: return ""
out = {}
show = sh("systemctl", "show", "serve-agent", "-p", "MainPID", "-p", "ExecStart", "-p", "Environment",
          "-p", "ActiveState", "-p", "NRestarts", "--no-pager")
props = dict(l.split("=", 1) for l in show.splitlines() if "=" in l)
out["unit"] = {k: props.get(k) for k in ("ActiveState", "NRestarts", "Environment")}
m = re.search(r"path=(\S+)", props.get("ExecStart", ""))
script = m.group(1) if m else None
out["launch_script"] = script
out["launch_script_sha256"] = sha(script) if script else None
out["helper_scripts"] = {p: sha(p) for p in ("/models/run/try-serve.sh", "/models/run/env.sh")}
pid = props.get("MainPID", "0")
try:
    out["cmdline"] = open(f"/proc/{pid}/cmdline", "rb").read().decode(errors="replace").split("\0")[:-1]
except OSError:
    out["cmdline"] = None
sp = glob.glob("/models/engines/vllm/.venv/lib/python3*/site-packages")
sp = sp[0] if sp else None
dist = glob.glob(sp + "/vllm-*.dist-info") if sp else []
out["engine_version"] = os.path.basename(dist[0])[len("vllm-"):-len(".dist-info")] if dist else None
patches = []
try:
    for line in open("/models/engines/vllm/PATCHES.md"):
        mm = re.match(r"-\s+\d{4}-\d{2}-\d{2}\s+([\w./-]+\.py):", line)
        if mm:
            rel = mm.group(1)
            patches.append({"name": rel, "sha256": sha(os.path.join(sp, rel)) if sp else None})
except OSError:
    pass
out["patches"] = patches
out["patches_md_sha256"] = sha("/models/engines/vllm/PATCHES.md")
ck = "/models/nvfp4"
out["checkpoint_files"] = {f: sha(os.path.join(ck, f)) for f in ("config.json", "hf_quant_config.json",
    "model.safetensors.index.json", "generation_config.json", "chat_template.jinja", "tokenizer_config.json")}
out["weight_sizes"] = {os.path.basename(p): os.path.getsize(p) for p in glob.glob(ck + "/*.safetensors")}
try: out["generation_config"] = json.load(open(ck + "/generation_config.json"))
except Exception: out["generation_config"] = None
try:
    out["quant_algo"] = (json.load(open(ck + "/config.json")).get("quantization_config") or {}).get("quant_algo")
except Exception: out["quant_algo"] = None
try:
    tpl = open(ck + "/chat_template.jinja").read()
    mm = re.search(r"set effort_map = (\{[^}]*\})", tpl)
    out["effort_map"] = json.loads(mm.group(1)) if mm else None
    mm = re.search(r"else ([0-9.]+) -%\}", tpl)
    out["effort_default"] = float(mm.group(1)) if mm else None
except Exception: out["effort_map"] = None
log = "/models/logs/serve-agent.log"
kv = cfg = None
try:
    with open(log, errors="replace") as f:
        for line in f:
            if "GPU KV cache size" in line: kv = line
            if cfg is None and "with config:" in line: cfg = line
except OSError: pass
out["kv_line"] = kv
out["config_line"] = cfg[:6000] if cfg else None
out["gpus"] = sh("nvidia-smi", "--query-gpu=index,name,memory.total,driver_version", "--format=csv,noheader,nounits")
out["cpu"] = next((l.split(":", 1)[1].strip() for l in open("/proc/cpuinfo") if l.startswith("model name")), None)
out["container_threads"] = os.cpu_count()
out["kernel"] = os.uname().release  # a container shares the host kernel
out["container_mem_kb"] = next((int(l.split()[1]) for l in open("/proc/meminfo") if l.startswith("MemTotal")), None)
print(json.dumps(out))
'''


def relay_models(url=RELAY_MODELS, timeout=20):
    with urllib.request.urlopen(url, timeout=timeout) as r:
        return json.loads(r.read())


def remote_facts(timeout=180):
    p = subprocess.run(INCUS + ["python3", "-c", REMOTE], capture_output=True, text=True, timeout=timeout)
    if p.returncode != 0:
        raise RuntimeError(f"incus exec failed rc={p.returncode}: {p.stderr.strip()[-300:]}")
    return json.loads(p.stdout)


def _flag(argv, name):
    if not argv:
        return None
    for i, a in enumerate(argv):
        if a == name and i + 1 < len(argv):
            return argv[i + 1]
        if a.startswith(name + "="):
            return a.split("=", 1)[1]
    return None


def _cfg(line, key):
    import re
    if not line:
        return None
    m = re.search(r"[ ,]" + re.escape(key) + r"=([^,]+)", line)
    return m.group(1).strip() if m else None


def _int(x):
    try:
        return int(str(x).replace(",", ""))
    except (TypeError, ValueError):
        return None


def serving_block(facts, models, missing):
    """Build the serving block from remote facts and the /v1/models answer; add null-rule entries to missing."""
    import hashlib
    import re
    argv = facts.get("cmdline")
    cfg = facts.get("config_line")
    tp = _int(_flag(argv, "--tensor-parallel-size"))
    ep = tp if argv and "--enable-expert-parallel" in argv else (1 if argv else None)
    dtype = _cfg(cfg, "dtype")
    kvd = _cfg(cfg, "kv_cache_dtype")
    kv_dtype = ("bf16" if dtype and "bfloat16" in dtype else dtype) if kvd == "auto" else kvd
    kvm = re.search(r"GPU KV cache size: ([\d,]+) tokens", facts.get("kv_line") or "")
    patches = facts.get("patches") or []
    have = [p for p in patches if p.get("sha256")]
    pset = hashlib.sha256("".join(f"{p['sha256']}  {p['name']}\n" for p in sorted(have, key=lambda p: p["name"]))
                          .encode()).hexdigest() if have and len(have) == len(patches) else None
    ckf = facts.get("checkpoint_files") or {}
    ck_sha = None
    if ckf and all(ckf.values()):
        lines = "".join(f"{v}  {k}\n" for k, v in sorted(ckf.items()))
        lines += "".join(f"size {v}  {k}\n" for k, v in sorted((facts.get("weight_sizes") or {}).items()))
        ck_sha = hashlib.sha256(lines.encode()).hexdigest()
    mlist = (models or {}).get("data") or []
    gen = facts.get("generation_config") or {}
    gpus = []
    for line in (facts.get("gpus") or "").strip().splitlines():
        parts = [x.strip() for x in line.split(",")]
        if len(parts) == 4:
            gpus.append({"index": _int(parts[0]), "model": parts[1].replace("NVIDIA GeForce ", ""),
                         "vram_gib": round(int(parts[2]) / 1024, 2), "driver": parts[3]})
    graphs = _cfg(cfg, "enforce_eager")
    s = {
        "kind": "local",
        "engine": "vllm" if facts.get("engine_version") else None,
        "engine_version": facts.get("engine_version"),
        "engine_commit": (re.search(r"\+g([0-9a-f]+)", facts.get("engine_version") or "") or [None, None])[1],
        "patches": patches,
        "patch_set_sha256": pset,
        "launch_script_sha256": facts.get("launch_script_sha256"),
        "launch_argv": argv,
        "checkpoint": (mlist[0].get("root") if mlist else None) or _flag(argv, "serve"),
        "checkpoint_sha256": ck_sha,
        "quantisation": (facts.get("quant_algo") or "").lower() or None,
        "tensor_parallel": tp,
        "expert_parallel": ep,
        "pipeline_parallel": _int(_cfg(cfg, "pipeline_parallel_size")),
        "kv_dtype": kv_dtype,
        "kv_cache_bytes": _int(_flag(argv, "--kv-cache-memory-bytes")),
        "kv_cache_tokens": _int(kvm.group(1)) if kvm else None,
        "max_model_len": mlist[0].get("max_model_len") if mlist else None,
        "max_num_seqs": _int(_flag(argv, "--max-num-seqs")),
        "max_num_batched_tokens": _int(_flag(argv, "--max-num-batched-tokens")),
        "async_scheduling": (False if "--no-async-scheduling" in argv else (True if "--async-scheduling" in argv
                                                                            else None)) if argv else None,
        "cuda_graphs": (graphs == "False") if graphs in ("True", "False") else None,
        "prefix_caching": (_cfg(cfg, "enable_prefix_caching") == "True") if _cfg(cfg, "enable_prefix_caching")
        else None,
        "speculative_decoding": None if _cfg(cfg, "speculative_config") == "None" else {
            "method": None, "draft": _cfg(cfg, "speculative_config"), "num_tokens": None, "lossless_shown": False},
        "language_model_only": ("--language-model-only" in argv) if argv else None,
        "sampling": {
            "sent": {"temperature": None, "top_p": None, "top_k": None, "min_p": None, "max_tokens": None},
            "server_default": {"temperature": gen.get("temperature"), "top_p": gen.get("top_p"),
                               "top_k": gen.get("top_k"), "min_p": gen.get("min_p"), "max_tokens": None},
            "source": "server_default from the checkpoint's generation_config.json; sent is filled from the profile",
        },
        "reasoning_effort_map": {
            "parameter": "reasoning_effort",
            "levels": facts.get("effort_map"),
            "source": "chat_template.jinja sha256 " + str(ckf.get("chat_template.jinja")) +
                      f"; default when none is sent: {facts.get('effort_default')}; omp sends --thinking as "
                      "reasoning_effort (models.yml compat.supportsReasoningEffort)",
        },
        "relay": {"route": "127.0.0.1:18000 on the build host > one `incus exec` pump per connection > "
                           "container 127.0.0.1:8000", "auth": "none", "hops": 2},
        "gpus": gpus or None,
        "models_endpoint": {"url": RELAY_MODELS, "ids": [m.get("id") for m in mlist] if mlist else None,
                            "max_model_len": mlist[0].get("max_model_len") if mlist else None},
        "api": None,
    }
    if s["speculative_decoding"] is None:
        missing.append({"field": "serving.speculative_decoding", "reason": "not used: speculative_config=None"})
    missing.append({"field": "serving.api", "reason": "not applicable: local engine"})
    for k in ("temperature", "top_p", "top_k", "min_p", "max_tokens"):
        if s["sampling"]["sent"][k] is None:
            missing.append({"field": f"serving.sampling.sent.{k}",
                            "reason": "not captured on the wire (relay capture is RFC-0016); see harness profile"})
        if s["sampling"]["server_default"][k] is None:
            missing.append({"field": f"serving.sampling.server_default.{k}",
                            "reason": "not in generation_config.json; the engine's built-in default applies"})
    for k, v in s.items():
        if v is None and not any(m["field"] == f"serving.{k}" for m in missing):
            missing.append({"field": f"serving.{k}", "reason": "not readable from the engine (read-only probe)"})
    for i, p in enumerate(patches):
        if p.get("sha256") is None:
            missing.append({"field": f"serving.patches.{i}.sha256", "reason": "patched file not found in the venv"})
    return s


def null_serving(reason):
    keys = ["kind", "engine", "engine_version", "engine_commit", "patches", "patch_set_sha256",
            "launch_script_sha256", "launch_argv", "checkpoint", "checkpoint_sha256", "quantisation",
            "tensor_parallel", "expert_parallel", "pipeline_parallel", "kv_dtype", "kv_cache_bytes", "kv_cache_tokens",
            "max_model_len", "max_num_seqs", "max_num_batched_tokens", "async_scheduling", "cuda_graphs",
            "prefix_caching", "speculative_decoding", "language_model_only", "sampling", "reasoning_effort_map",
            "relay", "gpus", "models_endpoint", "api"]
    return {k: None for k in keys}, [{"field": f"serving.{k}", "reason": reason} for k in keys]
