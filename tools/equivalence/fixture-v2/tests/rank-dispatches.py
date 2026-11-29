def check(rank_dispatches):
    assert rank_dispatches([]) == []
    assert rank_dispatches([("rain", -1), ("moss", 0)]) == [("moss", 0), ("rain", -1)]
    dispatches = [("wren", 7), ("moth", 3), ("wren", -7), ("owl", 2), ("owl", 1),
                  ("fox", -2), ("hare", -5)]
    before = dispatches[:]
    assert rank_dispatches(dispatches) == [
        ("moth", 3), ("owl", 3), ("wren", 0), ("fox", -2), ("hare", -5),
    ]
    assert dispatches == before
    assert rank_dispatches([("b", 2), ("A", 2), ("a", 2)]) == [("A", 2), ("a", 2), ("b", 2)]
