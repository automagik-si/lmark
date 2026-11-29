def check(advance_lanterns):
    assert advance_lanterns([]) == []
    assert advance_lanterns(["", ""]) == ["", ""]
    assert advance_lanterns(["#"]) == ["#"]
    assert advance_lanterns(["#.#"]) == ["###"]
    assert advance_lanterns(["#.#", "...", "#.#"]) == ["###", "#.#", "###"]
    assert advance_lanterns(["####"]) == ["#..#"]
    assert advance_lanterns(["###", "###", "###"]) == [".#.", "###", ".#."]
    rows = ["#.", ".#"]
    updated = advance_lanterns(rows)
    assert updated == ["##", "##"]
    assert updated is not rows and rows == ["#.", ".#"]
