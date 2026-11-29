import math
import unittest

from confidence import paired_adverse_upper, rate_interval, upper_bound


class IntervalTests(unittest.TestCase):
    def test_zero_events_retains_nonzero_uncertainty(self):
        low, high = rate_interval(0, 40)
        self.assertEqual(low, 0.0)
        self.assertAlmostEqual(high, 1 - 0.025 ** (1 / 40))
        self.assertAlmostEqual(paired_adverse_upper(0, 0, 40), 1 - 0.0125 ** (1 / 40))

    def test_inverts_kl_at_an_interior_count(self):
        observed = 3 / 40
        upper = upper_bound(3, 40, alpha=0.025)
        kl = observed * math.log(observed / upper)
        kl += (1 - observed) * math.log((1 - observed) / (1 - upper))
        self.assertAlmostEqual(40 * kl, -math.log(0.025))
        self.assertEqual(rate_interval(40, 40)[1], 1.0)

    def test_paired_discordance_is_directional(self):
        self.assertLess(paired_adverse_upper(0, 3, 40), paired_adverse_upper(0, 0, 40))
        self.assertLess(paired_adverse_upper(0, 0, 40), paired_adverse_upper(1, 0, 40))
        with self.assertRaises(ValueError):
            paired_adverse_upper(30, 20, 40)

    def test_relative_margin_at_frozen_sample_size(self):
        self.assertLessEqual(paired_adverse_upper(1, 0, 40), 0.175)
        self.assertGreater(paired_adverse_upper(2, 0, 40), 0.175)
