"""RFC 8785 JSON Canonicalization Scheme (JCS) for the value types lmark records use.

Supported: dict (string keys), list/tuple, str, int, bool, None and finite float. Numbers are written the way
ECMAScript's Number.prototype.toString writes an IEEE 754 double (RFC 8785 section 3.2.2.3); object members are
sorted by the UTF-16 code units of their names (section 3.2.3); strings use the minimal JSON escapes (section
3.2.2.2). The output is UTF-8 bytes.
"""
import hashlib
import math

_MAX_SAFE = 2 ** 53


class JCSError(ValueError):
    pass


def _number(x):
    if isinstance(x, bool):
        raise JCSError("bool is not a number")
    if isinstance(x, int):
        if abs(x) > _MAX_SAFE:
            raise JCSError(f"integer {x} is outside the IEEE 754 exact range")
        x = float(x)
    if not math.isfinite(x):
        raise JCSError("NaN and Infinity are not JSON")
    if x == 0:
        return "0"
    sign = "-" if x < 0 else ""
    r = repr(abs(x))  # shortest round-trip digits
    if "e" in r:
        mant, exp = r.split("e")
        exp = int(exp)
    else:
        mant, exp = r, 0
    if "." in mant:
        ip, fp = mant.split(".")
    else:
        ip, fp = mant, ""
    if fp == "0":
        fp = ""
    digits = (ip + fp).lstrip("0")
    # value = 0.digits * 10^n, with n the position of the decimal point relative to the first significant digit
    lead_zeros = len(ip + fp) - len((ip + fp).lstrip("0"))
    n = len(ip) - lead_zeros + exp
    digits = digits.rstrip("0")
    k = len(digits)
    if k <= n <= 21:
        s = digits + "0" * (n - k)
    elif 0 < n <= 21:
        s = digits[:n] + "." + digits[n:]
    elif -6 < n <= 0:
        s = "0." + "0" * (-n) + digits
    else:
        e = n - 1
        es = ("+" if e >= 0 else "-") + str(abs(e))
        s = digits[0] + ("." + digits[1:] if k > 1 else "") + "e" + es
    return sign + s


_ESC = {'"': '\\"', "\\": "\\\\", "\b": "\\b", "\f": "\\f", "\n": "\\n", "\r": "\\r", "\t": "\\t"}


def _string(s):
    out = ['"']
    for ch in s:
        if ch in _ESC:
            out.append(_ESC[ch])
        elif ord(ch) < 0x20:
            out.append("\\u%04x" % ord(ch))
        elif 0xD800 <= ord(ch) <= 0xDFFF:
            raise JCSError("lone surrogate in string")
        else:
            out.append(ch)
    out.append('"')
    return "".join(out)


def _utf16_key(k):
    return k.encode("utf-16-be")


def _ser(v, out):
    if v is None:
        out.append("null")
    elif v is True:
        out.append("true")
    elif v is False:
        out.append("false")
    elif isinstance(v, (int, float)):
        out.append(_number(v))
    elif isinstance(v, str):
        out.append(_string(v))
    elif isinstance(v, (list, tuple)):
        out.append("[")
        for i, item in enumerate(v):
            if i:
                out.append(",")
            _ser(item, out)
        out.append("]")
    elif isinstance(v, dict):
        for k in v:
            if not isinstance(k, str):
                raise JCSError(f"object key {k!r} is not a string")
        out.append("{")
        for i, k in enumerate(sorted(v, key=_utf16_key)):
            if i:
                out.append(",")
            out.append(_string(k))
            out.append(":")
            _ser(v[k], out)
        out.append("}")
    else:
        raise JCSError(f"type {type(v).__name__} is not supported")


def canonicalize(value):
    """The RFC 8785 canonical form of value, as UTF-8 bytes."""
    out = []
    _ser(value, out)
    return "".join(out).encode("utf-8")


def sha256_hex(value):
    return hashlib.sha256(canonicalize(value)).hexdigest()


def sha256_key(value):
    return "sha256:" + sha256_hex(value)
