"""The RFC-0059 conv-tail prefix-cache miss and its fix, on the engine's own KV manager code. Zero GPU.

Needs the engine's Python, so it runs inside gpu-workbench from a staged copy of this directory:

  CUDA_VISIBLE_DEVICES= /models/engines/vllm/.venv/bin/python -B -m unittest -v tests.test_conv_tail_fix

On the build host, where vLLM is not installed, the module is skipped.
"""
import hashlib
import importlib.util
import json
import os
from pathlib import Path
import pickle
import random
import unittest
from unittest.mock import patch

import capacity
import prefix_cache

ENGINE = importlib.util.find_spec("vllm") is not None
if ENGINE:
    import conv_tail_sim as sim
    from conv_tail_sim import fix, patch6
    from vllm.v1.core.single_type_kv_cache_manager import (
        DFlashSlidingWindowManager, SingleTypeKVCacheManager, SlidingWindowManager)
needs_engine = unittest.skipUnless(ENGINE, "needs the engine's Python: run inside gpu-workbench")

TOKENS = random.Random(59).choices(range(1000, 60000), k=151000)
SCALES = (8192, 149952)     # 64 * 128 and 64 * 2343: the brief's 8,192 and 150,000-scale lengths
# The pools the three launches really have: frozen 5.6e9 at 1 MiB pages, route C 5.14e9 and the fixed
# launch 5.25e9 at 9/8 MiB.
POOLS = {"frozen": 5340, "patch6": 4357, "fixed": 4450}
# The table committed before the GPU window: what the check must report on each launch.
REPLAY = json.loads((Path(__file__).resolve().parent.parent / "prefix-cache-replay.json").read_text())


class TheRegisteredTable(unittest.TestCase):
    """Runs on the host too: the committed table names the plan as it is and meets the check's own bars."""

    def test_the_committed_table_is_the_plan_and_passes_only_where_the_cache_can_engage(self):
        names = [item["name"] for item in prefix_cache.PLAN]
        self.assertEqual(REPLAY["pool_pages"], POOLS)
        scored = [cached for _, _, cached in prefix_cache.PAIRS]
        for layout, row in REPLAY["plan"].items():
            self.assertEqual(list(row), names)
            engaged = (all(row[name] >= prefix_cache.MIN_HIT for name in scored)
                       and all(row[item["name"]] == 0 for item in prefix_cache.PLAN if item["cold"]))
            self.assertEqual(engaged, layout != "patch6")
        for layout, row in REPLAY["w58_order"].items():
            self.assertEqual(len(row), 7)
            self.assertFalse(all(row[name] >= prefix_cache.MIN_HIT for name in scored), layout)
        self.assertEqual(POOLS["fixed"], capacity.predict(262144, kv_bytes=5250000000, dspark=True, conv_tail=True,
                                                          conv_tail_fix=True)["pool_pages"])
        self.assertEqual(POOLS["patch6"], capacity.predict(262144, kv_bytes=5140000000, dspark=True,
                                                           conv_tail=True)["pool_pages"])
        self.assertEqual(POOLS["frozen"], capacity.predict(262144)["pool_pages"])


def floor64(count):
    return count // 64 * 64


def salted(salt, tokens):
    """Another cache salt: a different first token gives a different hash chain."""
    return [salt] + list(tokens[1:])


def sweep(layout, scale, residues=range(64), **engine):
    """For each prompt length scale + r: the cached tokens of its next turn and of the same prompt resent.

    Each follow-up gets its own engine, so the only cache it can hit is the one the prompt left.
    """
    found = {}
    for residue in residues:
        tokens = TOKENS[:scale + residue]
        cached = []
        for follow_up in (tokens + [7] * 200, tokens):
            run = sim.Engine(layout, **engine)
            run.run(tokens)
            cached.append(run.run(follow_up)[1])
            if run.leaked():
                raise AssertionError(f"{layout}: {run.leaked()} blocks leaked")
        found[residue] = tuple(cached)
    return found


def replay(run, plan=prefix_cache.PLAN):
    """The prefix-cache check's requests, in its order, on one engine. Returns cached tokens by request."""
    prompt = TOKENS[:150000]
    prompts = {"bare": prompt, "forced": prompt + [11] * prefix_cache.FORCED,
               "other": prompt + [12] + [11] * (prefix_cache.FORCED - 1)}
    salts = {}
    cached = {}
    for item in plan:
        tokens = salted(salts.setdefault(item["salt"], len(salts) + 1), prompts[item["prompt"]])
        request, cached[item["name"]] = run.run(tokens, outputs=item.get("max_tokens", 0))
        if item.get("max_tokens"):
            prompts["generated"] = prompt + list(request.all_token_ids)[len(prompt):]
    return cached


@needs_engine
class TheMiss(unittest.TestCase):
    """Patch 6's own manager: a cached prompt is reused only when it ends 0 to 2 tokens past a boundary."""

    def test_patch6_misses_unless_the_prompt_ends_at_most_two_tokens_past_a_boundary(self):
        for scale in SCALES:
            found = sweep("patch6", scale)
            with self.subTest(scale=scale):
                # The next turn (the same prompt, extended): boundary b for residues 0 and 1, b - 1 for 2.
                self.assertEqual([r for r in found if found[r][0]], [0, 1, 2])
                self.assertEqual({found[r][0] for r in (0, 1, 2)}, {scale})
                # The same prompt again may reuse at most b - 1 tokens: residues 1 and 2 only.
                self.assertEqual([r for r in found if found[r][1]], [1, 2])
                self.assertEqual(sum(1 for r in found if found[r] == (0, 0)), 61)

    def test_the_lengths_w58_sent_miss_and_8192_hits(self):
        for length, hit in ((8192, 8192), (150000, 0), (150033, 0), (150096, 0)):
            with self.subTest(length=length):
                run = sim.Engine("patch6")
                run.run(TOKENS[:length])
                self.assertEqual(run.run(TOKENS[:length] + [7] * 200)[1], hit)

    def test_the_block_a_hit_needs_was_never_backed(self):
        # 150,000 is 48 past 149,952. The hit there needs conv block 18,743 (tokens 149,944 to 149,951).
        run = sim.Engine("patch6")
        run.run(TOKENS[:150000])
        self.assertFalse(any(18743 in real for _, real in run.trace))
        fixed = sim.Engine("fixed")
        fixed.run(TOKENS[:150000])
        self.assertTrue(any(18743 in real for _, real in fixed.trace))


@needs_engine
class TheFix(unittest.TestCase):
    def test_every_residue_hits_like_the_frozen_layout(self):
        for scale in SCALES:
            frozen, fixed = sweep("frozen", scale), sweep("fixed", scale)
            with self.subTest(scale=scale):
                self.assertEqual(fixed, frozen)
                for residue in range(64):
                    length = scale + residue
                    self.assertEqual(fixed[residue], (floor64(length), floor64(length - 1)))
                    self.assertGreaterEqual(fixed[residue][1], scale - 64)

    def test_hash_lookahead_drafter_and_retention_variants_match_the_frozen_layout(self):
        residues = (0, 1, 2, 3, 17, 48, 63)
        for engine in ({"hash_lookahead": 1}, {"dspark": False}, {"lookahead": 8}, {"retention": None},
                       {"retention": 1024}, {"retention": 64}):
            with self.subTest(**engine):
                self.assertEqual(sweep("fixed", 8192, residues, **engine), sweep("frozen", 8192, residues, **engine))

    def test_a_decoded_turn_and_the_next_one(self):
        for layout in ("frozen", "fixed"):
            for length in (8192 + 48, 3000, 700):
                with self.subTest(layout=layout, length=length):
                    run = sim.Engine(layout)
                    request, _ = run.run(TOKENS[:length], outputs=300)
                    turn = list(request.all_token_ids) + [7] * 500
                    self.assertEqual(run.run(turn)[1], floor64(length))
                    self.assertEqual(run.leaked(), 0)

    def test_a_shared_prefix_is_pinned_by_the_second_request_and_hit_by_the_third(self):
        # 20,080 is 48 past 20,032, and 33 more tokens end past the next boundary: no prompt ends at the junction.
        shared = TOKENS[:20080]
        for layout, hit in (("frozen", 20032), ("fixed", 20032), ("patch6", 0)):
            with self.subTest(layout=layout):
                run = sim.Engine(layout)
                self.assertEqual(run.run(shared + [11] * 33)[1], 0)
                self.assertEqual(run.run(shared + [12] * 33)[1], 0)
                self.assertEqual(run.run(shared + [13] * 33)[1], hit)

    def test_random_chunks_lengths_and_turns(self):
        # The token budget is shared between requests, so a chunk can end anywhere.
        for seed in range(12):
            source = random.Random(seed)
            length = source.randrange(1, 6000)
            outputs = source.randrange(0, 200)
            hits = {}
            for layout in ("frozen", "fixed"):
                chunks = random.Random(seed)
                run = sim.Engine(layout, seed=seed)
                request, _ = run.run(TOKENS[:length], outputs=outputs, chunks=lambda: chunks.randrange(1, 1025))
                turn = list(request.all_token_ids) + [7] * source.randrange(1, 300)
                hits[layout] = (run.run(turn, chunks=lambda: chunks.randrange(1, 1025))[1],
                                run.run(TOKENS[:length])[1], run.leaked())
            with self.subTest(seed=seed, length=length, outputs=outputs):
                self.assertEqual(hits["fixed"], hits["frozen"])
                self.assertEqual(hits["fixed"][2], 0)

    def test_it_frees_what_the_tail_only_manager_frees(self):
        # The same cold request on patch 6's manager and on the fixed one, step by step.
        for length, outputs in ((150000, 96), (8192 + 17, 300), (5, 40)):
            traces = {}
            for layout in ("patch6", "fixed"):
                run = sim.Engine(layout, seed=3)
                run.run(TOKENS[:length], outputs=outputs)
                traces[layout] = run
                self.assertEqual(run.leaked(), 0)
                for manager in run.conv:
                    self.assertEqual((dict(manager.req_to_blocks), manager.num_cached_block,
                                      manager._num_null_prefix_blocks), ({}, {}, {}))
            tail, fixed = traces["patch6"].trace, traces["fixed"].trace
            self.assertEqual([start for start, _ in tail], [start for start, _ in fixed])
            with self.subTest(length=length):
                for (start, before), (_, after) in zip(tail, fixed):
                    extra = set(after) - set(before)
                    # Every block the tail-only manager holds is held; every other one ends on a boundary.
                    self.assertLessEqual(set(before), set(after))
                    self.assertTrue(all(index % 8 == 7 for index in extra), (start, extra))
                    # Nothing below the reach of the next step survives: the driver checks it on each step.
                    self.assertGreaterEqual(min(after), (start - 3) // 8)
                self.assertLessEqual(traces["fixed"].peak_conv_blocks, 25)

    def test_admission_bound_and_the_peak_it_covers(self):
        self.assertEqual({layout: sim.Engine(layout).bound for layout in sim.LAYOUTS},
                         {"frozen": 130, "patch6": 8, "fixed": 25})
        self.assertEqual({layout: sim.Engine(layout, dspark=False).bound for layout in sim.LAYOUTS},
                         {"frozen": 130, "patch6": 4, "fixed": 21})
        run = sim.Engine("fixed")
        run.run(TOKENS[:150000], outputs=96)
        # A 1,024-token chunk in flight holds its 16 boundary blocks and the tails: more than patch 6's 8.
        self.assertGreater(run.peak_conv_blocks, 16)
        self.assertLessEqual(run.peak_conv_blocks, run.bound)

    def test_capacity_arithmetic_is_the_engines(self):
        for dspark in (True, False):
            for layout, flags in (("frozen", {}), ("patch6", {"conv_tail": True}),
                                  ("fixed", {"conv_tail": True, "conv_tail_fix": True})):
                with self.subTest(layout=layout, dspark=dspark):
                    self.assertEqual(capacity.pages(sim.MAX_LEN, sim.CHUNK, dspark, **flags),
                                     sim.pages_per_request(layout, dspark))
        self.assertEqual([sim.pages_per_request(layout) for layout in sim.LAYOUTS], [5075, 4343, 4445])


@needs_engine
class TheCheck(unittest.TestCase):
    """prefix_cache.PLAN, replayed with each launch's real pool size: what the GPU check should report."""

    W58_ORDER = ("seed", "shared-prefix-cached", "repeat-cached", "shared-prefix-cold", "generate",
                 "extension-cold", "extension-cached")

    def engine(self, layout):
        return sim.Engine(layout, pool=POOLS[layout], dspark=layout != "frozen")

    def test_the_plan_engages_on_the_frozen_and_fixed_layouts_and_not_on_patch6(self):
        table = {layout: replay(self.engine(layout)) for layout in sim.LAYOUTS}
        self.assertEqual(table, REPLAY["plan"])
        scored = {"repeat-cached": 150016, "shared-prefix-cached": 149952, "extension-cached": 149952}
        for layout in ("frozen", "fixed"):
            with self.subTest(layout=layout):
                for item in prefix_cache.PLAN:
                    self.assertEqual(table[layout][item["name"]], 0 if item["cold"] else scored[item["name"]])
                self.assertTrue(all(table[layout][name] >= prefix_cache.MIN_HIT for name in scored))
        self.assertEqual(set(table["patch6"].values()), {0})
        self.assertEqual({cached for _, _, cached in prefix_cache.PAIRS}, set(scored))

    def test_w58s_order_cannot_engage_on_any_layout(self):
        by_name = {item["name"]: item for item in prefix_cache.PLAN}
        old = [by_name[name] for name in self.W58_ORDER]
        table = {layout: replay(self.engine(layout), old) for layout in sim.LAYOUTS}
        self.assertEqual(table, REPLAY["w58_order"])
        # W58 read 0 on all seven requests of route C.
        self.assertEqual(set(table["patch6"].values()), {0})
        for layout in ("frozen", "fixed"):
            with self.subTest(layout=layout):
                # The first request at the shared prefix only pins it; the cold twin evicts the turn.
                self.assertEqual((table[layout]["shared-prefix-cached"], table[layout]["extension-cached"]), (0, 0))
                self.assertGreaterEqual(table[layout]["repeat-cached"], prefix_cache.MIN_HIT)


@needs_engine
class TheOverlay(unittest.TestCase):
    def test_only_patch6s_manager_is_replaced(self):
        fix.install()
        fix.install()
        asked = patch6._ConvTailManager.layer_config(sim.spec(8), **sim.TAIL)
        self.assertIs(asked.manager_config.manager_cls, fix.ConvTailBoundaryManager)
        self.assertEqual(asked.manager_config.params.boundary_tokens, 64)
        # Patch 6's class is untouched, and it is the one the miss was reproduced on.
        self.assertIs(patch6._ConvTailManager, sim.UNFIXED_MANAGER)
        self.assertEqual(patch6._ConvTailManager.__bases__, (DFlashSlidingWindowManager,))
        self.assertIs(sim.UNFIXED_MANAGER.config(**sim.TAIL).manager_cls, sim.UNFIXED_MANAGER)
        drafter = DFlashSlidingWindowManager.layer_config(sim.spec(64), sliding_window=1024)
        self.assertIs(drafter.manager_config.manager_cls, DFlashSlidingWindowManager)
        plain = SlidingWindowManager.layer_config(sim.spec(8), sliding_window=4)
        self.assertIs(plain.manager_config.manager_cls, SlidingWindowManager)
        self.assertNotIn("layer_config", vars(SlidingWindowManager))
        self.assertIsNone(sim.UNFIXED_LAYER_CONFIG)
        self.assertEqual(vars(SingleTypeKVCacheManager)["layer_config"].__func__.__module__,
                         SingleTypeKVCacheManager.__module__)

    def test_the_fixed_layer_config_crosses_processes(self):
        fix.install()
        asked = patch6._ConvTailManager.layer_config(sim.spec(8), **sim.TAIL)
        self.assertEqual(pickle.loads(pickle.dumps(asked)), asked)
        self.assertEqual(fix.ConvTailBoundaryManager.__module__, "lmark_conv_tail_fix")

    def test_hits_and_retention_are_the_plain_sliding_window_code(self):
        manager = fix.ConvTailBoundaryManager
        self.assertIs(manager.find_longest_cache_hit.__func__, SlidingWindowManager.find_longest_cache_hit.__func__)
        self.assertIs(manager.reachable_block_mask.__func__, SlidingWindowManager.reachable_block_mask.__func__)
        self.assertIsNot(DFlashSlidingWindowManager.reachable_block_mask.__func__,
                         SlidingWindowManager.reachable_block_mask.__func__)

    def test_digests(self):
        self.assertEqual(fix.SHA256, hashlib.sha256(open(fix.__file__, "rb").read()).hexdigest())
        self.assertEqual(hashlib.sha256(open(patch6.__file__, "rb").read()).hexdigest(), fix.PATCH6_SHA256)

    def test_it_refuses_another_patch6_a_launch_without_conv_tail_and_another_alignment(self):
        fix.install()
        with patch.object(fix, "PATCH6_SHA256", "0" * 64):
            with self.assertRaisesRegex(RuntimeError, "not the patch 6 it was written for"):
                patch6._ConvTailManager.layer_config(sim.spec(8), **sim.TAIL)
        with patch.dict(os.environ, {"INKLING_CONV_TAIL": "0"}):
            with self.assertRaisesRegex(RuntimeError, "without INKLING_CONV_TAIL=1"):
                fix.install()
        run = sim.Engine("fixed")
        for manager in run.conv:
            manager.cache_hit_alignment_tokens = 8
        with self.assertRaisesRegex(ValueError, "hits align to 8 tokens"):
            run.run(TOKENS[:100])
        config = fix.ConvTailBoundaryManager.config(**sim.TAIL)
        with self.assertRaisesRegex(ValueError, "does not divide the hit boundary"):
            fix.ConvTailBoundaryManager.max_admission_blocks(config, 48, 1024, sim.MAX_LEN)


if __name__ == "__main__":
    unittest.main()
