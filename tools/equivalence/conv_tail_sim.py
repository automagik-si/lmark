"""Zero-GPU driver for the engine's own KV cache managers, for the RFC-0059 conv-tail fix.

Runs inside gpu-workbench with the engine's Python on CPU only. It builds the 13 KV groups of
the DSpark launch (6 conv-state, 1 global, 5 sliding-window, 1 drafter) from the engine's manager
classes and its real block pool, which holds bookkeeping and no GPU memory, then drives requests
through `KVCacheManager` the way the scheduler does: lookup, chunked prefill, DSpark decode steps,
free. Three conv layouts:

  frozen   `SlidingWindowManager`, what the frozen serve-agent launch runs
  patch6   patch 6's `_ConvTailManager` (INKLING_CONV_TAIL=1), unfixed
  fixed    the overlay's `ConvTailBoundaryManager`, reached through patch 6's own layer-config call

`ConvStore` stands in for the conv-state tensors: a position's state is written when the step
that computes it has a backed block for it, and each step first reads the `reach` positions before
its first token. A read of a null block, or of a state written for other tokens, is an error.
"""
import os
from pathlib import Path
import random
import sys

os.environ.setdefault("CUDA_VISIBLE_DEVICES", "")
os.environ["INKLING_CONV_TAIL"] = "1"
OVERLAY = Path(__file__).resolve().parent / "overlay" / "conv-tail-fix"
if str(OVERLAY) not in sys.path:
    sys.path.insert(0, str(OVERLAY))

import torch  # noqa: E402
from vllm import SamplingParams  # noqa: E402
from vllm.utils.hashing import sha256  # noqa: E402
from vllm.utils.math_utils import cdiv  # noqa: E402
from vllm.v1.core import kv_cache_utils  # noqa: E402
from vllm.v1.core.kv_cache_manager import KVCacheManager  # noqa: E402
from vllm.v1.core.single_type_kv_cache_manager import (  # noqa: E402
    DFlashSlidingWindowManager, FullAttentionManager, SlidingWindowManager)
from vllm.v1.kv_cache_interface import AttentionSpec, KVCacheConfig, KVCacheGroup  # noqa: E402
from vllm.v1.request import Request  # noqa: E402
from vllm.models.inkling.nvidia import sconv_swa_attn as patch6  # noqa: E402

import lmark_conv_tail_fix as fix  # noqa: E402

MAX_LEN = 262144
CHUNK = 1024            # --max-num-batched-tokens
KERNEL = 4              # sconv_kernel_size in the checkpoint's config.json
CONV_BLOCK = 8          # engine log: kv cache group sizes (8, 8, 8, 8, 8, 8, 64, 64, 64, 64, 64, 64, 64)
BLOCK = 64
WINDOW = 1024
DRAFTS = 7
CONV_GROUPS = 6
LAYOUTS = ("frozen", "patch6", "fixed")
# What patch 6's get_kv_cache_config passes for the DSpark launch (no async scheduling: one step in flight).
TAIL = {"sliding_window": KERNEL, "num_speculative_tokens": DRAFTS, "max_in_flight_steps": 1,
        "num_lookahead_tokens": DRAFTS}
# And without the drafter: no drafts, no lookahead slots.
TAIL_ONLY = TAIL | {"num_speculative_tokens": 0, "num_lookahead_tokens": 0}
UNFIXED_MANAGER = patch6._ConvTailManager
UNFIXED_LAYER_CONFIG = vars(DFlashSlidingWindowManager).get("layer_config")
kv_cache_utils.init_none_hash(sha256)
_HASHERS = {}


def spec(block):
    return AttentionSpec(block_size=block, num_kv_heads=1, head_size=2, dtype=torch.bfloat16)


def conv_config(layout, dspark=True):
    tail = TAIL if dspark else TAIL_ONLY
    if layout == "frozen":
        return SlidingWindowManager.config(sliding_window=KERNEL)
    if layout == "patch6":
        return UNFIXED_MANAGER.config(**tail)
    # The fixed layout is asked for exactly as patch 6 asks: the overlay swaps the manager in that call.
    fix.install()
    return patch6._ConvTailManager.layer_config(spec(CONV_BLOCK), **tail).manager_config


def groups(layout, dspark=True):
    conv = conv_config(layout, dspark)
    found = [KVCacheGroup({f"conv{index}": spec(CONV_BLOCK)}, conv, CONV_BLOCK) for index in range(CONV_GROUPS)]
    found.append(KVCacheGroup({"global": spec(BLOCK)}, FullAttentionManager.config(), BLOCK))
    found += [KVCacheGroup({f"swa{index}": spec(BLOCK)}, SlidingWindowManager.config(sliding_window=WINDOW), BLOCK)
              for index in range(5)]
    if dspark:
        found.append(KVCacheGroup({"draft": spec(BLOCK)}, DFlashSlidingWindowManager.config(
            sliding_window=WINDOW, num_speculative_tokens=DRAFTS, max_in_flight_steps=1,
            num_lookahead_tokens=DRAFTS), BLOCK))
    return found


def pages_per_request(layout, dspark=True, length=MAX_LEN, in_flight=CHUNK):
    """Worst-case KV pages of one request, from the engine's own admission bounds."""
    total = 0
    for group in groups(layout, dspark):
        bound = group.manager_cls.max_admission_blocks(group.manager_config, group.block_size,
                                                       max_in_flight_tokens=in_flight, max_model_len=length)
        total += cdiv(length, group.block_size) if bound is None else bound
    return total


class ConvStore:
    """The conv-state cache as the kernels use it: written per computed position, read before each step."""

    def __init__(self, reach=KERNEL - 1):
        self.reach = reach
        self.cells = {}
        self.reads = 0

    def step(self, blocks, tokens, start, end):
        """One forward pass over positions [start, end) of `tokens`, with the request's block table."""
        for position in range(max(start - self.reach, 0), start):
            block = blocks[position // CONV_BLOCK]
            if block.is_null:
                raise AssertionError(f"conv read of position {position} hits a null block (step starts at {start})")
            found = self.cells.get((block.block_id, position % CONV_BLOCK))
            if found != (position, tokens[position]):
                raise AssertionError(f"conv read of position {position} finds the state {found}, "
                                     f"not the one computed for it")
            self.reads += 1
        for position in range(start, end):
            block = blocks[position // CONV_BLOCK] if position // CONV_BLOCK < len(blocks) else None
            if block is not None and not block.is_null:
                self.cells[block.block_id, position % CONV_BLOCK] = (position, tokens[position])


class Engine:
    """One KV cache manager with the launch's groups, and the scheduler's calls on it."""

    def __init__(self, layout, pool=20000, dspark=True, lookahead=DRAFTS, hash_lookahead=0, retention=0, seed=0):
        self.layout, self.dspark = layout, dspark
        self.lookahead = lookahead if dspark else 0
        self.hash_lookahead = hash_lookahead
        config = KVCacheConfig(num_blocks=pool, kv_cache_tensors=[], kv_cache_groups=groups(layout, dspark),
                               prefix_cache_retention_interval=retention)
        self.manager = KVCacheManager(config, max_model_len=MAX_LEN, scheduler_block_size=BLOCK,
                                      hash_block_size=CONV_BLOCK, max_in_flight_tokens=CHUNK, enable_caching=True,
                                      num_hash_lookahead_tokens=hash_lookahead)
        self.pool = self.manager.block_pool
        self.conv = self.manager.coordinator.single_type_managers[:CONV_GROUPS]
        self.bound = self.conv[0].max_admission_blocks_per_request
        self.store = ConvStore()
        self.random = random.Random(seed)
        self.peak_conv_blocks = 0
        self.allocations = 0
        self.trace = []
        self.count = 0
        inner = self.manager.coordinator.get_num_blocks_to_allocate

        def predicted(*args, **kwargs):
            result = inner(*args, **kwargs)
            if not kwargs.get("apply_admission_cap"):
                self.prediction = (result, self.pool.get_num_free_blocks())
            return result
        self.manager.coordinator.get_num_blocks_to_allocate = predicted

    def request(self, tokens, max_tokens=1):
        hasher = _HASHERS.setdefault(self.hash_lookahead, kv_cache_utils.get_request_block_hasher(
            CONV_BLOCK, sha256, self.hash_lookahead))
        self.count += 1
        return Request(request_id=f"r{self.count}", prompt_token_ids=list(tokens),
                       sampling_params=SamplingParams(max_tokens=max_tokens), pooling_params=None,
                       block_hasher=hasher)

    def real_conv_blocks(self, request):
        return [index for index, block in enumerate(self.conv[0].req_to_blocks.get(request.request_id, ()))
                if not block.is_null]

    def allocate(self, request, start, count, **first):
        """One scheduler step for positions [start, start + count): free, predict, allocate, cache."""
        self.prediction = None
        got = self.manager.allocate_slots(request, count, num_lookahead_tokens=self.lookahead, **first)
        if got is None:
            raise AssertionError(f"{request.request_id}: {count} tokens were not admitted")
        predicted, free_before = self.prediction
        taken = free_before - self.pool.get_num_free_blocks()
        if taken != predicted:
            raise AssertionError(f"the managers predicted {predicted} blocks and took {taken}")
        self.allocations += 1
        real = self.real_conv_blocks(request)
        self.peak_conv_blocks = max(self.peak_conv_blocks, len(real))
        if self.bound is not None and len(real) > self.bound:
            raise AssertionError(f"{len(real)} conv blocks held, over the admission bound {self.bound}")
        # Everything the next step cannot read is freed: no backed block lies wholly below its reach.
        if real and real[0] < (start - self.store.reach) // CONV_BLOCK:
            raise AssertionError(f"conv block {real[0]} is still held at step start {start}")
        self.trace.append((start, tuple(real)))
        return real

    def forward(self, request, start, end, tokens):
        blocks = self.conv[0].req_to_blocks[request.request_id]
        self.store.step(blocks, tokens, start, end)

    def run(self, tokens, outputs=0, chunks=None, free=True):
        """Lookup, chunked prefill and `outputs` decoded tokens. Returns the request and its cached tokens."""
        request = self.request(tokens, max_tokens=max(outputs, 1))
        blocks, hit, junction = self.manager.get_computed_blocks(request)
        request.shared_prefix_boundary = junction
        first = {"num_new_computed_tokens": hit, "new_computed_blocks": blocks, "full_sequence_must_fit": True}
        start = hit
        while start < request.num_prompt_tokens:
            size = min(chunks() if chunks else CHUNK, request.num_prompt_tokens - start)
            self.allocate(request, start, size, **first)
            first = {}
            request.num_computed_tokens = start + size
            self.forward(request, start, start + size, request.all_token_ids)
            start += size
        produced = []
        if outputs:
            # The prompt's last step samples the first output token; every later step verifies drafts.
            request.append_output_token_ids(self.random.randrange(1000, 60000))
            produced.append(request.all_token_ids[-1])
        while len(produced) < outputs:
            drafts = [self.random.randrange(1000, 60000) for _ in range(DRAFTS if self.dspark else 0)]
            start = request.num_computed_tokens
            self.allocate(request, start, 1 + len(drafts))
            request.num_computed_tokens += 1 + len(drafts)
            self.forward(request, start, start + 1 + len(drafts), list(request.all_token_ids) + drafts)
            accepted = min(self.random.randrange(len(drafts) + 1), outputs - len(produced) - 1)
            new = drafts[:accepted] + [self.random.randrange(1000, 60000)]
            request.append_output_token_ids(new)
            produced += new
            request.num_computed_tokens -= len(drafts) - accepted
        if free:
            self.manager.free(request)
        return request, hit

    def leaked(self):
        """Blocks still referenced after every request was freed; the pool keeps one null block."""
        return self.pool.num_gpu_blocks - 1 - self.pool.get_num_free_blocks()
