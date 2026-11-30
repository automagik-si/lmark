import json
import math
from pathlib import Path
import tempfile
import unittest

import prefix_cache

PROMPT = list(range(1000, 1040))
# 64 frozen reference rows: argmax n and the five token IDs scored at that position.
REFERENCE = [{"argmax": 500 + n, "top5": [[500 + n, -0.1], [1, -3.0], [2, -4.0], [3, -5.0], [4, -6.0]]}
             for n in range(64)]
COLD = [-0.2, -2.5, -4.0, -5.0, -6.0]
TURN = [700 + n for n in range(prefix_cache.GENERATED)]


class Engine:
    """Answers like the completions endpoint with sparse retention: a salt's first request is cold, and so
    is the first request at a junction no earlier prompt ended on; later ones hit the cache."""

    def __init__(self, hit=149504, cached=COLD, cached_argmax=None, eos_at=None):
        self.hit, self.cached, self.cached_argmax, self.eos_at = hit, cached, cached_argmax, eos_at
        self.calls = []
        self.seen = set()

    def __call__(self, ids, salt, max_tokens=1, logprob_ids=None, top=None, min_tokens=0):
        pin = ids[:len(PROMPT)] == PROMPT and len(ids) > len(PROMPT) and ids[len(PROMPT)] == 1
        cold = salt not in self.seen or pin
        self.seen.add(salt)
        self.calls.append({"ids": ids, "salt": salt, "max_tokens": max_tokens, "logprob_ids": logprob_ids,
                           "min_tokens": min_tokens, "cold": cold})
        usage = {"prompt_tokens": len(ids), "prompt_tokens_details": {"cached_tokens": 0 if cold else self.hit}}
        if max_tokens > 1:
            tokens = list(TURN)
            if self.eos_at is not None:
                tokens[self.eos_at] = 200006
            return {"token_ids": tokens, "finish_reason": "length"}, usage
        wanted = logprob_ids or [11, 12, 13, 14, 15]
        values = COLD if cold else self.cached
        row = {f"token_id:{token}": value for token, value in zip(wanted, values)}
        if logprob_ids is None:
            row["token_id:99"] = -30.0
        argmax = wanted[0] if cold or self.cached_argmax is None else self.cached_argmax
        return {"token_ids": [argmax], "logprobs": {"top_logprobs": [row]}}, usage


class Collection(unittest.TestCase):
    def collect(self, engine):
        with tempfile.TemporaryDirectory() as temporary:
            output = Path(temporary)
            try:
                result = prefix_cache.collect(output, PROMPT, REFERENCE, send=engine, nonce="n1")
            finally:
                self.saved = json.loads((output / "prefix-cache.json").read_text())
            with self.assertRaises(FileExistsError):
                prefix_cache.collect(output, PROMPT, REFERENCE, send=engine, nonce="n2")
        return result

    def test_requests_share_the_prefix_and_each_cached_one_has_a_cold_twin(self):
        engine = Engine()
        result = self.collect(engine)
        forced = PROMPT + [500 + n for n in range(prefix_cache.FORCED)]
        calls = {name: call for name, call in zip([item["name"] for item in prefix_cache.PLAN], engine.calls)}
        # Lead ruling "plan ok" (W59): no cold twin between a request and its cached twin, and a request
        # that only pins the shared-prefix junction before the one scored there.
        self.assertEqual(list(calls), ["shared-prefix-cold", "seed", "repeat-cached", "junction-pin",
                                       "shared-prefix-cached", "generate", "extension-cached", "extension-cold"])
        # Two requests run 33 different tokens past the prompt; the third shares exactly the prompt with them.
        self.assertEqual((calls["seed"]["ids"], calls["shared-prefix-cached"]["ids"]), (forced, PROMPT))
        other = calls["junction-pin"]["ids"]
        self.assertEqual((len(other), other[:len(PROMPT)], other[len(PROMPT) + 1:]),
                         (len(forced), PROMPT, forced[len(PROMPT) + 1:]))
        self.assertNotEqual(other[len(PROMPT)], forced[len(PROMPT)])
        self.assertEqual({calls[name]["salt"] for name in ("seed", "junction-pin", "shared-prefix-cached")},
                         {calls["repeat-cached"]["salt"]})
        self.assertEqual(calls["repeat-cached"]["ids"], forced)
        self.assertEqual(calls["shared-prefix-cold"]["ids"], PROMPT)
        self.assertEqual(calls["extension-cold"]["ids"], PROMPT + TURN)
        self.assertEqual(calls["extension-cached"]["ids"], PROMPT + TURN)
        self.assertEqual(calls["extension-cached"]["salt"], calls["generate"]["salt"])
        self.assertEqual((calls["generate"]["max_tokens"], calls["generate"]["min_tokens"]), (96, 96))
        self.assertEqual([call["cold"] for call in engine.calls], [item["cold"] for item in prefix_cache.PLAN])
        self.assertEqual(len({call["salt"] for call in engine.calls}), 4)
        for call in engine.calls:
            self.assertFalse(set("@/\\\0").intersection(call["salt"]))
        # Reference positions are scored on the frozen top-5 IDs; the generated turn on its cold twin's own.
        self.assertEqual(calls["seed"]["logprob_ids"], [500 + prefix_cache.FORCED, 1, 2, 3, 4])
        self.assertEqual(calls["shared-prefix-cached"]["logprob_ids"], [500, 1, 2, 3, 4])
        self.assertIsNone(calls["extension-cached"]["logprob_ids"])
        self.assertEqual(calls["extension-cold"]["logprob_ids"], [11, 12, 13, 14, 15])
        self.assertIsNone(calls["junction-pin"]["logprob_ids"])
        self.assertEqual([(row["junction"], row["cold"], row["cached"]) for row in result["positions"]],
                         [("shared-prefix", "shared-prefix-cold", "shared-prefix-cached"),
                          ("repeat", "seed", "repeat-cached"),
                          ("extension", "extension-cold", "extension-cached")])
        self.assertEqual((result["verdict"], result["top1_matches"], result["mean_kl_nats"]), ("pass", 3, 0.0))
        self.assertTrue(result["cached_path_engaged"])
        self.assertEqual({row["cached_tokens"] for row in result["positions"]}, {149504})
        self.assertEqual(self.saved["requests"]["junction-pin"]["cached_tokens"], 0)
        for row in result["positions"]:
            self.assertGreaterEqual(row["cached_wall_seconds"], 0)
            self.assertGreaterEqual(row["cold_wall_seconds"], 0)
        self.assertEqual(result["settings"]["cold_prefill_seconds_w58"], 87)
        self.assertEqual((self.saved["status"], self.saved["verdict"]), ("complete", "pass"))

    def test_a_hit_on_the_request_that_should_only_pin_the_junction_is_not_a_pass(self):
        engine = Engine()
        engine.seen = {"rfc0059-prefix:shared:n1"}
        inner = engine.__call__
        result = self.collect(lambda ids, salt, **kwargs: (
            inner(ids, salt, **kwargs)[0],
            {"prompt_tokens": len(ids), "prompt_tokens_details": {"cached_tokens": 149504}}))
        self.assertEqual((result["verdict"], result["cached_path_engaged"]), ("inconclusive", False))

    def test_small_numerical_differences_pass_and_gate3s_bars_fail_the_rest(self):
        near = self.collect(Engine(cached=[-0.205, -2.45, -4.0, -5.0, -6.0]))
        self.assertEqual(near["verdict"], "pass")
        self.assertTrue(0 < near["mean_kl_nats"] < 0.001)
        flipped = self.collect(Engine(cached_argmax=1))
        self.assertEqual((flipped["verdict"], flipped["rules"]["top1"], flipped["top1_matches"]),
                         ("fail", False, 0))
        far = self.collect(Engine(cached=[-2.5, -0.2, -4.0, -5.0, -6.0]))
        self.assertEqual((far["verdict"], far["rules"]["absolute"]), ("fail", False))
        self.assertGreater(far["mean_kl_nats"], 0.10)
        missing = self.collect(Engine(cached=[-math.inf, -2.5, -4.0, -5.0, -6.0]))
        self.assertEqual((missing["verdict"], missing["rules"]["finite"]), ("fail", False))
        self.assertEqual(self.saved["verdict"], "fail")

    def test_without_a_prefix_hit_the_check_is_inconclusive(self):
        result = self.collect(Engine(hit=0))
        self.assertEqual((result["verdict"], result["cached_path_engaged"]), ("inconclusive", False))
        self.assertTrue(all(result["rules"].values()))

    def test_a_turn_that_ends_early_stops_the_check(self):
        with self.assertRaisesRegex(ValueError, "96 tokens without EOS"):
            self.collect(Engine(eos_at=40))
        self.assertEqual(self.saved["status"], "incomplete")
        self.assertIn("96 tokens", self.saved["error"])

    def test_only_a_route_that_declares_the_check_runs_it(self):
        self.assertEqual(prefix_cache.route_of(Path("/models/results/d-dspark-fit-b.AbC123"))["route"], "B")
        for path in ("/models/results/d-dspark-fit-a-seqs2.AbC123", "/models/results/d-dspark.x1",
                     "/tmp/d-dspark-fit-b.x1", "/models/results/d-dspark-fit-b"):
            with self.subTest(path=path):
                with self.assertRaises(ValueError):
                    prefix_cache.route_of(Path(path))

    def test_the_engines_infinity_sentinel_is_read_as_gate1_reads_it(self):
        choice = {"token_ids": [7], "logprobs": {"top_logprobs": [
            {"token_id:7": -0.01, "token_id:8": -9999.0, "token_id:9": -5.0, "token_id:10": -6.0,
             "token_id:11": -7.0}]}}
        row = prefix_cache.distribution(choice, [7, 8, 9, 10, 11])
        self.assertEqual((row["argmax"], row["logprobs"][1]), (7, -math.inf))
        self.assertEqual(prefix_cache.distribution(choice)["ids"], [7, 9, 10, 11, 8])
        with self.assertRaises(ValueError):
            prefix_cache.distribution(choice, [7, 8, 9, 10, 12])


if __name__ == "__main__":
    unittest.main()
