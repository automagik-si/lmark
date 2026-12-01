import math
from pathlib import Path
import tempfile
import unittest
from unittest.mock import Mock, patch

import gate
import gate3
import gate3_coding
from gate3 import (MAX_RECORDED_MASS, TAU, TAUS, coarse_kl, distribution, flip_groups,
                   score_prompt, summarize)
from gate2 import group_rules


def logs(*probabilities):
    return tuple(math.log(p) if p else -math.inf for p in probabilities)


class Gate3Tests(unittest.TestCase):
    def test_guard_is_inclusive_for_each_tau_and_checks_both_sides(self):
        boundary = logs(MAX_RECORDED_MASS / 2, MAX_RECORDED_MASS / 2, 0, 0, 0)
        excessive = logs(0.5, 0.500011, 0, 0, 0)
        for tau in TAUS:
            with self.subTest(tau=tau):
                self.assertEqual(coarse_kl(boundary, boundary, tau), (0, 0, 0))
                with self.assertRaisesRegex(ValueError, "recorded mass"):
                    coarse_kl(excessive, boundary, tau)
                with self.assertRaisesRegex(ValueError, "recorded mass"):
                    coarse_kl(boundary, excessive, tau)

    def test_floor_is_only_on_residual_and_distributions_are_renormalized(self):
        ref = logs(0.5, 0.5, 0, 0, 0)
        comp = logs(0.5, 0.25, 0, 0, 0)
        for tau in TAUS:
            with self.subTest(tau=tau):
                normalized, residual = distribution(ref, tau)
                self.assertEqual(residual, 0)
                self.assertAlmostEqual(math.fsum(map(math.exp, normalized)), 1)
                self.assertEqual(normalized[2:5], (-math.inf,) * 3)
                value, ref_tail, comp_tail = coarse_kl(ref, comp, tau)
                self.assertEqual((ref_tail, comp_tail), (0, 0.25))
                expected = math.fsum(p * math.log(p / q) for p, q in zip(
                    (0.5 / (1 + tau), 0.5 / (1 + tau), tau / (1 + tau)), (0.5, 0.25, 0.25)))
                self.assertAlmostEqual(value, expected, places=14)

    def test_zero_token_mass_is_infinite_and_small_positive_mass_is_finite(self):
        ref = logs(1, 0, 0, 0, 0)
        self.assertEqual(coarse_kl(ref, logs(0, 1, 0, 0, 0), TAU)[0], math.inf)
        self.assertTrue(math.isfinite(coarse_kl(ref, (-1000, *logs(1, 0, 0, 0)), TAU)[0]))
        self.assertEqual(coarse_kl((-1000, *logs(1, 0, 0, 0)), logs(0, 1, 0, 0, 0), TAU)[0],
                         math.inf)

    def test_roundoff_cannot_make_kl_negative(self):
        ref = logs(0.5, 0.5, 0, 0, 0)
        comp = (ref[0], math.nextafter(ref[1], math.inf), *ref[2:])
        for tau in TAUS:
            self.assertGreaterEqual(coarse_kl(ref, comp, tau)[0], 0)

    def test_invalid_or_infinite_row_fails_group_for_either_arm(self):
        ids = [gate.EOS, 1, 2, 3, 4]
        logprobs = (0, "-inf", "-inf", "-inf", "-inf")
        ref = [{"argmax": gate.EOS, "top5": list(zip(ids, logprobs))}]
        valid = {"argmax": gate.EOS, "logprobs": dict(zip(map(str, ids), logprobs))}
        baseline = summarize(score_prompt("fixture", ref, [valid], TAU), TAU)
        for token, bad in ((gate.EOS, math.nan), (gate.EOS, math.inf), (gate.EOS, "-inf"),
                           (1, math.log(0.1))):
            with self.subTest(bad=bad):
                comp = valid | {"logprobs": valid["logprobs"] | {str(token): bad}}
                result = summarize(score_prompt("fixture", ref, [comp], TAU), TAU)
                self.assertEqual(result["max_kl_nats"], math.inf)
                self.assertEqual(len(result["invalid_positions"]), int(bad != "-inf"))
                self.assertFalse(group_rules(result, baseline)["finite_max"])
                self.assertFalse(group_rules(baseline, result)["finite_max"])

    def test_floor_counts_use_raw_residuals_and_track_largest_one_sided_tail(self):
        positions = [{"kl_nats": i, "argmax": 1, "reference_argmax": 1,
                      "reference_residual": ref, "comparison_residual": comp}
                     for i, (ref, comp) in enumerate(((0, 0), (1e-7, 0), (1e-5, 0), (1e-6, 0),
                                                     (0, 1e-6), (0.5, 0.5)))]
        for tau, both, comparison_only, largest in (
            (1e-9, 1, 3, 1e-5), (1e-6, 2, 2, 1e-5), (1e-4, 5, 0, None),
        ):
            with self.subTest(tau=tau):
                result = summarize(positions, tau)
                self.assertEqual(result["both_floored"], both)
                self.assertEqual(result["comparison_only_floored"], comparison_only)
                self.assertEqual(result["largest_reference_residual_comparison_only"], largest)
                self.assertEqual(result["max_reference_residual"], 0.5)
                self.assertEqual(result["high_residual_positions"], 1)

    def test_reports_group_flip_even_if_whole_numerical_gate_still_fails(self):
        tables = [{"groups": {"short": {"pass": value}, "8k": {"pass": False}, "150k": {"pass": True}},
                   "pass": False} for value in (False, True, False)]
        self.assertEqual(flip_groups(tables), ["short"])


class ArmCandidateTests(unittest.TestCase):
    SNAPSHOT = {"arm": "prefill-chunk-1280", "field": "max_num_batched_tokens", "baseline": "1024",
                "candidate": "1280", "class": "output-identical", "arm_file_sha256": "a" * 64,
                "invocation": "abc", "process_argv": ["vllm"], "effective_config_sha256": "c" * 64,
                "kv_capacity": "266,485 tokens", "booted": True}

    def files(self, directory, snapshot, rows):
        paths = directory / "arm-snapshot.json", directory / "candidate.json"
        for path, value in zip(paths, (snapshot, rows)):
            gate.write(path, value)
        return paths

    def test_arm_rows_are_bound_to_their_snapshot_and_digests(self):
        rows = {"arm": "candidate", "status": "complete", "manifest_sha256": gate3.gate2.MANIFEST_SHA,
                "prompts": {"integer": []}}
        manifest = {"prompts": {"integer": {}}}
        with tempfile.TemporaryDirectory() as temporary:
            snapshot_path, rows_path = self.files(Path(temporary), self.SNAPSHOT, rows)
            candidate, arm, state = gate3.arm_rows(manifest, rows_path, snapshot_path)
            self.assertEqual(candidate, rows)
            self.assertEqual(state, self.SNAPSHOT)
            self.assertEqual((arm["name"], arm["field"], arm["candidate"]),
                             ("prefill-chunk-1280", "max_num_batched_tokens", "1280"))
            self.assertEqual(arm["candidate_rows_sha256"], gate.sha(rows_path))
            self.assertEqual(arm["snapshot_sha256"], gate.sha(snapshot_path))
            self.assertNotEqual(arm["candidate_rows_sha256"], gate3.gate2.CANDIDATE_SHA)

    def test_incomplete_rows_or_an_unbooted_arm_are_refused(self):
        rows = {"arm": "candidate", "status": "complete", "manifest_sha256": gate3.gate2.MANIFEST_SHA,
                "prompts": {"integer": []}}
        manifest = {"prompts": {"integer": {}}}
        bad_rows = (rows | {"status": "incomplete"}, rows | {"manifest_sha256": "other"},
                    rows | {"arm": "control"}, rows | {"prompts": {}})
        bad_snapshots = (self.SNAPSHOT | {"booted": False}, self.SNAPSHOT | {"field": ""},
                         {key: value for key, value in self.SNAPSHOT.items() if key != "arm_file_sha256"})
        with tempfile.TemporaryDirectory() as temporary:
            for snapshot, candidate in ([(self.SNAPSHOT, bad) for bad in bad_rows]
                                        + [(bad, rows) for bad in bad_snapshots]):
                snapshot_path, rows_path = self.files(Path(temporary), snapshot, candidate)
                with self.assertRaises(ValueError):
                    gate3.arm_rows(manifest, rows_path, snapshot_path)

    def test_arm_rows_need_the_snapshot_and_a_separate_directory(self):
        with tempfile.TemporaryDirectory() as temporary:
            directory = Path(temporary)
            source, previous, output = (directory / name for name in ("one", "two", "arm"))
            for path in (source, previous, output):
                path.mkdir()
            with self.assertRaisesRegex(ValueError, "together with the arm snapshot"):
                gate3.run(source, previous, output, arm_candidate=output / "candidate.json")
            with self.assertRaisesRegex(ValueError, "separate evidence directory"):
                gate3.run(source, previous, source / "gate3", output / "candidate.json", output / "s.json")

    def test_formula_and_bars_are_the_frozen_gate3_values(self):
        self.assertEqual((gate3.VERSION, gate3.TAU, gate3.TAUS, gate3.MAX_RECORDED_MASS),
                         ("gate/3", 1e-6, (1e-9, 1e-6, 1e-4), 1 + 1e-5))
        self.assertEqual((gate3.gate2.MIN_TOP1, gate3.gate2.MARGIN, gate3.gate2.CEILING), (0.90, 0.02, 0.10))
        self.assertEqual(gate3.gate2.REFERENCE_SHA[:8], "1481a82d")
        self.assertEqual(gate3.CONTROL_ROWS_SHA[:8], "1db75ce8")


class CodingRequestTests(unittest.TestCase):
    def test_first_slot_uses_valid_cache_salt_and_cannot_repeat(self):
        with tempfile.TemporaryDirectory() as temporary:
            directory = Path(temporary)
            (directory / "window-entry.json").touch()
            request = Mock()
            request.complete.return_value = {"token_ids": [gate.EOS], "finish_reason": "stop"}
            manifest = {"coding": {"intervals": {"ids": [200001]}}}
            outcome = {"tokens": [gate.EOS], "passed": True, "exit_status": 0}
            with (
                patch.object(gate, "VLLM", return_value=request) as client,
                patch.object(gate, "load_tokenizer"),
                patch.object(gate3_coding, "idle_stack"),
                patch.object(gate3_coding, "coding_result", return_value=outcome),
            ):
                gate3_coding.collect(directory, directory, manifest, "intervals")
                salt, = client.call_args.args
                self.assertLessEqual(len(salt), 128)
                self.assertFalse(set("@/\\\0").intersection(salt))
                with self.assertRaises(FileExistsError):
                    gate3_coding.collect(directory, directory, manifest, "intervals")
                request.complete.assert_called_once_with([200001], 8192)
