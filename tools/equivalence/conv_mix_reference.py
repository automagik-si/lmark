"""CPU PyTorch oracle for the Inkling2 SM89 conv_mix dispatch."""
from dataclasses import dataclass, replace

import torch


@dataclass
class Inputs:
    x: torch.Tensor
    conv_weight: torch.Tensor
    cache: torch.Tensor
    positions: torch.Tensor
    block_table: torch.Tensor
    seq_idx: torch.Tensor
    slot_mapping: torch.Tensor
    query_start: torch.Tensor
    stream_offset: int
    stream_width: int
    conv_out: torch.Tensor
    residual: torch.Tensor | None
    addend: torch.Tensor | None
    stack: torch.Tensor
    last: torch.Tensor | None
    queries: torch.Tensor
    norm_weight: torch.Tensor | None
    norm_eps: float
    eps: float = 1e-6

    def on(self, device):
        values = vars(self)
        return replace(self, **{k: v.to(device) for k, v in values.items()
                                if isinstance(v, torch.Tensor)})


def tap_locations(a):
    """Return logical source positions and the masks for input and paged taps."""
    lag = torch.arange(3, -1, -1, device=a.x.device)
    source_pos = a.positions[:, None] - lag
    input_row = torch.arange(len(a.x), device=a.x.device)[:, None] - lag
    active = (a.slot_mapping[:, None] >= 0) & (source_pos >= 0)
    local = input_row >= a.query_start[:, None]
    return source_pos, input_row, active & local, active & ~local


def cache_pages(a, source_pos, cached):
    logical = source_pos[cached] // a.cache.shape[2]
    requests = a.seq_idx[:, None].expand_as(cached)[cached].long()
    if (logical >= a.block_table.shape[1]).any():
        raise ValueError("cached tap falls outside the block table")
    physical = a.block_table[requests, logical].long()
    if ((physical < 0) | (physical >= len(a.cache))).any():
        raise ValueError("cached tap has no physical page")
    return physical


def reference(a):
    """Return (mixed output, convolution output, updated cache)."""
    cache = a.cache.clone()
    stream = slice(a.stream_offset, a.stream_offset + a.stream_width)
    block_size = cache.shape[2]
    x = a.x.to(cache.dtype)
    positions, rows, local, cached = tap_locations(a)
    taps = torch.zeros((*rows.shape, x.shape[1]), dtype=cache.dtype, device=x.device)
    taps[local] = x[rows[local]]
    # Gather earlier steps before writing current rows. A valid schedule never
    # recycles a physical row until it can no longer be read by a cached tap.
    pages = cache_pages(a, positions, cached)
    taps[cached] = cache[pages, :, positions[cached] % block_size, stream].flatten(1)
    valid = a.slot_mapping >= 0
    slots = a.slot_mapping[valid]
    if slots.unique().numel() != slots.numel() or (slots >= len(cache) * block_size).any():
        raise ValueError("current tokens have duplicate or out-of-range physical slots")
    cache[slots // block_size, :, slots % block_size, stream] = x[valid].reshape(
        -1, cache.shape[1], a.stream_width
    )

    weights = a.conv_weight.to(cache.dtype).float()
    acc = torch.zeros_like(x, dtype=torch.float32)
    for k in range(4):
        acc = torch.addcmul(acc, taps[:, k].float(), weights[:, k])
    convolved = ((acc + x.float()) * (5 ** -0.5)).to(a.conv_out.dtype)
    if a.addend is not None:
        total = a.addend.float()
        if a.residual is not None:
            total = a.residual.float() + total
        convolved = (total + convolved.float()).to(a.conv_out.dtype)

    last = convolved.float() if a.last is None else a.last.float() + convolved.float()
    sources = torch.cat((a.stack.float(), last.unsqueeze(0)))
    normalized = sources * torch.rsqrt(sources.square().mean(dim=-1, keepdim=True) + a.eps)
    logits = torch.einsum("qd,std->qst", a.queries, normalized)
    mixed = torch.einsum("qst,std->qtd", logits.softmax(dim=1), normalized)
    if a.norm_weight is not None:
        mixed = mixed * torch.rsqrt(mixed.square().mean(dim=-1, keepdim=True) + a.norm_eps)
        mixed = (mixed * a.norm_weight.float()[:, None, :]).to(convolved.dtype)
    return mixed, convolved, cache


# Fixed before GPU execution. See the W50 report for the error budget.
TOLERANCES = {
    torch.bfloat16: (2 ** -9, 2 ** -7),
    torch.float32: (3e-5, 3e-5),
}


class Mismatch(ValueError):
    """The kernel violated the pre-registered numerical or cache bound."""


def check(actual, expected, name):
    result = {}
    for field, got, want in zip(("mix", "conv_out", "cache"), actual, expected, strict=True):
        if (got.shape, got.dtype) != (want.shape, want.dtype):
            raise ValueError(f"{name}/{field}: wrong shape or dtype")
        if field == "cache":
            got_bytes = got.contiguous().view(torch.uint8)
            want_bytes = want.contiguous().view(torch.uint8)
            if not torch.equal(got_bytes, want_bytes):
                index = tuple((got_bytes != want_bytes).nonzero()[0].tolist())
                raise Mismatch(f"{name}/{field}: cache bytes differ at {index}")
            result[field] = "bitwise exact"
            continue

        atol, rtol = TOLERANCES[want.dtype]
        error = (got.float() - want.float()).abs()
        budget = atol + rtol * want.float().abs()
        exceeds = ~(error <= budget) | ~torch.isfinite(want)
        if exceeds.any():
            index = tuple(exceeds.nonzero()[0].tolist())
            raise Mismatch(f"{name}/{field} at {index}: got {got[index].item()}, "
                           f"expected {want[index].item()}, budget {budget[index].item()}")
        result[field] = {"max_abs": error.max().item(), "max_fraction_of_budget": (error / budget).max().item()}
    return result


def measure(actual, expected, name):
    try:
        return check(actual, expected, name)
    except Mismatch as exc:
        return {"mismatch": str(exc)}
