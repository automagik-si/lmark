def check(merge_intervals):
    assert merge_intervals([]) == []
    assert merge_intervals([(9, 10), (3, 5), (1, 4), (14, 16)]) == [(1, 5), (9, 10), (14, 16)]
    assert merge_intervals([(3, 5), (1, 3), (8, 9)]) == [(1, 3), (3, 5), (8, 9)]
    assert merge_intervals([(1, 8), (1, 2), (3, 4)]) == [(1, 8)]
