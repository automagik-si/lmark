"""Task manifest and environment lock (RFC-0004 sections 8-9): `lmark task-manifest --task <id>`.

task_version = "sha256:" + sha256(JCS({prompt_sha256, starter_tree_sha256, environment})). The hidden set hash is
recorded but not part of task_version. Tree hashes are the sha256 of the sorted "<sha256>  <path>\\n" lines of
every file (paths relative to the tree root, "/" separators, sorted by their UTF-8 bytes).
"""
import hashlib
import json
import os
import re
import subprocess
from pathlib import Path

from .jcs import sha256_key
from .keys import task_version

REPO = Path(__file__).resolve().parents[2]
MAIN_CHECKOUT = Path(os.environ.get("LMARK_MAIN_CHECKOUT", Path.home() / "workspace/repos/lmark"))
FIXTURE_BUDGET = 10_000_000


def sha256_file(p):
    h = hashlib.sha256()
    with open(p, "rb") as f:
        for b in iter(lambda: f.read(1 << 20), b""):
            h.update(b)
    return h.hexdigest()


def tree_listing(root):
    """[(relpath, sha256, bytes)] of every regular file and symlink under root, sorted by relpath bytes."""
    root = Path(root)
    out = []
    for dirpath, dirnames, filenames in os.walk(root):
        dirnames.sort()
        for name in filenames:
            p = Path(dirpath) / name
            rel = p.relative_to(root).as_posix()
            if p.is_symlink():
                target = os.readlink(p).encode()
                out.append((rel, hashlib.sha256(b"symlink:" + target).hexdigest(), len(target)))
            elif p.is_file():
                out.append((rel, sha256_file(p), p.stat().st_size))
    return sorted(out, key=lambda x: x[0].encode())


def tree_sha256(listing):
    return hashlib.sha256("".join(f"{s}  {r}\n" for r, s, _ in listing).encode()).hexdigest()


def _version(cmd, pattern):
    try:
        out = subprocess.run(cmd, capture_output=True, text=True, timeout=30).stdout
    except (OSError, subprocess.SubprocessError):
        return None, ""
    m = re.search(pattern, out)
    return (m.group(1) if m else None), out.strip()


def tilde(p):
    p = str(p)
    h = str(Path.home())
    return "~" + p[len(h):] if p.startswith(h + "/") else p


def environment_lock(toolchain):
    """The pinned runtime of the task environment, measured now."""
    lock = {"schema": "lmark-environment-lock/1", "isolation": "bubblewrap", "missing": []}
    node_bin = Path(toolchain["node_dir"]) / "bin/node"
    v, _ = _version([str(node_bin), "--version"], r"v(\d+\.\d+\.\d+)")
    lock["node"] = {"version": v, "path": tilde(toolchain["node_dir"]), "binary_sha256": sha256_file(node_bin)}
    chrom = None
    for d in toolchain.get("playwright", []):
        if Path(d).name.startswith("chromium-"):
            chrom = Path(d)
    if chrom and (chrom / "chrome-linux64/chrome").exists():
        exe = chrom / "chrome-linux64/chrome"
        v, raw = _version([str(exe), "--version"], r"(\d+\.\d+\.\d+\.\d+)")
        lock["chromium"] = {"version": v, "product": raw.rsplit(" ", 1)[0] if v else None,
                            "playwright_build": chrom.name, "path": tilde(chrom), "binary_sha256": sha256_file(exe)}
        hs = [Path(d) for d in toolchain.get("playwright", []) if "headless_shell" in Path(d).name]
        if hs:
            hexe = next(iter(sorted(hs[0].rglob("chrome-headless-shell"))), None)
            if hexe:
                hv, _ = _version([str(hexe), "--version"], r"(\d+\.\d+\.\d+\.\d+)")
                lock["chromium"]["headless_shell"] = {"version": hv, "path": tilde(hs[0]),
                                                      "binary_sha256": sha256_file(hexe)}
    else:
        lock["chromium"] = None
        lock["missing"].append({"field": "chromium", "reason": "no Playwright Chromium build found to pin"})
    py = os.path.realpath("/usr/bin/python3")
    v, _ = _version([py, "--version"], r"Python (\d+\.\d+\.\d+)")
    lock["python3"] = {"version": v, "path": py, "binary_sha256": sha256_file(py)}
    git = os.path.realpath("/usr/bin/git")
    v, _ = _version([git, "--version"], r"git version (\S+)")
    lock["git"] = {"version": v, "path": git, "binary_sha256": sha256_file(git)}
    v, _ = _version(["bwrap", "--version"], r"bubblewrap (\S+)")
    lock["jail"] = {"kind": "bubblewrap", "version": v}
    lock["runtime_digest"] = runtime_digest(lock)
    if not lock["missing"]:
        del lock["missing"]
    return lock


def runtime_digest(lock):
    def pick(x, keys=("version", "binary_sha256")):
        return None if x is None else {k: x.get(k) for k in keys}
    ch = lock.get("chromium")
    return sha256_key({
        "node": pick(lock.get("node")),
        "chromium": None if ch is None else {**pick(ch), "headless_shell": pick(ch.get("headless_shell"))},
        "python3": pick(lock.get("python3")), "git": pick(lock.get("git")),
        "jail": lock.get("jail"),
    })


def build(task, toolchain, hidden_dir=None):
    tdir = REPO / "tasks" / task
    prompt = tdir / "PROMPT.md"
    starter = tdir / "starter"
    listing = tree_listing(starter)
    lock = environment_lock(toolchain)
    hidden = Path(hidden_dir) if hidden_dir else MAIN_CHECKOUT / "tasks" / task / "hidden"
    hidden_sha, hidden_missing = None, None
    if hidden.is_dir():
        hidden_sha = tree_sha256(tree_listing(hidden))
    else:
        hidden_missing = f"no hidden set at {tilde(hidden)}"
    fixtures = [x for x in listing if x[0].startswith("fixtures/")]
    manifest = {
        "id": task,
        "prompt_path": f"tasks/{task}/PROMPT.md",
        "prompt_sha256": sha256_file(prompt),
        "prompt_bytes": prompt.stat().st_size,
        "starter_tree_sha256": tree_sha256(listing),
        "starter_files": len(listing),
        "starter_bytes": sum(b for _, _, b in listing),
        "fixtures_bytes": sum(b for _, _, b in fixtures),
        "fixtures_budget_bytes": FIXTURE_BUDGET,
        "environment": {"node": (lock.get("node") or {}).get("version"),
                        "chromium": (lock.get("chromium") or {}).get("version"),
                        "runtime_digest": lock["runtime_digest"]},
        "hidden_set_sha256": hidden_sha,
        "tree_hash_rule": "sha256 of the sorted '<sha256>  <path>\\n' lines of every file",
    }
    if hidden_missing:
        manifest["missing"] = [{"field": "hidden_set_sha256", "reason": hidden_missing}]
    manifest["task_version"] = task_version(manifest)
    return manifest, lock


def write(task, toolchain, hidden_dir=None):
    manifest, lock = build(task, toolchain, hidden_dir)
    tdir = REPO / "tasks" / task
    (tdir / "task.json").write_text(json.dumps(manifest, indent=1) + "\n")
    (tdir / "environment.lock.json").write_text(json.dumps(lock, indent=1) + "\n")
    return manifest, lock


def load(task):
    tdir = REPO / "tasks" / task
    return json.loads((tdir / "task.json").read_text()), json.loads((tdir / "environment.lock.json").read_text())
