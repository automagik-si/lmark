def check(first_fit_crates):
    assert first_fit_crates([], 6) == []
    assert first_fit_crates([4, 4, 2, 2, 2], 6) == [0, 1, 0, 1, 2]
    assert first_fit_crates([3, 4, 2], 6) == [0, 1, 0]
    assert first_fit_crates([5, 5, 1], 5) == [0, 1, 2]
    weights = [2, 1, 2]
    assert first_fit_crates(weights, 3) == [0, 0, 1]
    assert weights == [2, 1, 2]
    for weights, capacity in (([], 0), ([0], 5), ([2, -1], 5), ([6], 5)):
        try:
            first_fit_crates(weights, capacity)
        except ValueError:
            continue
        raise AssertionError(f"accepted {weights!r} with capacity {capacity}")
