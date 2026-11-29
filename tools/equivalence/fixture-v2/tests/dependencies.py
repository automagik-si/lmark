def check(sort_dependencies):
    assert sort_dependencies({}) == []
    assert sort_dependencies({"d": ["b", "c"], "c": ["a"], "a": [], "b": ["a"]}) == ["a", "b", "c", "d"]
    assert sort_dependencies({"z": [], "y": [], "a": ["y"]}) == ["y", "a", "z"]
    for cycle in ({"a": ["b"], "b": ["a"]}, {"i": ["i"]}):
        try:
            sort_dependencies(cycle)
        except ValueError:
            continue
        raise AssertionError(f"accepted cycle {cycle!r}")
