"""Capture and check real Inkling2 activations in the temporary W50 engine."""
from dataclasses import replace
from pathlib import Path

import torch

from conv_mix_reference import Inputs, cache_pages, measure, reference, tap_locations

SHORT_PREFILL = 320
CHUNK = 512
LONG_PREFILL = 1022
LAST_DECODE = 1039


def engine_options():
    return dict(model="/models/nvfp4", tensor_parallel_size=2, enable_expert_parallel=True,
                language_model_only=True, max_model_len=1152, max_num_seqs=1,
                max_num_batched_tokens=CHUNK, enable_chunked_prefill=True,
                enable_prefix_caching=False, async_scheduling=False, enforce_eager=True,
                gpu_memory_utilization=0.98, kv_cache_memory_bytes=4_000_000_000)


def requests(manifest):
    for label, length, max_tokens, key in (
        ("prefill", SHORT_PREFILL, 1, "early-8192"),
        ("crossing", LONG_PREFILL, LAST_DECODE - LONG_PREFILL + 2, "trace-8192"),
    ):
        ids = manifest["prompts"][key]["ids"]
        yield label, ids[:length - 2] + ids[-2:], max_tokens


def compact(a):
    """Copy only pages written or read by this invocation and remap page IDs."""
    host = {k: v.to("cpu", copy=True) for k, v in vars(a).items()
            if isinstance(v, torch.Tensor) and k != "cache"}
    values = replace(a, **host)
    positions, _, _, cached = tap_locations(values)
    reads = cache_pages(values, positions, cached)
    bs = a.cache.shape[2]
    slots = values.slot_mapping
    valid = slots >= 0
    pages = torch.cat((reads, slots[valid] // bs)).unique(sorted=True)
    if not len(pages) or (pages >= len(a.cache)).any():
        raise ValueError("capture has no usable cache pages")
    if (reads == 0).any():
        raise ValueError("cached tap reads vLLM's null page")
    lookup = torch.full((len(a.cache),), -1, dtype=torch.int32)
    lookup[pages] = torch.arange(len(pages), dtype=torch.int32)
    table = torch.full_like(values.block_table, -1)
    mapped = (values.block_table >= 0) & (values.block_table < len(a.cache))
    table[mapped] = lookup[values.block_table[mapped].long()].to(table.dtype)
    slots[valid] = lookup[slots[valid] // bs].long() * bs + slots[valid] % bs
    pages = pages.to(a.cache.device)
    return replace(values, block_table=table, cache=a.cache.index_select(0, pages).cpu()), pages


def install_capture(_worker, directory, label):
    from vllm.distributed import get_tensor_model_parallel_rank
    from vllm.models.inkling2.nvidia import sconv
    from vllm.models.inkling2.nvidia.loop import Inkling2LoopModel

    if get_tensor_model_parallel_rank() != 0:
        return False
    if getattr(Inkling2LoopModel, "_w50_capture", False):
        raise ValueError("a capture is already installed")
    if torch.cuda.get_device_capability() != (8, 9):
        raise ValueError("capture requires SM89")
    original_run = Inkling2LoopModel._run_layer
    original_op = sconv.fused_conv_mix
    sink = Path(directory)
    capturing = False

    def layer(model, i, pass_idx, *args, **kwargs):
        nonlocal capturing
        capturing = i == 1 and pass_idx == 0
        try:
            return original_run(model, i, pass_idx, *args, **kwargs)
        finally:
            capturing = False

    def op(*args, **kwargs):
        if not capturing:
            return original_op(*args, **kwargs)
        if kwargs.get("sp") is not None or kwargs.get("halo", 0):
            raise ValueError("selected model call does not use local SM89 conv_mix")
        a = Inputs(*args)
        captured, pages = compact(a)
        pos = int(captured.positions[0])
        prefix = f"{label}-{pos:04d}-{a.stream_offset:04d}"
        result = original_op(*args, **kwargs)
        observed = (result.cpu(), a.conv_out.cpu(), a.cache.index_select(0, pages).cpu())
        with (sink / f"{prefix}.pt").open("xb") as file:
            torch.save({"inputs": vars(captured), "observed": observed, "rank": 0, "layer": 1}, file)
        return result

    def remove():
        Inkling2LoopModel._run_layer = original_run
        sconv.fused_conv_mix = original_op
        del Inkling2LoopModel._w50_capture

    Inkling2LoopModel._w50_capture = staticmethod(remove)
    Inkling2LoopModel._run_layer = layer
    sconv.fused_conv_mix = op
    return True


def remove_capture(_worker):
    from vllm.models.inkling2.nvidia.loop import Inkling2LoopModel

    remove = getattr(Inkling2LoopModel, "_w50_capture", None)
    if remove is not None:
        remove()


def collect(directory, manifest):
    from vllm import LLM, SamplingParams

    # Inkling's renderer needs the local tokenizer even for token-ID prompts.
    llm = LLM(**engine_options())
    engine = llm.llm_engine
    try:
        for label, prompt, max_tokens in requests(manifest):
            stop_if_requested(directory)
            if llm.collective_rpc(install_capture, args=(str(directory), label)).count(True) != 1:
                raise ValueError("rank 0 did not install capture")
            sampling = SamplingParams(temperature=0, max_tokens=max_tokens, ignore_eos=True, detokenize=False)
            try:
                engine.add_request(label, {"prompt_token_ids": prompt}, sampling)
                while engine.has_unfinished_requests():
                    stop_if_requested(directory)
                    for output in engine.step():
                        if output.finished:
                            if len(output.outputs[0].token_ids) != max_tokens:
                                raise ValueError("capture request ended before the registered decode steps")
            finally:
                llm.collective_rpc(remove_capture)
    finally:
        engine.engine_core.shutdown()


def stop_if_requested(directory):
    if (directory / "operator-stop").exists():
        raise ValueError("operator stopped the window at a step boundary")


def check_captures(directory):
    """Check every observed launch and verify cached taps against earlier inputs."""
    results = {}
    coverage = {}
    histories = {}
    for path in sorted(directory.glob("*.pt")):
        label, _, offset = path.stem.split("-")
        observed = torch.load(path, weights_only=True)
        a = Inputs(**observed["inputs"])
        if a.stream_offset != int(offset) or observed["rank"] != 0 or observed["layer"] != 1:
            raise ValueError(f"{path.name}: unexpected capture identity")
        start = int(a.positions[0])
        if a.positions.tolist() != list(range(start, start + len(a.x))) or a.seq_idx.any():
            raise ValueError(f"{path.name}: expected one request with consecutive positions")
        key = (label, int(offset))
        coverage.setdefault(key, []).append((start, len(a.x)))
        history = histories.setdefault(key, {})
        source_pos, _, _, cached = tap_locations(a)
        pages = cache_pages(a, source_pos, cached)
        stream = slice(a.stream_offset, a.stream_offset + a.stream_width)
        bs = a.cache.shape[2]
        state_mismatch = False
        if cached.any():
            positions = source_pos[cached]
            past = a.cache[pages, :, positions % bs, stream].flatten(1)
            prior = torch.stack([history[int(p)] for p in positions])
            state_mismatch = not torch.equal(past.view(torch.uint8), prior.view(torch.uint8))
        for pos, row in zip(a.positions.tolist(), a.x.to(a.cache.dtype), strict=True):
            history[pos] = row
        results[path.stem] = measure(observed["observed"], reference(a), path.stem)
        if state_mismatch:
            results[path.stem]["state_mismatch"] = "cached taps differ from earlier captured input rows"

    expected = {
        "prefill": [(0, SHORT_PREFILL)],
        "crossing": [(0, CHUNK), (CHUNK, LONG_PREFILL - CHUNK)]
        + [(p, 1) for p in range(LONG_PREFILL, LAST_DECODE + 1)],
    }
    if len(coverage) != 4 or any(
        sorted(steps) != expected[label] for (label, _), steps in coverage.items()
    ) or any(sum(label == name for label, _ in coverage) != 2 for name in expected):
        raise ValueError(f"missing prefill/chunk/decode captures: {coverage}")
    return results
