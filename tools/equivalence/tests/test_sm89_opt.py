#!/usr/bin/env python3
"""Offline unit tests for RFC-0061C lmark_sm89_opt overlay."""
from __future__ import annotations

from pathlib import Path
import sys
import types
import unittest

OVERLAY_DIR = Path(__file__).resolve().parent.parent / "overlay" / "sm89-opt"
sys.path.insert(0, str(OVERLAY_DIR))

import lmark_sm89_opt as sm89


class _FakePlatform:
    def __init__(self, cap: int):
        self.cap = cap

    def is_device_capability_family(self, family: int) -> bool:
        return self.cap == family

    def has_device_capability(self, cap: int) -> bool:
        return self.cap >= cap


class SM89OptTests(unittest.TestCase):
    def test_no_tma_guard_raises_threshold_on_sm89_only(self):
        linear_mod = types.SimpleNamespace(TMA_MIN_TOKENS=2048)
        changed_89 = sm89.apply_no_tma_below_sm90(linear_mod, _FakePlatform(89))
        self.assertTrue(changed_89)
        self.assertGreater(linear_mod.TMA_MIN_TOKENS, 1000000)

        linear_mod_90 = types.SimpleNamespace(TMA_MIN_TOKENS=2048)
        changed_90 = sm89.apply_no_tma_below_sm90(linear_mod_90, _FakePlatform(90))
        self.assertFalse(changed_90)
        self.assertEqual(linear_mod_90.TMA_MIN_TOKENS, 2048)

    def test_sm89_predicate_accepts_89_and_120_rejects_80_90_100(self):
        self.assertTrue(sm89._sm89_or_sm120(_FakePlatform(89)))
        self.assertTrue(sm89._sm89_or_sm120(_FakePlatform(120)))
        self.assertFalse(sm89._sm89_or_sm120(_FakePlatform(80)))
        self.assertFalse(sm89._sm89_or_sm120(_FakePlatform(90)))
        self.assertFalse(sm89._sm89_or_sm120(_FakePlatform(100)))


if __name__ == "__main__":
    unittest.main()
