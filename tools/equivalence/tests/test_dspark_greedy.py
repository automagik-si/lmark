import json
from pathlib import Path
import tempfile
import unittest

import dspark_greedy
from dspark_greedy import SLOTS, collect, compare, first_difference, require_baseline, verdict


class TokenMatch(unittest.TestCase):
    def test_first_difference(self):
        self.assertIsNone(first_difference([1, 2, 3], [1, 2, 3]))
        self.assertIsNone(first_difference([], []))
        self.assertEqual(first_difference([1, 2, 3], [1, 9, 3]), 1)
        self.assertEqual(first_difference([1, 2, 3], [9, 2, 3]), 0)
        # A shorter or longer emission differs at the first position one side lacks.
        self.assertEqual(first_difference([1, 2, 3], [1, 2]), 2)
        self.assertEqual(first_difference([1, 2], [1, 2, 3]), 2)

    def test_compare_counts_positions_up_to_and_including_the_first_difference(self):
        self.assertEqual(compare([5, 6, 7], [5, 6, 7]),
                         {"match": True, "first_difference": None, "target_tokens": 3, "emitted_tokens": 3,
                          "compared_positions": 3})
        row = compare([5, 6, 7, 8], [5, 6, 0, 8])
        self.assertEqual((row["match"], row["first_difference"], row["compared_positions"],
                          row["target_token"], row["emitted_token"]), (False, 2, 3, 7, 0))
        self.assertEqual(compare([5, 6], [5])["emitted_token"], None)

    def test_any_difference_fails_and_a_missing_prompt_is_incomplete(self):
        same = {key: compare([1, 2], [1, 2]) for key in SLOTS}
        self.assertEqual(verdict(same), "pass")
        self.assertEqual(verdict(same | {"cents": compare([1, 2], [1, 3])}), "fail")
        self.assertEqual(verdict({key: same[key] for key in SLOTS[:4]}), "incomplete")
        self.assertEqual(verdict(same | {"cents": {"cache_salt": "x"}}), "incomplete")

    def test_w48_pin_names_the_five_slots_and_the_cap(self):
        self.assertEqual(SLOTS, ("intervals", "csv", "dependencies", "splice", "cents"))
        self.assertEqual((dspark_greedy.CAP, dspark_greedy.W48_TOKENS, dspark_greedy.W48_SHA[:8]),
                         (8192, 19760, "ca9406d5"))


class Collector(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.output = Path(self.temporary.name)
        self.targets = {key: [index, 7, 200006] for index, key in enumerate(SLOTS)}
        self.prompts = {key: [100 + index] for index, key in enumerate(SLOTS)}
        self.calls = []

    def complete(self, emitted):
        def request(salt, ids, cap):
            self.calls.append((salt, ids, cap))
            key = SLOTS[len(self.calls) - 1]
            return {"token_ids": emitted.get(key, self.targets[key]), "finish_reason": "stop"}
        return request

    def test_one_cold_attempt_per_prompt_in_order(self):
        result = collect(self.output, "baseline", self.complete({}), self.targets, self.prompts)
        self.assertEqual((result["status"], result["verdict"]), ("complete", "pass"))
        self.assertEqual([ids for _, ids, _ in self.calls], [self.prompts[key] for key in SLOTS])
        self.assertEqual({cap for _, _, cap in self.calls}, {8192})
        salts = [salt for salt, _, _ in self.calls]
        self.assertEqual(len(set(salts)), 5)
        for salt in salts:
            self.assertLessEqual(len(salt), 128)
            self.assertFalse(set("@/\\\0").intersection(salt))
        with self.assertRaises(FileExistsError):
            collect(self.output, "baseline", self.complete({}), self.targets, self.prompts)
        self.assertEqual(len(self.calls), 5)

    def test_a_difference_is_located_and_fails(self):
        result = collect(self.output, "speculative", self.complete({"csv": [1, 8, 200006]}), self.targets,
                         self.prompts)
        self.assertEqual(result["verdict"], "fail")
        self.assertEqual(result["prompts"]["csv"]["first_difference"], 1)
        saved = json.loads((self.output / "greedy-speculative.json").read_text())
        self.assertEqual(saved["prompts"]["csv"]["tokens"], [1, 8, 200006])

    def test_operator_stop_ends_at_a_request_boundary(self):
        (self.output / "operator-stop").touch()
        with self.assertRaisesRegex(ValueError, "operator stopped"):
            collect(self.output, "baseline", self.complete({}), self.targets, self.prompts)
        self.assertEqual(self.calls, [])
        self.assertEqual(json.loads((self.output / "greedy-baseline.json").read_text())["verdict"], "incomplete")

    def test_no_dspark_request_without_a_reproduced_baseline(self):
        with self.assertRaisesRegex(ValueError, "no DSpark request is sent"):
            require_baseline(self.output)
        for baseline in ({"reproduced": False, "status": "complete"}, {"reproduced": True, "status": "incomplete"},
                         {"status": "complete", "verdict": "pass"}):
            (self.output / "greedy-baseline.json").write_text(json.dumps(baseline))
            with self.assertRaisesRegex(ValueError, "no DSpark request is sent"):
                require_baseline(self.output)
        (self.output / "greedy-baseline.json").write_text(json.dumps({"reproduced": True, "status": "complete"}))
        self.assertTrue(require_baseline(self.output)["reproduced"])


if __name__ == "__main__":
    unittest.main()
