def check(parse_cents):
    assert parse_cents("0") == 0
    assert parse_cents("-0.05") == -5
    assert parse_cents("+12.3") == 1230
    assert parse_cents("57.09") == 5709
    for invalid in ("1.234", " 3.12", "1.", "٠", "3e1"):
        try:
            parse_cents(invalid)
        except ValueError:
            continue
        raise AssertionError(f"accepted {invalid!r}")
