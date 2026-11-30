"""RFC-0059 amendment: the conv-tail prefix-cache fix, loaded only by the DSpark launch.

Workbench patch 6 (`sconv_swa_attn.py`, INKLING_CONV_TAIL=1) backs only the tail of each
conv-state allocation. Its `_ConvTailManager` takes allocation and prefix-cache retention from
the drafter's `DFlashSlidingWindowManager` and its hit rule from the plain sliding window. A hit
at `H` (hits land on 64-token boundaries) needs the conv block that ends at `H`, because the
next step reads the 3 positions before it. That block is cached only when the prompt ends 0 to 2
tokens past `H`; for longer remainders the tail-only allocation never backed it at all.

`ConvTailBoundaryManager` keeps the tail-only allocation and adds one rule: the block that ends
on a hit boundary is always backed. Retention and hits then use the plain sliding-window code,
the code the frozen launch runs for these groups, so a cached prefix of any length is reused.
The cost is `cdiv(window_blocks, 8)` more blocks per conv group for one prefill chunk in flight.

Nothing in the engine's site-packages changes. This file sits in an overlay directory that only
the DSpark unit puts on PYTHONPATH; vLLM loads `install` from the `vllm.general_plugins` entry
point beside it, in the API server, the engine core and every worker. `install` does not import
the model code: the manager below derives from the engine's own `DFlashSlidingWindowManager`,
and patch 6's manager is replaced where the worker asks for its layer config.
"""
from dataclasses import dataclass
import hashlib
import os
from pathlib import Path
import sys

from vllm.logger import init_logger
from vllm.utils.math_utils import cdiv
from vllm.v1.core.single_type_kv_cache_manager import DFlashSlidingWindowManager, SlidingWindowManager
from vllm.v1.kv_cache_interface import KVCacheLayerConfig

logger = init_logger("vllm.lmark_conv_tail_fix")

PATCH6_MODULE = "vllm.models.inkling.nvidia.sconv_swa_attn"
PATCH6_MANAGER = "_ConvTailManager"
# The patch 6 file this fix was written against (PATCHES.md, 2026-11-28). Any other file is refused.
PATCH6_SHA256 = "2747daaf4f1f416af4fc28e5f60d79dd94b1584f61832ee2e764598acb5a2cdf"
# Prefix-cache hits land on the scheduler block size: the least common multiple of the conv block
# (8 tokens) and the attention block (64). The manager refuses any other hit alignment.
BOUNDARY_TOKENS = 64
SHA256 = hashlib.sha256(Path(__file__).read_bytes()).hexdigest()


class ConvTailBoundaryManager(DFlashSlidingWindowManager):
    """Tail-only conv-state manager whose prefix cache hits like the plain sliding window.

    Allocation is DFlash's (blocks below a step's tail stay null) except that the block ending on
    every `boundary_tokens` boundary is backed. A block is appended before any of its tokens is
    computed and is never backed later, so a backed block holds every state computed for it.
    Retention and hits are `SlidingWindowManager`'s: both only ever name a block that ends on a
    hit boundary, and every such block is backed.
    """

    @dataclass(frozen=True, slots=True)
    class Params(DFlashSlidingWindowManager.Params):
        boundary_tokens: int = BOUNDARY_TOKENS
        """Spacing of the blocks kept for prefix-cache hits; the hit alignment must be a multiple."""

    # The frozen launch's rules for these groups, unchanged: bound here in place of DFlash's.
    find_longest_cache_hit = classmethod(SlidingWindowManager.find_longest_cache_hit.__func__)
    reachable_block_mask = classmethod(SlidingWindowManager.reachable_block_mask.__func__)

    @classmethod
    def boundary_blocks(cls, config, block_size, max_in_flight_tokens, max_model_len):
        """The most boundary blocks one request holds: its real blocks span at most the plain window."""
        params = config.params
        window = SlidingWindowManager.max_admission_blocks(
            config, block_size, max_in_flight_tokens + params.num_lookahead_tokens, max_model_len)
        return cdiv(window, params.boundary_tokens // block_size), window

    @classmethod
    def max_admission_blocks(cls, config, block_size, max_in_flight_tokens, max_model_len):
        params = config.params
        assert isinstance(params, ConvTailBoundaryManager.Params)
        if params.boundary_tokens % block_size:
            raise ValueError(f"conv-tail fix: the block size {block_size} does not divide the hit boundary "
                             f"{params.boundary_tokens}")
        tails = super().max_admission_blocks(config, block_size, max_in_flight_tokens, max_model_len)
        boundary, window = cls.boundary_blocks(config, block_size, max_in_flight_tokens, max_model_len)
        return min(window, tails + boundary)

    def __init__(self, kv_cache_group, **kwargs):
        super().__init__(kv_cache_group, **kwargs)
        boundary = self.manager_config.params.boundary_tokens
        if boundary % self.block_size or self.scheduler_block_size % boundary:
            raise ValueError(f"conv-tail fix: hit boundary {boundary} does not fit block size {self.block_size} "
                             f"and scheduler block size {self.scheduler_block_size}")
        self.boundary_tokens = boundary
        self.blocks_per_boundary = boundary // self.block_size
        # scope="process": vLLM's default scope logs on the first rank only, and every process must say it.
        logger.info_once("lmark conv-tail fix %s: conv-state KV groups managed by ConvTailBoundaryManager, at most "
                         "%s blocks per request (boundary every %d tokens)", SHA256,
                         self.max_admission_blocks_per_request, boundary, scope="process")

    def num_boundary_blocks(self, first, last):
        """Blocks in [first, last) that end on a hit boundary."""
        return max(last // self.blocks_per_boundary - first // self.blocks_per_boundary, 0)

    def get_num_blocks_to_allocate(self, request_id, num_tokens, new_computed_blocks, total_computed_tokens,
                                   num_local_computed_tokens, num_tokens_main_model, apply_admission_cap=False,
                                   prefill_end=0):
        """DFlash's count plus the boundary blocks `allocate_new_blocks` backs inside the null run."""
        count = super().get_num_blocks_to_allocate(
            request_id, num_tokens, new_computed_blocks, total_computed_tokens, num_local_computed_tokens,
            num_tokens_main_model, apply_admission_cap=apply_admission_cap, prefill_end=prefill_end)
        if apply_admission_cap:
            # Never reached: admission uses get_num_blocks_to_reserve, which the larger cap already covers.
            return count
        first = len(self.req_to_blocks.get(request_id, ()))
        if request_id not in self.num_cached_block and new_computed_blocks:
            # A first allocation with a prefix hit: add_local_computed_blocks builds this many entries first.
            skipped = self.get_num_skipped_tokens(total_computed_tokens) // self.block_size
            first = max(skipped, len(new_computed_blocks))
        return count + self.num_boundary_blocks(first, self._num_unbacked_leading_blocks(num_tokens_main_model))

    def allocate_new_blocks(self, request_id, num_tokens, num_tokens_main_model):
        if self.cache_hit_alignment_tokens % self.boundary_tokens:
            raise ValueError(f"conv-tail fix: hits align to {self.cache_hit_alignment_tokens} tokens, not to a "
                             f"multiple of {self.boundary_tokens}")
        req_blocks = self.req_to_blocks[request_id]
        first = len(req_blocks)
        last = self._num_unbacked_leading_blocks(num_tokens_main_model)
        kept = self.block_pool.get_new_blocks(self.num_boundary_blocks(first, last))
        if self._record_new_block_ids:
            self.new_block_ids.extend(block.block_id for block in kept)
        backed = iter(kept)
        run = [next(backed) if (index + 1) % self.blocks_per_boundary == 0 else self._null_block
               for index in range(first, last)]
        req_blocks.extend(run)
        # The null run is in place, so DFlash appends none and allocates only the tail.
        return run + super().allocate_new_blocks(request_id, num_tokens, num_tokens_main_model)


def _layer_config(cls, spec, **params):
    """`SingleTypeKVCacheManager.layer_config`, with patch 6's manager replaced by the fixed one."""
    if cls.__name__ == PATCH6_MANAGER and cls.__module__ == PATCH6_MODULE:
        source = sys.modules[PATCH6_MODULE].__file__
        found = hashlib.sha256(Path(source).read_bytes()).hexdigest()
        if found != PATCH6_SHA256 or cls.__bases__ != (DFlashSlidingWindowManager,):
            raise RuntimeError(f"conv-tail fix {SHA256}: {source} is not the patch 6 it was written for ({found})")
        logger.info_once("lmark conv-tail fix %s: conv-state layers use ConvTailBoundaryManager in place of "
                         "patch 6's %s (boundary %d tokens)", SHA256, PATCH6_MANAGER, BOUNDARY_TOKENS,
                         scope="process")
        cls = ConvTailBoundaryManager
    return KVCacheLayerConfig(cls.config(**params), spec)


def install():
    """The `vllm.general_plugins` entry point: runs once in each engine process of the DSpark launch."""
    if os.environ.get("INKLING_CONV_TAIL", "0") != "1":
        raise RuntimeError(f"conv-tail fix {SHA256} is on the path of a launch without INKLING_CONV_TAIL=1")
    if "layer_config" not in vars(DFlashSlidingWindowManager):
        DFlashSlidingWindowManager.layer_config = classmethod(_layer_config)
    logger.info("lmark conv-tail fix %s installed in pid %d from %s", SHA256, os.getpid(), __file__)
