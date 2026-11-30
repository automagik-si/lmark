"""Regression tests for scoring a declared D arm against the frozen fixture-v2 Q8 evidence."""
from pathlib import Path
import unittest

import run
from score import FROZEN_Q8_SHA, frozen_q8


class ArmDirectories(unittest.TestCase):
    def test_w53_directory_keeps_the_original_collection(self):
        self.assertIsNone(run.arm_of(Path("/models/results/w53-fixture-v2.UX0YZW")))

    def test_arm_is_read_from_the_window_directory_and_must_be_declared(self):
        arm = run.arm_of(Path("/models/results/d-prefill-chunk-1280.AbC123/fixture-v2"))
        self.assertEqual((arm["arm"], arm["field"], arm["env"]),
                         ("prefill-chunk-1280", "max_num_batched_tokens", {"BATCH": "1280"}))
        self.assertEqual(run.arm_of(Path("/models/results/d-dspark.x1/fixture-v2"))["field"],
                         "speculative_config")
        for path in ("/models/results/d-prefill-chunk-1280.AbC123", "/models/results/d-probe.AbC123/fixture-v2",
                     "/models/results/d-prefill-chunk-1280/fixture-v2", "/models/results/x.AbC/fixture-v2",
                     "/tmp/d-dspark.x1/fixture-v2", "/models/results/d-dspark.x1/other"):
            with self.subTest(path=path):
                with self.assertRaises(ValueError):
                    run.arm_of(Path(path))
        with self.assertRaises(FileNotFoundError):
            run.arm_of(Path("/models/results/d-undeclared.x1/fixture-v2"))

    def test_arm_is_scored_only_against_the_frozen_q8_evidence(self):
        self.assertEqual(FROZEN_Q8_SHA[:8], "f69219c9")
        self.assertEqual(frozen_q8(FROZEN_Q8_SHA), FROZEN_Q8_SHA)
        for digest in (None, "", "0" * 64):
            with self.assertRaises(ValueError):
                frozen_q8(digest)

    def test_seed_reuses_the_w53_preflight_only(self):
        self.assertEqual(run.W53_PREFLIGHT_SHA[:8], "3a4408be")
        with self.assertRaisesRegex(ValueError, "reuses the W53 preflight"):
            run.seed(Path("/nonexistent/d-dspark.x1/fixture-v2"), "0" * 64)


if __name__ == "__main__":
    unittest.main()
