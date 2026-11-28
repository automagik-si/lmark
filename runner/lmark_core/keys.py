"""Comparability keys (RFC-0001 section 4, RFC-0002 section 5) and the task version (RFC-0004 section 9).

Every key is "sha256:" plus the sha256 of the RFC 8785 canonical JSON of a fixed selection of record fields.
"""
from .jcs import sha256_key

# Harness fields that differ between runs of one configuration: the exact argv (it carries the prompt and the
# jail paths) and the per-file hashes of the profile after warm-up (omp's databases hold ids and timestamps).
HARNESS_RUN_SPECIFIC = ("argv", "profile_files")
# RFC-0002 section 4: serving fields shown not to change the output. Every other serving field counts as
# output-changing until RFC-0009 shows otherwise.
SERVING_OUTPUT_IDENTICAL = ("max_num_batched_tokens", "async_scheduling", "cuda_graphs", "prefix_caching", "relay")
# The runner protocol (RFC-0003): changing the flags, delivery path, t0/t_end definitions, stall window or subagent
# policy starts a new speed series. Flags live in the harness block; the rest is carried by this version and the
# fields of time_key_input()["protocol"].
PROTOCOL_VERSION = "rfc0003/1"


def task_version(manifest):
    return sha256_key({k: manifest[k] for k in ("prompt_sha256", "starter_tree_sha256", "environment")})


def system_key_input(model, harness, serving):
    return {
        "model": model,
        "harness": {k: v for k, v in harness.items() if k not in HARNESS_RUN_SPECIFIC},
        "serving": {k: v for k, v in serving.items() if k not in SERVING_OUTPUT_IDENTICAL},
    }


def config_key_input(harness, serving):
    # "the full harness and serving blocks", minus profile_files, whose database hashes differ on every run, so two
    # runs of one configuration share a config_key.
    return {"harness": {k: v for k, v in harness.items() if k != "profile_files"}, "serving": serving}


def time_key_input(task_ver, config_key, hosts, environment, protocol):
    return {
        "task_version": task_ver,
        "config_key": config_key,
        "hosts": hosts,
        "isolation": environment.get("isolation"),
        "toolchain_digest": environment.get("toolchain_digest"),
        "image_digest": environment.get("image_digest"),
        "limits": environment.get("limits"),
        "protocol": protocol,
    }


def protocol_of(record):
    return {
        "version": PROTOCOL_VERSION,
        "delivery": (record.get("prompt") or {}).get("delivery"),
        "stall_window_s": ((record.get("times") or {}).get("watchdog") or {}).get("stall_window_s"),
    }


def compute_keys(record):
    """(system_key, config_key, time_key) for a measurements record."""
    model = (record.get("run") or {}).get("model")
    harness = record.get("harness") or {}
    serving = record.get("serving") or {}
    sk = sha256_key(system_key_input(model, harness, serving))
    ck = sha256_key(config_key_input(harness, serving))
    tk = sha256_key(time_key_input(record["versions"]["task_version"], ck, record.get("hosts"),
                                   record.get("environment") or {}, protocol_of(record)))
    return sk, ck, tk
