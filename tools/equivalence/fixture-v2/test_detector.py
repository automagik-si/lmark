import hashlib
import json
import os
from pathlib import Path
import unittest

from detector import CAP, EOS, Completion, classify


class DetectorTests(unittest.TestCase):
    def test_single_token_minimum_span(self):
        self.assertEqual(classify([7] * 63 + [EOS]), Completion("complete"))
        self.assertEqual(classify([7] * 64 + [EOS]), Completion("loop", 1, 1))

    def test_exact_eight_copies_and_partial_copy(self):
        cycle = list(range(16))
        self.assertEqual(classify(cycle * 7 + cycle[:-1] + [EOS]), Completion("complete"))
        self.assertEqual(classify([90, 91] + cycle * 8 + cycle[:4] + [EOS]),
                         Completion("loop", 16, 3))

    def test_maximum_period_and_bounded_window(self):
        self.assertEqual(classify(list(range(128)) * 8 + [EOS]), Completion("loop", 128, 1))
        self.assertEqual(classify(list(range(129)) * 8 + [EOS]), Completion("complete"))

    def test_recovered_repetition_is_not_terminal(self):
        self.assertEqual(classify([7] * 1200 + [8, EOS]), Completion("complete"))

    def test_cap_has_priority_and_eos_at_budget_is_a_stop(self):
        self.assertEqual(classify([7] * CAP), Completion("cap", 1, 1))
        self.assertEqual(classify(list(range(CAP))), Completion("cap"))
        self.assertEqual(classify([*range(CAP - 1), EOS]), Completion("complete"))
        self.assertEqual(classify([7] * (CAP - 1) + [EOS]), Completion("loop", 1, 1))

    def test_malformed_transcripts(self):
        for tokens in ([], [1], [-1, EOS], [True, EOS], [EOS, EOS], [7] * (CAP + 1)):
            with self.subTest(size=len(tokens)), self.assertRaises(ValueError):
                classify(tokens)

    @unittest.skipUnless(os.environ.get("W51_TRANSCRIPT_ROOT"), "private transcript root was not supplied")
    def test_saved_transcripts(self):
        root = Path(os.environ["W51_TRANSCRIPT_ROOT"])
        manifest = json.loads(Path(__file__).with_name("manifest.json").read_bytes())
        for path, replay in manifest["historical_transcripts"].items():
            with self.subTest(path=path):
                raw = (root / path).read_bytes()
                self.assertEqual(hashlib.sha256(raw).hexdigest(), replay["sha256"])
                document = json.loads(raw)
                self.assertEqual(set(document["coding"]), set(replay["expected"]))
                for task, row in document["coding"].items():
                    with self.subTest(task=task):
                        want = Completion(*replay["expected"][task])
                        self.assertEqual(classify(row["tokens"], replay["cap"]), want)
                        self.assertEqual(want.kind == "cap",
                                         row.get("failure") == "completion hit the output cap")


if __name__ == "__main__":
    unittest.main()
