def check(splice_lines):
    assert splice_lines(["b"], 0, 0, ["a"]) == ["a", "b"]
    assert splice_lines(["a", "b", "c"], 1, 2, ["d"]) == ["a", "d"]
    assert splice_lines(["a", "b"], 0, 1, []) == ["b"]
    assert splice_lines([], 0, 0, ["x"]) == ["x"]
    for offset, count in ((-1, 0), (2, 0), (0, -1), (1, 1)):
        try:
            splice_lines(["a"], offset, count, [])
        except ValueError:
            continue
        raise AssertionError(f"accepted offset={offset}, count={count}")
