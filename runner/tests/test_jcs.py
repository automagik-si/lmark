"""RFC 8785 (JCS) canonicalization: the RFC's own examples and its Appendix B number vectors."""
import struct
import sys
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))

from lmark_core.jcs import JCSError, canonicalize, sha256_hex, sha256_key  # noqa: E402


def f64(hexbits):
    return struct.unpack(">d", bytes.fromhex(hexbits))[0]


# RFC 8785 Appendix B: IEEE 754 bit pattern -> canonical number text.
APPENDIX_B = [
    ("0000000000000000", "0"),
    ("8000000000000000", "0"),
    ("0000000000000001", "5e-324"),
    ("8000000000000001", "-5e-324"),
    ("7fefffffffffffff", "1.7976931348623157e+308"),
    ("ffefffffffffffff", "-1.7976931348623157e+308"),
    ("4340000000000000", "9007199254740992"),
    ("c340000000000000", "-9007199254740992"),
    ("4430000000000000", "295147905179352830000"),
    ("44b52d02c7e14af5", "9.999999999999997e+22"),
    ("44b52d02c7e14af6", "1e+23"),
    ("44b52d02c7e14af7", "1.0000000000000001e+23"),
    ("444b1ae4d6e2ef4e", "999999999999999700000"),
    ("444b1ae4d6e2ef4f", "999999999999999900000"),
    ("444b1ae4d6e2ef50", "1e+21"),
    ("3eb0c6f7a0b5ed8c", "9.999999999999997e-7"),
    ("3eb0c6f7a0b5ed8d", "0.000001"),
    ("41b3de4355555553", "333333333.3333332"),
    ("41b3de4355555554", "333333333.33333325"),
    ("41b3de4355555555", "333333333.3333333"),
    ("41b3de4355555556", "333333333.3333334"),
    ("41b3de4355555557", "333333333.33333343"),
    ("becbf647612f3696", "-0.0000033333333333333333"),
    ("43143ff3c1cb0959", "1424953923781206.2"),
]


class NumberTests(unittest.TestCase):
    def test_appendix_b(self):
        for bits, want in APPENDIX_B:
            with self.subTest(bits=bits):
                self.assertEqual(canonicalize(f64(bits)).decode(), want)

    def test_nan_and_infinity_are_errors(self):
        for bits in ("7fffffffffffffff", "7ff0000000000000", "fff0000000000000"):
            with self.subTest(bits=bits), self.assertRaises(JCSError):
                canonicalize(f64(bits))

    def test_integers(self):
        self.assertEqual(canonicalize(0), b"0")
        self.assertEqual(canonicalize(-17), b"-17")
        self.assertEqual(canonicalize(2 ** 53), b"9007199254740992")
        with self.assertRaises(JCSError):
            canonicalize(2 ** 53 + 1)  # not exactly representable as an IEEE 754 double

    def test_booleans_are_literals_not_numbers(self):
        self.assertEqual(canonicalize([True, False, None]), b"[true,false,null]")

    def test_small_and_large_ranges(self):
        self.assertEqual(canonicalize(1e21), b"1e+21")
        self.assertEqual(canonicalize(1e20), b"100000000000000000000")
        self.assertEqual(canonicalize(1e-6), b"0.000001")
        self.assertEqual(canonicalize(1e-7), b"1e-7")
        self.assertEqual(canonicalize(4.5), b"4.5")
        self.assertEqual(canonicalize(-0.0), b"0")


class RFCExamples(unittest.TestCase):
    # Characters are built with chr() so this file stays ASCII and no escape is lost on the way.
    EURO, ODIA, DALET, CTRL80, EMOJI = chr(0x20AC), chr(0xF6), chr(0xFB33), chr(0x80), chr(0x1F600)

    def test_section_3_2_2(self):
        bs, q = chr(92), chr(34)
        value = {
            "numbers": [333333333.33333329, 1E30, 4.50, 2e-3, 0.000000000000000000000000001],
            "string": self.EURO + "$" + chr(0x0F) + chr(0x0A) + "A'" + "B" + q + bs + bs + q + "/",
            "literals": [None, True, False],
        }
        want_string = (q + self.EURO + "$" + bs + "u000f" + bs + "n" + "A'B" + bs + q + bs + bs + bs + bs + bs + q
                       + "/" + q)
        want = ('{"literals":[null,true,false],"numbers":[333333333.3333333,1e+30,4.5,0.002,1e-27],"string":'
                + want_string + "}")
        self.assertEqual(canonicalize(value).decode("utf-8"), want)

    def test_section_3_2_3_sorting(self):
        value = {
            self.EURO: "Euro Sign",
            chr(0x0D): "Carriage Return",
            self.DALET: "Hebrew Letter Dalet With Dagesh",
            "1": "One",
            self.EMOJI: "Emoji: Grinning Face",
            self.CTRL80: "Control",
            self.ODIA: "Latin Small Letter O With Diaeresis",
        }
        out = canonicalize(value).decode("utf-8")
        order = ["Carriage Return", "One", "Control", "Latin Small Letter O With Diaeresis", "Euro Sign",
                 "Emoji: Grinning Face", "Hebrew Letter Dalet With Dagesh"]
        positions = [out.index(x) for x in order]
        self.assertEqual(positions, sorted(positions))
        # UTF-16 code unit order puts the surrogate pair (0xD83D) before U+FB33, unlike code point order.
        self.assertLess(out.index("Emoji"), out.index("Hebrew"))
        self.assertTrue(out.startswith('{"' + chr(92) + 'r":'))

    def test_escapes(self):
        bs = chr(92)
        text = chr(8) + chr(12) + chr(10) + chr(13) + chr(9) + chr(34) + bs + chr(1) + chr(0x1F) + "/" + chr(0x7F)
        want = (chr(34) + bs + "b" + bs + "f" + bs + "n" + bs + "r" + bs + "t" + bs + chr(34) + bs + bs + bs + "u0001"
                + bs + "u001f" + "/" + chr(0x7F) + chr(34))
        self.assertEqual(canonicalize(text).decode("utf-8"), want)
        self.assertEqual(canonicalize(chr(0xE9)), (chr(34) + chr(0xE9) + chr(34)).encode("utf-8"))

    def test_lone_surrogate_is_an_error(self):
        with self.assertRaises(JCSError):
            canonicalize(chr(0xD800))

    def test_no_whitespace_and_nesting(self):
        self.assertEqual(canonicalize({"b": [1, {"d": 2, "c": 3}], "a": {}}), b'{"a":{},"b":[1,{"c":3,"d":2}]}')

    def test_sha256_key(self):
        # sha256 of the canonical bytes {"a":1}
        self.assertEqual(sha256_hex({"a": 1}), "015abd7f5cc57a2dd94b7590f04ad8084273905ee33ec5cebeae62276a97f862")
        self.assertEqual(sha256_key({"a": 1}), "sha256:" + sha256_hex({"a": 1}))
        self.assertEqual(sha256_key({"b": 2, "a": 1}), sha256_key({"a": 1, "b": 2}))


if __name__ == "__main__":
    unittest.main()
