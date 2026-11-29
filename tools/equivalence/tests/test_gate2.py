import math
import unittest

from gate2 import coarse_kl, group_rules, summary, verdict


def logs(*probabilities):
    return [math.log(p) if p else -math.inf for p in probabilities]


class DivergenceTests(unittest.TestCase):
    def test_identical_with_zero_bins(self):
        distribution = logs(0.5, 0.25, 0.125, 0, 0)
        self.assertEqual(coarse_kl(distribution, distribution), 0)

    def test_residual_mass(self):
        self.assertAlmostEqual(coarse_kl(logs(0.75, 0, 0, 0, 0), logs(0.5, 0, 0, 0, 0)),
                               0.75 * math.log(1.5) + 0.25 * math.log(0.5))
        self.assertAlmostEqual(coarse_kl(logs(0.5, 0, 0, 0, 0), logs(0.5, 0.25, 0, 0, 0)),
                               0.5 * math.log(2))

    def test_zero_comparison_mass_in_either_bin(self):
        ref = logs(0.5, 0, 0, 0, 0)
        for comp in (logs(0, 0.25, 0, 0, 0), logs(1, 0, 0, 0, 0)):
            self.assertEqual(coarse_kl(ref, comp), math.inf)

    def test_never_negative_with_roundoff_and_clamped_tail(self):
        ref = logs(0.5, 0.5)
        comp = [ref[0], math.nextafter(ref[1], math.inf)]
        self.assertEqual(coarse_kl(ref + logs(0, 0, 0), comp + logs(0, 0, 0)), 0)

    def test_positive_mass_does_not_underflow_to_zero(self):
        self.assertTrue(math.isfinite(coarse_kl(logs(0.5, 0, 0, 0, 0),
                                                [-1000, *logs(0, 0, 0, 0)])))

    def test_nearest_rank_and_largest_positions(self):
        positions = [{"kl_nats": i, "argmax": i, "reference_argmax": i, "position": i + 1}
                     for i in range(20)]
        stats = summary(positions)
        self.assertEqual(stats["p95_kl_nats"], 18)
        self.assertEqual(stats["max_kl_nats"], 19)
        self.assertEqual([row["position"] for row in stats["largest_positions"]], [20, 19, 18, 17, 16])


class PassTests(unittest.TestCase):
    candidate = {"top1_agreement": 0.90, "mean_kl_nats": 0.10, "max_kl_nats": 1}
    control = {"mean_kl_nats": 0.08, "max_kl_nats": 1}

    def test_inclusive_bounds(self):
        self.assertTrue(all(group_rules(self.candidate, self.control).values()))

    def test_each_group_rule_is_binding(self):
        for rule, candidate, control in (
            ("top1", {"top1_agreement": 0.8999}, {}),
            ("relative", {}, {"mean_kl_nats": 0.0799}),
            ("absolute", {"mean_kl_nats": 0.1001}, {"mean_kl_nats": 0.081}),
            ("finite_max", {"max_kl_nats": math.inf}, {}),
            ("finite_max", {}, {"max_kl_nats": math.inf}),
        ):
            with self.subTest(rule=rule):
                rules = group_rules(self.candidate | candidate, self.control | control)
                self.assertEqual([name for name, passed in rules.items() if not passed], [rule])

    def test_overall_verdict_requires_every_group_and_both_coding_arms(self):
        self.assertEqual(verdict(True, 5, 5), "pass")
        self.assertEqual(verdict(False, 5, 5), "differs")
        self.assertEqual(verdict(True, 5, 4), "differs")
        self.assertEqual(verdict(False, 4, None), "inconclusive")
        self.assertEqual(verdict(True, 5, None), "inconclusive")
