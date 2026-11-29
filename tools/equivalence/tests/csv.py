def check(parse_row):
    assert parse_row("") == [""]
    assert parse_row(",cat,,") == ["", "cat", "", ""]
    assert parse_row('"north,east",owl') == ["north,east", "owl"]
    assert parse_row('"a""b",""') == ['a"b', ""]
    for invalid in ('"open', 'a"b', '"ok"x'):
        try:
            parse_row(invalid)
        except ValueError:
            continue
        raise AssertionError(f"accepted {invalid!r}")
