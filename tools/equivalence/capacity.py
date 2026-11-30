#!/usr/bin/env python3
"""RFC-0058 D capacity proof 3 and 4: one full-length admission request and peak card memory.

`freeze` renders the frozen 262,080-token prompt with the gate/1 long-input generator
(CPU only). `capacity.py <dir>` sends it once to the live engine: greedy, 32 output
tokens, a fresh cache salt. The page arithmetic of the D plan is here too, so a
probe reading can be compared with its prediction.
"""
import argparse
import json
import os
from pathlib import Path
import re
import secrets
import sys

HERE = Path(__file__).resolve().parent
PROMPT_TOKENS = 262080
OUTPUT_TOKENS = 32
SCENARIO = "early"
PROMPT_DIR = Path("/models/results/d-capacity-prompt")
PIN = HERE / "arms" / "capacity-prompt.json"
# Pool pages implied by three measured startups (RFC-0058 "KV capacity arithmetic").
POOL_PAGES = {4700000000: 4482, 5600000000: 5340}
OOM = ("out of memory", "OutOfMemoryError", "CUDA error", "cudaErrorMemoryAllocation")


def cdiv(a, b):
    return -(-a // b)


def in_flight(batched_tokens, async_scheduling):
    """VllmConfig.max_in_flight_tokens: two concurrent batches with async scheduling, else one."""
    return (2 if async_scheduling else 1) * batched_tokens


def pages(length, flight):
    """Worst-case KV pages of one request: one global group, five 1,024-token windows, six conv groups."""
    return cdiv(length, 64) + 5 * (cdiv(1023 + flight, 64) + 1) + 6 * (cdiv(7 + flight, 8) + 1)


def predict(length, batched_tokens=1024, async_scheduling=False, kv_bytes=5600000000):
    """What the startup line should report for a launch without draft reservations."""
    pool = POOL_PAGES[kv_bytes]
    need = pages(length, in_flight(batched_tokens, async_scheduling))
    concurrency = pool / need
    return {"pages_needed": need, "pool_pages": pool, "free_pages": pool - need, "concurrency": concurrency,
            "kv_tokens": int(concurrency * length), "boots": need <= pool}


def largest_chunk(length, kv_bytes=5600000000, step=64):
    """The largest prefill chunk, in steps of 64, that still admits one request of `length`."""
    chunk = 1024
    while pages(length, chunk + step) <= POOL_PAGES[kv_bytes]:
        chunk += step
    return chunk


def counter(text, name):
    """Sum a Prometheus counter over its label sets; None when the engine does not export it."""
    found = re.findall(rf"^{re.escape(name)}(?:_total)?(?:\{{[^}}]*\}})? ([\d.eE+-]+)$", text, re.M)
    return sum(map(float, found)) if found else None


def pinned_prompt():
    import gate
    pin = json.loads(PIN.read_text())
    record = gate.read(PROMPT_DIR / "prompt.json")
    frozen = gate.fixture(record["text"], record["ids"])
    if (frozen != {field: record[field] for field in frozen} or record["count"] != PROMPT_TOKENS
            or any(record[field] != pin[field] for field in ("count", "ids_sha256", "utf8_sha256", "scenario"))):
        raise ValueError("the workbench prompt differs from the committed capacity prompt digests")
    return record


def freeze(model_dir):
    import importlib.metadata
    import gate
    tokenizer = gate.load_tokenizer(model_dir)
    template_file = model_dir / "chat_template.jinja"
    text, ids = gate.long_prompt(tokenizer, template_file.read_text(), PROMPT_TOKENS, SCENARIO)
    record = gate.fixture(text, ids) | {
        "scenario": SCENARIO, "generator": f"{gate.VERSION} long_prompt", "gate_py_sha256": gate.sha(HERE / "gate.py"),
        "tokenizer_sha256": gate.sha(model_dir / "tokenizer.json"), "template_sha256": gate.sha(template_file),
        "versions": {p: importlib.metadata.version(p) for p in ("transformers", "tokenizers", "jinja2")},
        "frozen_utc": gate.stamp()}
    PROMPT_DIR.mkdir(mode=0o700)
    path = PROMPT_DIR / "prompt.json"
    with path.open("x"):
        pass
    gate.write(path, record)
    path.chmod(0o400)
    print(json.dumps({key: value for key, value in record.items() if key not in ("text", "ids")}
                     | {"path": str(path), "file_sha256": gate.sha(path)}, indent=2))


def run(output):
    import gate
    import runtime
    from arm_runtime import CardMemory, queue
    path = output / "capacity.json"
    with path.open("x"):
        pass
    record = pinned_prompt()
    ids = record["ids"]
    if (output / "operator-stop").exists():
        raise ValueError("operator stopped the window at a request boundary")
    if queue() != {"running": 0.0, "waiting": 0.0}:
        raise ValueError("the engine queue is busy before the admission request")
    before = runtime.get("/metrics")
    offset = runtime.LOG.stat().st_size
    result = {"prompt": {field: record[field] for field in ("count", "ids_sha256", "utf8_sha256", "scenario")},
              "max_tokens": OUTPUT_TOKENS, "cache_salt": f"d-capacity:{secrets.token_hex(12)}",
              "utc_start": gate.stamp(), "status": "started"}
    gate.write(path, result)
    error = None
    with CardMemory() as memory:
        try:
            choice = gate.VLLM(result["cache_salt"]).complete(ids, OUTPUT_TOKENS)
            result.update(admitted=True, finish_reason=choice["finish_reason"], tokens=choice["token_ids"],
                          text=choice.get("text"), prompt_tokens=len(choice["prompt_token_ids"]))
        except Exception as exc:  # the refusal text is the reading
            error = exc
            result.update(admitted=False, error=f"{type(exc).__name__}: {exc}"[:2000])
        result["memory"] = memory.close()
    result["utc_end"] = gate.stamp()
    with runtime.LOG.open(errors="replace") as log:
        log.seek(offset)
        written = log.read()
    result["oom_lines"] = [line.strip()[:600] for line in written.splitlines()
                           if any(marker in line for marker in OOM)]
    try:
        after = runtime.get("/metrics")
        result["preemptions"] = (counter(after, "vllm:num_preemptions") or 0.0) - (
            counter(before, "vllm:num_preemptions") or 0.0)
        result["queue_after"] = queue()
    except Exception as exc:
        result["metrics_error"] = f"{type(exc).__name__}: {exc}"[:600]
    checks = {"admitted": result["admitted"], "prompt_tokens": result.get("prompt_tokens") == PROMPT_TOKENS,
              "finished": result.get("finish_reason") in ("stop", "length"),
              "no_preemption": result.get("preemptions") == 0.0, "no_oom_line": not result["oom_lines"]}
    result.update(checks=checks, status="complete", passed=all(checks.values()))
    gate.write(path, result)
    print(json.dumps({key: value for key, value in result.items() if key not in ("tokens",)}, indent=2))
    if error and not isinstance(error, ValueError):
        raise error
    return 0 if result["passed"] else 1


def main():
    os.umask(0o077)
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("output", help="the arm's private results directory, or `freeze`")
    parser.add_argument("--model-dir", type=Path, default=Path("/models/nvfp4"))
    args = parser.parse_args()
    if args.output == "freeze":
        freeze(args.model_dir)
        return 0
    return run(Path(args.output))


if __name__ == "__main__":
    sys.exit(main())
