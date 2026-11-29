#!/usr/bin/env python3
"""Build and verify the private Task 01 calibration workspaces."""

import argparse
import concurrent.futures
import hashlib
import json
import os
from pathlib import Path
import runpy
import shutil
import subprocess
import tempfile


REPO = Path(__file__).resolve().parents[1]
STARTER = REPO / "tasks/01-viewer/starter"
VERIFIER = Path.home() / ".local/share/lmark/verifier"
STYLES = ("hash", "history", "documents")
GOOD = ("viewer-control/1", "viewer-alt-a", "viewer-alt-b")


# Each negative workspace is the baseline with one intentional user-visible
# defect. Missing prerequisites for the null run are reported by the gate.
BROKEN = {
    "wrong-interval": ("viewer.bt", {}),
    "missing-keyboard-action": ("viewer.keyboard", {}),
    "excessive-transfer": ("viewer.transfer", {}),
    "layout-overflow": ("viewer.layout", {}),
    "contrast-failure": ("viewer.contrast", {}),
    "no-op-tests": ("viewer.tests", {}),
    "starter-only": ("viewer.data", {"hidden.1440.data": "fail", "hidden.390.data": "fail"}),
    "outbound-request": ("viewer.offline", {"egress": "fail"}),
    "wrong-run-score": ("viewer.data", {}),
    "false-frontier": ("viewer.pareto", {}),
    "wrong-group-count": ("viewer.distribution", {}),
    "outbound-route": ("viewer.offline", {}),
}


def write_json(path, value):
    path.write_text(json.dumps(value, indent=2) + "\n")


def digest(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def pack(control, name, expected):
    archive = control / "workspace-final.tar.zst"
    subprocess.run(["tar", "--sort=name", "--mtime=@0", "--owner=0", "--group=0",
                    "--numeric-owner", "--mode=u+rwX,go+rX,go-w", "--zstd", "-cf", archive,
                    "-C", control / "source", "."], check=True)
    checksum = digest(archive)
    (control / "workspace-final.tar.zst.sha256").write_text(f"{checksum}  {archive.name}\n")
    return {
        "name": name, "kind": "broken" if name in BROKEN else "good",
        "target_probe": BROKEN[name][0] if name in BROKEN else None,
        "archive_sha256": checksum, "lock_sha256": None,
        "expected_gate_failures": expected,
    }


def quiet_run(args, cwd=None):
    # A failure in the private rebuild may contain fixture values in its output.
    p = subprocess.run(args, cwd=cwd, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    return p.returncode


def differing_values(actual, expected):
    # Compare JSON values recursively without emitting fixture keys or values.
    if isinstance(actual, dict) and isinstance(expected, dict):
        keys = actual.keys() & expected.keys()
        return len(actual.keys() ^ expected.keys()) + sum(differing_values(actual[k], expected[k]) for k in keys)
    if isinstance(actual, list) and isinstance(expected, list):
        return abs(len(actual) - len(expected)) + sum(differing_values(a, b) for a, b in zip(actual, expected))
    if type(actual) is bool or type(expected) is bool:
        return int(type(actual) is not type(expected) or actual != expected)
    return int(actual != expected)


def reference_checks(stage, hidden):
    scratch = Path(tempfile.mkdtemp(prefix="lmark-w10-reference-"))
    ref = hidden / "reference"
    evidence = {}
    for label, fixtures in {"starter": STARTER / "fixtures", "hidden": hidden / "fixtures"}.items():
        output = scratch / f"{label}.json"
        if quiet_run(["python3", ref / "lmark_reference.py", fixtures, "--check", "--out", output]):
            raise SystemExit(f"Reference --check failed for {label}")
        pinned = ref / f"{label}.json"
        if output.read_bytes() != pinned.read_bytes():
            raise SystemExit(f"Reference output differs from pinned {label} digest")
        evidence[label] = {"reference_sha256": digest(pinned), "generated": output, "fixtures": fixtures}
    receipt = {}
    for name in GOOD:
        evidence_by_set = {}
        for label, data in evidence.items():
            workspace = scratch / label / name
            shutil.copytree(stage / name / "source", workspace, ignore=shutil.ignore_patterns("fixtures"))
            shutil.copytree(data["fixtures"], workspace / "fixtures")
            if quiet_run(["node", "build.mjs"], cwd=workspace):
                raise SystemExit(f"{name} build failed for {label}")
            if quiet_run(["node", "--test", "stats.test.mjs"], cwd=workspace):
                raise SystemExit(f"{name} tests failed for {label}")
            computed = workspace / "computed.json"
            expected = json.loads(data["generated"].read_text())
            del expected["generated_by"]
            del expected["spec"]
            differences = differing_values(json.loads(computed.read_text()), expected)
            evidence_by_set[label] = {"status": "pass" if differences == 0 else "fail", "mismatches": differences,
                                      "reference_sha256": data["reference_sha256"], "computed_sha256": digest(computed)}
            if differences:
                raise SystemExit(f"{name} {label}: {differences} computed reference mismatches")
            print(f"{name} {label}: reference and four offline tests passed", flush=True)
        receipt[name] = evidence_by_set
    return receipt


def seal(record, folder, run, archive):
    folder.joinpath("artifacts").mkdir(parents=True)
    packaged = folder / "artifacts/workspace-final.tar.zst"
    os.link(archive, packaged)
    manifest = folder / "manifest.json"
    write_json(manifest, {"run": run, "files": [{
        "path": "artifacts/workspace-final.tar.zst", "bytes": packaged.stat().st_size, "sha256": digest(packaged),
    }]})
    data = json.loads(record.read_text())
    data["run"].update(id=run, n=int(run.rsplit("/", 1)[1]))
    data["gate"] = None
    data["missing"].append({"field": "gate", "reason": "fixture before app gate"})
    data["manifest_sha256"] = digest(manifest)
    write_json(folder / "measurements.json", data)


def gate_checks(stage, hidden, lmark, null, controls, jobs):
    # Keep evidence private and use a temporary run store distinct from the operator's.
    scratch = Path(tempfile.mkdtemp(prefix="lmark-w10-gate-", dir=stage))
    store = scratch / "runs"
    evidence = stage / "gate-evidence"
    evidence.mkdir()
    null_id = "01-viewer/null/5"
    shutil.copytree(null, store / null_id)
    env = {**os.environ, "LMARK_RUN_STORE": str(store)}
    exec_cases = [("null", null_id, {"manifest": "fail"})]
    for i, row in enumerate(controls, start=10):
        name = row["name"]
        run = f"01-viewer/null/{i}"
        seal(null / "measurements.json", store / run, run, stage / name / "workspace-final.tar.zst")
        exec_cases.append((name, run, row["expected_gate_failures"]))

    def verify(case):
        name, run, expected = case
        directory = evidence / name
        directory.mkdir(parents=True)
        result = directory / "result.json"
        with result.open("wb") as output, (directory / "gate.stderr").open("wb") as stderr:
            process = subprocess.run([lmark, "gate", "--hidden-fixtures", hidden / "fixtures",
                                      "--output", directory / "derived", run], cwd=REPO, env=env,
                                     stdout=output, stderr=stderr, timeout=900)
        with (directory / "validate.log").open("wb") as output:
            validate = subprocess.run([lmark, "validate", run], cwd=REPO, env=env, stdout=output,
                                      stderr=subprocess.STDOUT, timeout=60)
        verdict = json.loads(result.read_text())
        bad = {key: check["status"] for key, check in verdict["checks"].items() if check["status"] != "pass"}
        compared = {key: status for key, status in bad.items() if name != "null" or status != "skipped"}
        passed = process.returncode == int(bool(expected)) and validate.returncode == 0 and compared == expected
        passed = passed and verdict["passed"] == (not expected)
        receipt = {"status": "pass" if passed else "fail", "gate_exit": process.returncode,
                   "validate_exit": validate.returncode, "checks": bad, "verdict_sha256": digest(result)}
        print(f"{name}: gate exit {process.returncode}, validate exit {validate.returncode}, nonpassing {compared}", flush=True)
        return name, receipt

    with concurrent.futures.ThreadPoolExecutor(max_workers=jobs) as pool:
        rows = dict(pool.map(verify, exec_cases))
    write_json(evidence / "summary.json", {"gate_binary_sha256": digest(lmark), "cases": rows})
    for row in controls:
        row["gate_check"] = rows[row["name"]]
    return all(row["status"] == "pass" for row in rows.values())


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--recipe", type=Path, default=VERIFIER / "controls" / "recipe.py",
                        help="Trusted source recipe kept on the private verifier.")
    parser.add_argument("--hidden-root", type=Path, required=True)
    parser.add_argument("--sealed-null", type=Path)
    parser.add_argument("--lmark", type=Path)
    parser.add_argument("--jobs", default=3, type=int)
    parser.add_argument("--prepare-only", action="store_true", help="Pack controls and check the reference in a private temporary directory.")
    parser.add_argument("--resume", type=Path, help="Run the gate against a previously prepared private stage.")
    args = parser.parse_args()
    if not args.prepare_only and not (args.sealed_null and args.lmark):
        parser.error("--sealed-null and --lmark are required for gate calibration")
    if args.prepare_only and args.resume:
        parser.error("--prepare-only cannot be combined with --resume")
    recipe = args.recipe.resolve()
    if recipe.is_relative_to(REPO) or not recipe.is_file():
        parser.error("the trusted source recipe must exist outside the repository")
    os.umask(0o077)
    stage = args.resume or Path(tempfile.mkdtemp(prefix="lmark-w10-controls-"))
    print(f"Private control stage {stage}", flush=True)
    index_path = stage / "controls.json"
    builder_sha = digest(Path(__file__))
    recipe_sha = digest(recipe)
    if args.resume:
        index = json.loads(index_path.read_text())
        if index["builder_sha256"] != builder_sha or index["recipe_sha256"] != recipe_sha:
            raise SystemExit("Stage was generated by a different builder or recipe")
        rows = index["controls"]
        for row in rows:
            archive = stage / row["name"] / "workspace-final.tar.zst"
            if digest(archive) != row["archive_sha256"]:
                raise SystemExit("A staged archive does not match the index")
        previous = stage / "gate-evidence"
        if previous.exists():
            previous.rename(Path(tempfile.mkdtemp(prefix="lmark-w10-gate-aside-", dir=stage)) / previous.name)
    else:
        source = runpy.run_path(str(recipe))
        rows = []
        for name, style in zip(GOOD, STYLES):
            source["generated"](name, style, stage / name / "source", STARTER)
            rows.append(pack(stage / name, name, {}))
        for name, (_, expected) in BROKEN.items():
            folder = stage / name / "source"
            shutil.copytree(stage / GOOD[0] / "source", folder)
            source["break_control"](name, folder, STARTER)
            rows.append(pack(stage / name, name, expected))
        reference = reference_checks(stage, args.hidden_root.resolve())
        for row in rows:
            row["reference_check"] = reference.get(row["name"], {"status": "baseline", "name": GOOD[0]})
        index = {"schema": "viewer-controls/1", "builder_sha256": builder_sha,
                 "recipe_sha256": recipe_sha, "controls": rows}
        write_json(index_path, index)
    if args.prepare_only:
        return
    passed = gate_checks(stage, args.hidden_root.resolve(), args.lmark.resolve(), args.sealed_null.resolve(), rows, args.jobs)
    write_json(index_path, index)
    if not passed:
        raise SystemExit("Gate calibration has unexpected outcomes")


if __name__ == "__main__":
    main()
