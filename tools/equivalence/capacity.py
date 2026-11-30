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
# One KV page holds one group of 8 layers on the frozen launch: 1 MiB.
PAGE_BYTES = 1048576
PAGE_LAYERS = 8
# DSpark, 7 drafts: the drafts each step verifies and the slots each allocation backs past its target tokens.
DRAFTS = 7
# The conv-tail fix (RFC-0059 amendment) backs the conv block that ends on every prefix-cache hit boundary.
BOUNDARY_TOKENS = 64
CONV_BLOCK = 8
# Card memory anchors for RFC-0059, MiB of nvidia-smi memory.used on card 0 (card 1 reads 16 more).
CARD_MIB = 16380
# The driver reserves 381 MiB on card 0 and 384 on card 1, so 15,999 and 15,996 MiB are allocatable. Both
# out-of-memory failures seen so far (W55's DSpark at 8,448, W57's route A) stopped at 15,986 to 15,994.
RESERVED_MIB = 381
HEADROOM_MIB = 150
DSPARK_READY_MIB = 12990        # W56: DSpark, MAX_LEN 8448, KV_BYTES 2e9, MAX_SEQS 16, at ready
DSPARK_READY_KV_BYTES = 2000000000
DSPARK_GRAPH_MIB = 1003         # W56 engine log: "Graph capturing finished ..., took 0.98 GiB" (67 graphs)
ADMISSION_MIB = 204             # W55: frozen launch, 15,334 after the 262,080-token request, 15,130 at startup
# Read in the W57 probe window (2026-11-30), where no route booted:
SMALL_GRAPH_MIB = 184           # route A at MAX_SEQS 1: "Graph capturing finished ..., took 0.18 GiB" (7 graphs)
# "Model loading took" at 262,144 with the drafter, over the 9.33 GiB it took at 8,448 (W56).
LOAD_MIB = {False: 82, True: 123}   # route A 9.41 GiB; with conv-tail 9.45 GiB


def cdiv(a, b):
    return -(-a // b)


def in_flight(batched_tokens, async_scheduling):
    """VllmConfig.max_in_flight_tokens: two concurrent batches with async scheduling, else one."""
    return (2 if async_scheduling else 1) * batched_tokens


def page_bytes(dspark=False):
    """Bytes of one KV page. The drafter adds a ninth full-attention layer, so vLLM pads every group
    from 8 to 9 layers (engine log: "Add 6 / 5 / 7 padding layers") and the page grows to 9/8 MiB."""
    return PAGE_BYTES * (PAGE_LAYERS + 1 if dspark else PAGE_LAYERS) // PAGE_LAYERS


def tail_pages(window, block, drafts, lookahead, steps=1):
    """DFlashSlidingWindowManager's tail bound: one tail for the processed prefix and one per in-flight step."""
    return (steps + 1) * (cdiv(window + drafts * steps + lookahead, block) + 1)


def boundary_pages(window):
    """Blocks the conv-tail fix adds to a conv group: one per hit boundary inside the blocks a request can
    hold at once, which span at most the plain sliding-window bound (`ConvTailBoundaryManager`)."""
    return cdiv(window, BOUNDARY_TOKENS // CONV_BLOCK)


def pages(length, flight, dspark=False, conv_tail=False, conv_tail_fix=False):
    """Worst-case KV pages of one request: one global group, five 1,024-token windows, six conv groups.

    DSpark adds a thirteenth group, the drafter's own 1,024-token window (a tail-only manager).
    INKLING_CONV_TAIL=1 moves the six conv groups to the same tail-only manager with an 8-token window.
    The conv-tail fix keeps that and adds the boundary blocks: 17 per group at a 1,024-token chunk.
    """
    if conv_tail_fix and not conv_tail:
        raise ValueError("the conv-tail fix only exists with conv-tail on")
    drafts = DRAFTS if dspark else 0
    conv = cdiv(7 + flight, 8) + 1
    if conv_tail:
        window = cdiv(7 + flight + drafts, 8) + 1
        conv = min(window, tail_pages(8, 8, drafts, drafts))
        if conv_tail_fix:
            conv = min(window, conv + boundary_pages(window))
    total = cdiv(length, 64) + 5 * (cdiv(1023 + flight, 64) + 1) + 6 * conv
    if dspark:
        total += min(cdiv(1023 + flight + drafts, 64) + 1, tail_pages(1024, 64, drafts, drafts))
    return total


def predict(length, batched_tokens=1024, async_scheduling=False, kv_bytes=5600000000, dspark=False,
            conv_tail=False, conv_tail_fix=False):
    """What the startup line should report for a launch."""
    size = page_bytes(dspark)
    pool = kv_bytes // size
    need = pages(length, in_flight(batched_tokens, async_scheduling), dspark, conv_tail, conv_tail_fix)
    concurrency = pool / need
    return {"pages_needed": need, "pool_pages": pool, "free_pages": pool - need, "concurrency": concurrency,
            "kv_tokens": int(concurrency * length), "boots": need <= pool, "page_bytes": size,
            "bytes_needed": need * size}


def dspark_graphs(max_seqs):
    """CUDA graphs a DSpark launch captures: their count and the tokens they cover (vLLM `_set_cudagraph_sizes`).

    A decode step is 8 tokens per request, so the piecewise sizes run to min(16 * max_seqs, 512); the
    engine also captures one full decode graph and one drafter graph per request count up to max_seqs.
    """
    width = DRAFTS + 1
    limit = min(max_seqs * width * 2, 512, 1024)
    sizes = {n for n in (1, 2, 4) if n <= limit} | set(range(8, min(limit + 1, 256), 8)) | set(
        range(256, limit + 1, 16))
    counts = {n for n in (1, 2, 4) if n <= max_seqs} | set(range(8, min(max_seqs + 1, 256), 8)) | {max_seqs}
    sizes |= {n * width for n in counts if n * width <= limit}
    requests = max_seqs * (max_seqs + 1) // 2
    return {"piecewise": len(sizes), "full": max_seqs, "drafter": max_seqs,
            "count": len(sizes) + 2 * max_seqs, "tokens": sum(sizes) + width * requests + requests}


def predict_memory(kv_bytes, max_seqs=16, conv_tail=False):
    """Peak card memory of a DSpark launch at 262,144 (card 0, MiB), and what stays allocatable.

    Starts from W56's reading at 8,448 and adds the KV pool byte for byte. Graph memory runs on a line
    through the two launches that finished capturing: 184 MiB for 7 graphs and 1,003 MiB for 67. The
    model load costs 82 to 123 MiB more at 262,144. The 262,080-token request is charged what it added
    on the frozen launch; with DSpark that is unmeasured. Arithmetic, not a measurement of fit.
    """
    small, large, graphs = dspark_graphs(1), dspark_graphs(16), dspark_graphs(max_seqs)
    graph_mib = SMALL_GRAPH_MIB + (DSPARK_GRAPH_MIB - SMALL_GRAPH_MIB) * (graphs["count"] - small["count"]) / (
        large["count"] - small["count"])
    startup = round(DSPARK_READY_MIB - DSPARK_GRAPH_MIB + (kv_bytes - DSPARK_READY_KV_BYTES) / PAGE_BYTES
                    + LOAD_MIB[conv_tail] + graph_mib)
    usable = CARD_MIB - RESERVED_MIB
    peak = startup + ADMISSION_MIB
    return {"startup_mib": startup, "peak_mib": peak, "usable_mib": usable, "headroom_mib": usable - peak,
            "graph_mib": round(graph_mib), "graphs": graphs, "boots": startup <= usable,
            "fits": usable - peak >= HEADROOM_MIB}


def largest_chunk(length, kv_bytes=5600000000, step=64):
    """The largest prefill chunk, in steps of 64, that still admits one request of `length`."""
    chunk = 1024
    while pages(length, chunk + step) <= kv_bytes // PAGE_BYTES:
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


def run(output, name="capacity", log=None):
    """Send the admission request once. `log` is the serve log of the unit that runs the engine."""
    import gate
    import runtime
    from arm_runtime import CardMemory, queue
    log = log or runtime.LOG
    path = output / f"{name}.json"
    with path.open("x"):
        pass
    record = pinned_prompt()
    ids = record["ids"]
    if (output / "operator-stop").exists():
        raise ValueError("operator stopped the window at a request boundary")
    if queue() != {"running": 0.0, "waiting": 0.0}:
        raise ValueError("the engine queue is busy before the admission request")
    before = runtime.get("/metrics")
    offset = log.stat().st_size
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
    with log.open(errors="replace") as lines:
        lines.seek(offset)
        written = lines.read()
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
    parser.add_argument("--log", type=Path, help="serve log of the engine's unit; default the serve-agent log")
    args = parser.parse_args()
    if args.output == "freeze":
        freeze(args.model_dir)
        return 0
    return run(Path(args.output), log=args.log)


if __name__ == "__main__":
    sys.exit(main())
