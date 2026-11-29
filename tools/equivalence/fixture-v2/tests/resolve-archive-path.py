def check(resolve_archive_path):
    assert resolve_archive_path("") == []
    assert resolve_archive_path("/./") == []
    assert resolve_archive_path("/maps//old/./../star/") == ["maps", "star"]
    assert resolve_archive_path("a/b/../../C") == ["C"]
    assert resolve_archive_path(".../Moon Set/.key") == ["...", "Moon Set", ".key"]
    for invalid in ("..", "/../maps", "maps/../../home", "x/../.."):
        try:
            resolve_archive_path(invalid)
        except ValueError:
            continue
        raise AssertionError(f"accepted {invalid!r}")
