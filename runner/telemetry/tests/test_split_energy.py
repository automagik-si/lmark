import unittest

import helpers  # noqa: F401
from telemetry import energy, split


class SplitTest(unittest.TestCase):
    def test_priority_and_sum(self):
        t0, t1 = 1000.0, 1010.0
        ivs = {"prefill": [(1000.0, 1001.0), (1004.0, 1004.5)],
               "decode": [(1001.0, 1003.0), (1004.5, 1006.0)],
               "tool": [(1002.5, 1004.2), (1006.0, 1008.0)]}  # tool overlaps decode and prefill: they win
        ticks, busy = split.classify(t0, t1, ivs)
        self.assertAlmostEqual(sum(ticks.values()), 10.0, places=9)
        self.assertAlmostEqual(ticks["decode"], 3.5, places=6)
        self.assertAlmostEqual(ticks["prefill"], 1.5, places=6)
        self.assertAlmostEqual(ticks["tool"], 3.0, places=6)
        self.assertAlmostEqual(ticks["idle"], 2.0, places=6)
        self.assertAlmostEqual(busy["tool"], 3.7, places=6)
        ex = split.exact(t0, t1, ivs)
        for k in ticks:
            self.assertAlmostEqual(ticks[k], ex[k], delta=0.1)

    def test_partial_last_tick_sums_exactly(self):
        t0, t1 = 0.0, 7.234
        ticks, _ = split.classify(t0, t1, {"decode": [(1.0, 2.0)]})
        self.assertAlmostEqual(sum(ticks.values()), 7.234, places=9)

    def test_overlapping_subagents_busy_is_union(self):
        ivs = {"decode": [(0.0, 5.0), (2.0, 7.0)], "prefill": [(0.0, 1.0)], "tool": []}
        ticks, busy = split.classify(0.0, 10.0, ivs)
        self.assertAlmostEqual(busy["decode"], 7.0, places=9)
        self.assertAlmostEqual(ticks["decode"], 7.0, places=6)
        self.assertAlmostEqual(ticks["prefill"], 0.0, places=6)

    def test_tick_error_bounded_by_half_tick_per_boundary(self):
        # Boundaries at odd hundredths: centre sampling misses by < 0.05 s per boundary.
        ivs = {"decode": [(0.03, 0.47), (1.21, 3.38)], "prefill": [(0.0, 0.03), (1.0, 1.21)],
               "tool": [(0.47, 1.0)]}
        ticks, _ = split.classify(0.0, 4.0, ivs)
        ex = split.exact(0.0, 4.0, ivs)
        boundaries = 7
        for k in ticks:
            self.assertLessEqual(abs(ticks[k] - ex[k]), 0.05 * boundaries + 1e-9, k)

    def test_requests_to_intervals(self):
        ivs = split.intervals_from_requests([{"start": 1.0, "first_token": 2.0, "end": 5.0},
                                             {"start": 6.0, "first_token": None, "end": 7.0},
                                             {"start": 8.0, "first_token": 8.5, "end": None}], t_end=10.0)
        self.assertEqual(ivs["prefill"], [(1.0, 2.0), (6.0, 7.0), (8.0, 8.5)])
        self.assertEqual(ivs["decode"], [(2.0, 5.0), (8.5, 10.0)])

    def test_empty_window(self):
        ticks, busy = split.classify(5.0, 5.0, {})
        self.assertEqual(sum(ticks.values()), 0.0)


class EnergyTest(unittest.TestCase):
    def test_constant_power(self):
        pts = [(t, 100.0) for t in range(0, 61)]
        j, info = energy.integrate(pts, 0.0, 60.0)
        self.assertAlmostEqual(j, 6000.0, places=6)

    def test_ramp_and_interpolated_edges(self):
        pts = [(float(t), float(t)) for t in range(0, 11)]  # W = t
        j, _ = energy.integrate(pts, 2.5, 7.5)  # integral of t dt from 2.5 to 7.5 = 25
        self.assertAlmostEqual(j, 25.0, places=6)

    def test_gap_is_null(self):
        pts = [(0.0, 50.0), (1.0, 50.0), (20.0, 50.0), (21.0, 50.0)]
        j, why = energy.integrate(pts, 0.0, 21.0)
        self.assertIsNone(j)
        self.assertIn("gap", why)

    def test_uncovered_edge_is_null(self):
        pts = [(10.0, 50.0), (11.0, 50.0)]
        j, why = energy.integrate(pts, 0.0, 11.0)
        self.assertIsNone(j)

    def test_missing_values_skipped(self):
        pts = [(0.0, 10.0), (1.0, None), (2.0, 10.0)]
        j, _ = energy.integrate(pts, 0.0, 2.0)
        self.assertAlmostEqual(j, 20.0)


if __name__ == "__main__":
    unittest.main()
