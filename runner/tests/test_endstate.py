"""End-state classification (RFC-0003 section 7)."""
import unittest

import helpers  # noqa: F401  (puts runner/ on sys.path)
from lmark_core.endstate import classify, terminal_state, turn_ended


class EndStateTests(unittest.TestCase):
    def test_done_and_blocked_are_charged_to_the_system(self):
        self.assertEqual(classify("done"), ("done", None, "system"))
        self.assertEqual(classify("done", ["engine restarted"]), ("done", None, "system"))
        self.assertEqual(classify("blocked")[0::2], ("blocked", "system"))
        self.assertEqual(classify("blocked", ["relay drop"])[0::2], ("blocked", "system"))

    def test_error_exited_stalled_without_evidence_are_the_systems(self):
        self.assertEqual(classify("error"), ("error", "omp reported an error", "system"))
        self.assertEqual(classify("stalled"), ("stalled", "no progress for the stall window", "system"))
        self.assertEqual(classify("exited", exit_code=0), ("exited", "exited (code 0)", "system"))
        self.assertEqual(classify("exited"), ("exited", "exited", "system"))

    def test_evidence_turns_them_into_infra_fail(self):
        for observed in ("error", "exited", "stalled"):
            with self.subTest(observed=observed):
                state, reason, charged = classify(observed, ["relay: upstream closed mid-stream"], exit_code=1)
                self.assertEqual((state, charged), ("infra-fail", "infra"))
                self.assertIn("relay: upstream closed mid-stream", reason)
                self.assertTrue(reason.startswith("exited (code 1)" if observed == "exited" else observed))

    def test_blank_evidence_is_no_evidence(self):
        self.assertEqual(classify("error", ["", "  "])[0], "error")

    def test_runner_detected_infra_failure_wins(self):
        self.assertEqual(classify("done", runner_infra="prompt-mismatch"), ("infra-fail", "prompt-mismatch", "infra"))

    def test_unknown_observed_state_is_infra_fail(self):
        self.assertEqual(classify(None)[0::2], ("infra-fail", "infra"))
        self.assertEqual(classify("idle")[0::2], ("infra-fail", "infra"))

    def test_background_jobs_are_named(self):
        self.assertEqual(classify("done", background_jobs=2)[1], "2 background job(s) still listed at the end")

    def test_hc_status_shapes(self):
        self.assertEqual(terminal_state({"status": {"app": "omp", "state": "idle"}}), "idle")
        self.assertEqual(terminal_state({"status": "done"}), "done")
        self.assertIsNone(terminal_state({}))
        self.assertIsNone(terminal_state(None))

    def test_turn_end(self):
        self.assertTrue(turn_ended("done", 1, 0))
        self.assertTrue(turn_ended("blocked", 0, 0))
        self.assertTrue(turn_ended("error", 0, 0))
        self.assertFalse(turn_ended("idle", 0, 0))  # idle before any turn is the start, not the end
        self.assertTrue(turn_ended("idle", 2, 1))
        self.assertFalse(turn_ended("working", 5, 0))


if __name__ == "__main__":
    unittest.main()
