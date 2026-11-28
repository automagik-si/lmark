"""`lmark validate <run-dir>` (RFC-0002 section 8). Exit 0 only when all six checks pass.

1. measurements.json validates against schemas/measurements-1.schema.json;
2. every manifest entry exists with a matching sha256 (and byte count), and manifest_sha256 matches manifest.json;
3. system_key, config_key and time_key recompute to the stored values;
4. every null has a missing entry (the entry names the null's dotted path or one of its parents);
5. bubblewrap records carry official: false and the label "jailed, unofficial";
6. a run with official: true has prompt.match true and environment.isolation "sandbox".
"""
import hashlib
import json
from pathlib import Path

from .keys import compute_keys

SCHEMA = Path(__file__).resolve().parents[2] / "schemas" / "measurements-1.schema.json"
JAIL_LABEL = "jailed, unofficial"


def sha256_file(path):
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for chunk in iter(lambda: f.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def null_paths(v, path=""):
    if v is None:
        yield path
    elif isinstance(v, dict):
        for k, x in v.items():
            yield from null_paths(x, f"{path}.{k}" if path else k)
    elif isinstance(v, list):
        for i, x in enumerate(v):
            yield from null_paths(x, f"{path}.{i}" if path else str(i))


def covered(path, fields):
    while path:
        if path in fields:
            return True
        path = path.rpartition(".")[0]
    return False


def schema_errors(record, schema_path=SCHEMA):
    try:
        import jsonschema
    except ImportError:
        return ["jsonschema is not installed: install python3-jsonschema (4.19 or later) to run check 1"]
    schema = json.loads(Path(schema_path).read_text())
    v = jsonschema.Draft202012Validator(schema, format_checker=jsonschema.Draft202012Validator.FORMAT_CHECKER)
    errs = sorted(v.iter_errors(record), key=lambda e: list(e.absolute_path))
    return [f"{'.'.join(str(p) for p in e.absolute_path) or '<root>'}: {e.message[:300]}" for e in errs[:50]]


def validate(run_dir, schema_path=SCHEMA):
    """[(check number, name, ok, [problems])] for one run directory."""
    d = Path(run_dir)
    results = []
    try:
        rec = json.loads((d / "measurements.json").read_text())
    except (OSError, json.JSONDecodeError) as e:
        return [(1, "schema", False, [f"measurements.json unreadable: {e}"])]

    errs = schema_errors(rec, schema_path)
    results.append((1, "schema", not errs, errs))

    probs = []
    mpath = d / "manifest.json"
    try:
        manifest = json.loads(mpath.read_text())
        if rec.get("manifest_sha256") != sha256_file(mpath):
            probs.append("manifest_sha256 does not match manifest.json")
        if manifest.get("run") != (rec.get("run") or {}).get("id"):
            probs.append("manifest.run differs from run.id")
        for f in manifest.get("files", []):
            p = d / f["path"]
            if not p.is_file():
                probs.append(f"missing artifact {f['path']}")
                continue
            if sha256_file(p) != f.get("sha256"):
                probs.append(f"sha256 mismatch {f['path']}")
            if f.get("bytes") is not None and p.stat().st_size != f["bytes"]:
                probs.append(f"byte count mismatch {f['path']}")
    except (OSError, json.JSONDecodeError) as e:
        probs.append(f"manifest.json unreadable: {e}")
    results.append((2, "manifest", not probs, probs))

    probs = []
    try:
        sk, ck, tk = compute_keys(rec)
        run = rec.get("run") or {}
        for name, want in (("system_key", sk), ("config_key", ck), ("time_key", tk)):
            if run.get(name) != want:
                probs.append(f"{name} stored {run.get(name)} recomputes to {want}")
    except Exception as e:  # a malformed record must fail the check, not crash the validator
        probs.append(f"keys could not be computed: {e!r}")
    results.append((3, "keys", not probs, probs))

    fields = {m.get("field") for m in rec.get("missing") or [] if isinstance(m, dict)}
    probs = [f"null without a missing entry: {p}" for p in null_paths(rec) if not covered(p, fields)]
    results.append((4, "null rule", not probs, probs[:50]))

    env = rec.get("environment") or {}
    probs = []
    if env.get("isolation") == "bubblewrap":
        if env.get("official") is not False or (rec.get("run") or {}).get("official") is not False:
            probs.append("a bubblewrap record must carry official: false (run and environment)")
        if env.get("label") != JAIL_LABEL:
            probs.append(f"a bubblewrap record must carry the label {JAIL_LABEL!r}")
    results.append((5, "first-light label", not probs, probs))

    probs = []
    if (rec.get("run") or {}).get("official") is True or env.get("official") is True:
        if (rec.get("prompt") or {}).get("match") is not True:
            probs.append("official run without prompt.match true")
        if env.get("isolation") != "sandbox":
            probs.append("official run outside the disposable container sandbox")
    results.append((6, "official rule", not probs, probs))
    return results


def report(results):
    lines = []
    for n, name, ok, probs in results:
        lines.append(f"check {n} {name}: {'ok' if ok else 'FAIL'}")
        lines.extend(f"  - {p}" for p in probs)
    return "\n".join(lines)
