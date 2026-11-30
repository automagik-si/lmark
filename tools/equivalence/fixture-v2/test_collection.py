"""Regression tests for sampled requests and fixture v2 verdicts."""
from dataclasses import asdict
import json
import unittest
from unittest.mock import MagicMock

from detector import CAP, EOS
from sampled import MANIFEST_SHA, NVFP4, completion, fixture, nvfp4_request, nvfp4_tokens, q8_request, slots
from score import score


class SampledRequests(unittest.TestCase):
    def test_frozen_request_slots(self):
        manifest = fixture()
        seen = set()
        for task, seed, record in slots(manifest):
            body = nvfp4_request(manifest, task, seed, record["ids"])
            self.assertEqual(body["prompt"], record["ids"])
            self.assertEqual(body["seed"], seed)
            seen.add(body["cache_salt"])
            self.assertEqual((body["temperature"], body["top_p"], body["max_tokens"]), (1.0, 0.95, CAP))
            self.assertEqual((body["top_k"], body["min_p"], body["stop"], body["stop_token_ids"]),
                             (0, 0, [], [EOS]))
            self.assertEqual(q8_request(record["ids"], seed).split(),
                             list(map(str, ["S", CAP, seed, len(record["ids"]), *record["ids"]])))
        self.assertEqual(len(seen), 40)

    def test_nvfp4_sends_one_serialized_request(self):
        manifest = fixture()
        task, seed, record = next(slots(manifest))
        payload = nvfp4_request(manifest, task, seed, record["ids"])
        client = NVFP4()
        client.client = MagicMock()
        response = client.client.open.return_value.__enter__.return_value
        response.read.return_value = '{"choices":[]}'
        self.assertEqual(client.complete(payload), {"choices": []})
        client.client.open.assert_called_once()
        request = client.client.open.call_args.args[0]
        self.assertEqual(request.full_url, "http://127.0.0.1:8000/v1/completions")
        self.assertEqual(json.loads(request.data), payload)

    def test_nvfp4_checks_usage_and_stop_including_eos_at_cap(self):
        for tokens, reason, stop in (([23, EOS], "stop", None),
                                     ([23] * (CAP - 1) + [EOS], "stop", EOS),
                                     ([23] * CAP, "length", None)):
            candidate = {"token_ids": tokens, "prompt_token_ids": [12], "finish_reason": reason,
                         "stop_reason": stop}
            reply = {"choices": [candidate], "usage": {"completion_tokens": len(tokens), "prompt_tokens": 1}}
            self.assertEqual(nvfp4_tokens(reply, [12]), tokens)
            with self.assertRaises(ValueError):
                nvfp4_tokens(reply, [13])
            reply["usage"]["completion_tokens"] -= 1
            with self.assertRaises(ValueError):
                nvfp4_tokens(reply, [12])
            reply["usage"]["completion_tokens"] += 1
            candidate["finish_reason"] = "abort"
            with self.assertRaises(ValueError):
                nvfp4_tokens(reply, [12])
        for malformed in ([], [23], [EOS, 23], [200058, EOS], [True, EOS]):
            with self.assertRaises(ValueError):
                completion(malformed)


def evidence(manifest, arm, misses=(), caps=(), loops=()):
    attempts = []
    for index, (task, seed, record) in enumerate(slots(manifest)):
        if index in caps:
            tokens = [23] * CAP
        elif index in loops:
            tokens = [23] * 64 + [EOS]
        else:
            tokens = [23, EOS]
        attempts.append({"task": task, "seed": seed, "test_sha256": record["test_sha256"],
                         "tokens": tokens, "detector": asdict(completion(tokens)),
                         "passed": index not in (*misses, *caps, *loops), "status": "complete"})
    return {"arm": arm, "attempts": attempts, "manifest_sha256": MANIFEST_SHA, "status": "complete"}


class Verdicts(unittest.TestCase):
    def setUp(self):
        self.manifest = fixture()

    def test_incomplete_is_inconclusive_and_duplicate_slot_is_invalid(self):
        q8 = evidence(self.manifest, "q8")
        q8["attempts"][-1]["status"] = "invalid"
        summary = score(self.manifest, q8)
        self.assertEqual(summary["q8"]["valid"], 39)
        self.assertEqual(summary["verdict"], "inconclusive")
        q8["attempts"][-1] = q8["attempts"][0]
        with self.assertRaises(ValueError):
            score(self.manifest, q8)

    def test_q8_qualification_bars_are_inclusive(self):
        manifest = self.manifest
        q8 = evidence(manifest, "q8", misses=(10, 15), caps=(0,), loops=(5,))
        bars = score(manifest, q8)["q8"]["bars"]
        self.assertEqual(bars, {"pass_rate": True, "loop_or_cap_rate": True, "per_task": True})
        for bad in (evidence(manifest, "q8", misses=(0, 1)),
                    evidence(manifest, "q8", caps=(0, 5, 10)),
                    evidence(manifest, "q8", misses=(0, 5, 10, 15, 20))):
            self.assertEqual(score(manifest, bad)["verdict"], "unqualified")

    def test_qualified_reference_requires_both_nvfp4_difference_bounds(self):
        manifest = self.manifest
        q8 = evidence(manifest, "q8", misses=(10,), caps=(0,))
        good = evidence(manifest, "nvfp4", misses=(10,), caps=(0,), loops=(5,))
        summary = score(manifest, q8, good)
        self.assertEqual(summary["verdict"], "pass")
        self.assertEqual(summary["nvfp4"]["cap"], 1)
        self.assertEqual(summary["nvfp4"]["loop"], 1)
        for field in ("q8_minus_nvfp4_pass_rate", "nvfp4_minus_q8_loop_or_cap_rate"):
            self.assertEqual(summary[field]["adverse"], 1)
            self.assertAlmostEqual(summary[field]["point"], 1 / 40)
            self.assertLessEqual(summary[field]["upper"], 0.175)
        pass_diff = evidence(manifest, "nvfp4", misses=(5, 10, 15), caps=(0,))
        stall_diff = evidence(manifest, "nvfp4", caps=(0, 5, 10))
        for arm, criterion in ((pass_diff, "pass_rate_difference"), (stall_diff, "loop_or_cap_rate_difference")):
            failed = score(manifest, q8, arm)
            self.assertEqual(failed["verdict"], "fail")
            self.assertFalse(failed["nvfp4"]["bars"][criterion])


if __name__ == "__main__":
    unittest.main()
