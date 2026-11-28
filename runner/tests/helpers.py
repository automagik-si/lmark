"""Test helpers: a minimal schema-valid record built from the schema itself, and a run dir around it."""
import copy
import hashlib
import json
import sys
from pathlib import Path

RUNNER = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(RUNNER))

from lmark_core import keys, validate  # noqa: E402

SCHEMA = json.loads(validate.SCHEMA.read_text())
KEY = "sha256:" + "0" * 64


def _types(node):
    t = node.get("type")
    return t if isinstance(t, list) else [t]


def skeleton(node, path=""):
    """Smallest instance: null where the schema allows it, else the minimal non-null value."""
    if "const" in node:
        return node["const"]
    if "enum" in node:
        return None if None in node["enum"] else node["enum"][0]
    types = _types(node)
    if "null" in types:
        return None
    if "object" in types:
        return {k: skeleton(v, f"{path}.{k}" if path else k) for k, v in (node.get("properties") or {}).items()}
    if "array" in types:
        return []
    if "boolean" in types:
        return False
    if "integer" in types:
        return max(1, node.get("minimum", 1))
    if "number" in types:
        return 0.0
    if "string" in types:
        pat = node.get("pattern", "")
        if pat.startswith("^sha256:"):
            return KEY
        if pat.startswith("^lmark/"):
            return "lmark/0.1"
        if pat.startswith("^[a-z]+-[0-9]{2}$"):
            return "build-01"
        if pat.startswith("^[^/]+/[^/]+/"):
            return "00-smoke/null/1"
        if pat.startswith("^[0-9a-f]{64}$"):
            return "0" * 64
        return "x"
    return None


def base_record():
    rec = skeleton(SCHEMA)
    rec["versions"]["task_version"] = "sha256:" + "1" * 64
    rec["environment"]["isolation"] = "bubblewrap"
    rec["environment"]["official"] = False
    rec["environment"]["label"] = validate.JAIL_LABEL
    rec["run"]["official"] = False
    rec["missing"] = []
    return rec


def finish(rec):
    """Fill missing for every null, compute the keys."""
    rec = copy.deepcopy(rec)
    have = {m["field"] for m in rec["missing"]}
    for p in validate.null_paths({k: v for k, v in rec.items() if k != "missing"}):
        if not validate.covered(p, have):
            rec["missing"].append({"field": p, "reason": "test"})
    sk, ck, tk = keys.compute_keys(rec)
    rec["run"].update(system_key=sk, config_key=ck, time_key=tk)
    return rec


def write_run(d, rec, artifacts=None):
    d = Path(d)
    (d / "artifacts").mkdir(parents=True, exist_ok=True)
    files = []
    for rel, data in (artifacts or {"artifacts/a.txt": b"hello"}).items():
        p = d / rel
        p.parent.mkdir(parents=True, exist_ok=True)
        p.write_bytes(data)
        files.append({"path": rel, "sha256": hashlib.sha256(data).hexdigest(), "bytes": len(data), "kind": "artifact"})
    mbytes = json.dumps({"run": rec["run"]["id"], "files": files}).encode()
    (d / "manifest.json").write_bytes(mbytes)
    rec = copy.deepcopy(rec)
    rec["manifest_sha256"] = hashlib.sha256(mbytes).hexdigest()
    (d / "measurements.json").write_text(json.dumps(rec))
    return d
