"""Deterministic SM89 op cases and a CPU-only oracle smoke test."""
from dataclasses import replace

import torch

from conv_mix_reference import Inputs, measure, reference


def kernel_input(cache, positions, table, slots, requests, starts, seed, *, use_norm, use_residual):
    rng = torch.Generator().manual_seed(seed)
    head_dims = 12
    width = head_dims * cache.shape[1]
    rows = len(positions)

    def rand(*size, dtype=torch.bfloat16):
        return torch.randn(size, generator=rng).to(dtype)

    conv_out = rand(rows, width)
    return Inputs(
        rand(rows, width), rand(width, 4), cache,
        torch.tensor(positions, dtype=torch.int64), table,
        torch.tensor(requests, dtype=torch.int32), torch.tensor(slots, dtype=torch.int64),
        torch.tensor(starts, dtype=torch.int32), 5, head_dims,
        conv_out, conv_out if use_residual else None,
        rand(rows, width) if use_residual else None,
        rand(2, rows, width), None if use_residual else rand(rows, width),
        rand(2, width, dtype=torch.float32) * (width ** -0.5),
        rand(2, width) if use_norm else None, 1e-6,
    )


def run_kernel(a, inputs, *, alias=False, cache=None, device="cuda:0"):
    a = a.on(device)
    if alias:
        a = replace(a, residual=a.conv_out)
    if cache is not None:
        a = replace(a, cache=cache)
    out = inputs(*vars(a).values())
    return (out.cpu(), a.conv_out.cpu(), a.cache.cpu()), a.cache


def synthetic(kernel=None, boundary=lambda: None):
    if kernel is not None and torch.cuda.get_device_capability(0) != (8, 9):
        raise ValueError("the patch 5 kernel test requires SM89")
    bs, pages = 8, 129
    cache = torch.full((pages + 1, 2, bs, 24), -9.5, dtype=torch.bfloat16)
    table = (torch.arange(131, dtype=torch.int32) % pages + 1).unsqueeze(0)
    gpu_cache = None if kernel is None else cache.to("cuda:0")
    results = {}

    # Recycle the first physical page at position 1032, after crossing 1024.
    start = 0
    for t in (320, 319, 383, *([1] * 18)):
        boundary()
        positions = list(range(start, start + t))
        slots = [int(table[0, p // bs]) * bs + p % bs for p in positions]
        a = kernel_input(cache, positions, table, slots, [0] * t, [0] * t, start,
                         use_norm=True, use_residual=True)
        want = reference(a)
        if kernel is not None:
            got, gpu_cache = run_kernel(a, kernel, alias=True, cache=gpu_cache)
            name = f"rolling/{start}-{start + t - 1}"
            results[name] = measure(got, want, name)
        cache = want[2]
        start += t

    # Distinct sequences, start-of-sequence masking, a negative/padded slot,
    # odd channel width tiles and the FP32 path with an explicit last+conv add.
    boundary()
    table = torch.tensor([[3], [1]], dtype=torch.int32)
    a = kernel_input(cache, [0, 1, 0, 1, 2], table, [24, 25, 8, 9, -1],
                     [0, 0, 1, 1, 1], [0, 0, 2, 2, 2], 73, use_norm=False, use_residual=False)
    want = reference(a)
    if kernel is not None:
        got, _ = run_kernel(a, kernel)
        results["two-sequences-padding-fp32"] = measure(got, want, "two-sequences-padding-fp32")

    # Hand-computable one-source/no-weight case and unused-stream cache check.
    boundary()
    a = replace(a, x=torch.ones_like(a.x), conv_weight=torch.ones_like(a.conv_weight),
                stack=a.stack[:0], last=None, queries=torch.zeros_like(a.queries))
    want = reference(a)
    scale = 5 ** -0.5
    known = torch.tensor([2 * scale, 3 * scale, 2 * scale, 3 * scale, scale], dtype=a.conv_out.dtype)
    torch.testing.assert_close(want[1], known[:, None].expand_as(want[1]), rtol=0, atol=0)
    if not torch.equal(want[2][..., :5], cache[..., :5]):
        raise ValueError("oracle writes outside the selected stream")
    if "mismatch" not in measure((want[0] + 1, *want[1:]), want, "negative-control"):
        raise ValueError("comparison accepted a deliberately perturbed mix")
    if kernel is not None:
        got, _ = run_kernel(a, kernel)
        results["constant-analytic"] = measure(got, want, "constant-analytic")
    return results
