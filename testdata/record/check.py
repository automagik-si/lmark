#!/usr/bin/env python3
"""Verify independently tallied control bytes and exercise isolated tamper copies."""

import gzip
import hashlib
import json
import os
import shutil
import subprocess
import sys
from pathlib import Path

from mock import CANARIES, ERROR, FRAME, POST, PREFIX, QUERY, STREAM, request_body


def load(path):
    return json.loads(path.read_bytes())


def ledger(seal):
    return [json.loads(x) for x in (seal / "artifacts/record/chain.jsonl").read_bytes().splitlines()]


def check_controls(base, zero, multi):
    v = base / "verifier/record-v1"
    for run, expected_answers in ((zero, 0), (multi, 2)):
        seal = v / run / "sealed"
        logs = ledger(seal)
        control = "zero" if run == zero else "multi"
        verify = load(base / f"{control}-verify-1.json")
        assert set(verify) == {"run", "revision", "sandbox", "reasons", "seal_sha256"}
        assert verify["run"] == run and verify["reasons"] == [] and verify["sandbox"] == "jailed, unofficial"
        raw_seal = (seal / "seal.json").read_bytes()
        assert verify["seal_sha256"] == "sha256:" + hashlib.sha256(raw_seal).hexdigest()
        measurements = load(seal / "measurements.json")
        terminals = [e["payload"] for e in logs if e["kind"] == "request_terminal"]
        model_attempts = [q for q in terminals if q["method"] == "POST"]
        expected = [
            {"model": "mock-returned-alias", "requests": expected_answers, "source": "relay response"}
        ] if expected_answers else []
        assert measurements["served_by"] == expected
        assert len(model_attempts) == (3 if expected_answers else 0)
        assert logs[-1]["payload"]["coverage"] == {
            "traffic_complete": True, "attribution_complete": True,
            "snapshots_complete": run == zero, "reasons": []
        }
        by_response = {}
        for q in model_attempts:
            req, res = [(seal / q[k]["path"]).read_bytes() for k in ("request", "response")]
            attempt = int(json.loads(req)["messages"][0]["content"].split()[-1])
            assert req == request_body(attempt)
            assert q["path"] == POST
            assert q["phase"] == "prepare"
            for k, expected_bytes in (("request", req), ("response", res)):
                assert q[k]["sha256"] == hashlib.sha256(expected_bytes).hexdigest()
                assert q[k]["bytes"] == len(expected_bytes)
            assert q["request_headers"] == {"content_type": "application/json"}
            if attempt == 1:
                assert q["status"] == 429 and res == ERROR
                assert "model" not in q and q["completion"] == "complete"
                assert q["response_headers"] == {"content_type": "application/json"}
            elif attempt == 2:
                assert q["status"] == 200 and gzip.decompress(res) == STREAM
                assert q["response_headers"] == {
                    "content_type": "text/event-stream", "content_encoding": "gzip"
                }
                assert q["completion"] == "complete" and q["usage"]["total_tokens"] == 5
            else:
                assert q["status"] == 200 and res == PREFIX and q["completion"] == "down-eof"
                assert q["response_headers"] == {"content_type": "text/event-stream"}
            if attempt in (2, 3):
                valid_frames = reassembled_frames(gzip.decompress(res) if attempt == 2 else res)
                ids = {item["model"] for item in valid_frames if "model" in item}
                assert ids == {"mock-returned-alias"}
                for model in ids:
                    by_response[model] = by_response.get(model, 0) + 1
        assert by_response == ({expected[0]["model"]: expected_answers} if expected else {})
        snapshots = {e["payload"]["slot"]: e["payload"] for e in logs if e["kind"] == "snapshot"}
        assert set(snapshots) == {"baseline", "final"}
        assert snapshots["final"]["archive"] is not None
        if run == zero:
            assert snapshots["baseline"]["archive"] is not None
        for shot in snapshots.values():
            if shot["archive"]:
                archive = seal / shot["archive"]["path"]
                assert hashlib.sha256(archive.read_bytes()).hexdigest() == shot["archive"]["sha256"]
                subprocess.run(["zstd", "-q", "-t", str(archive)], check=True)
        canaries = [value.encode() for value in (*CANARIES.values(), QUERY)]
        for root in (seal, base / "runs" / run):
            for path in root.rglob("*"):
                if path.is_file() and not path.is_symlink():
                    data = path.read_bytes()
                    assert all(value not in data for value in canaries), "dummy credential persisted"
        print(json.dumps({
            "run": run, "chain_entries": len(logs), "model_attempts": len(model_attempts),
            "served_by": by_response, "snapshots": {
                name: {k: shot.get(k) for k in ("copy_ns", "archive_ns", "miss")}
                for name, shot in snapshots.items()
            },
            "closed_requests": len(terminals), "t0_to_end_s": measurements["times"]["wall_s"],
        }))
    off = base / "runs/01-viewer/null/1"
    assert not (off / "artifacts/record").exists()
    first = load(off / "measurements.json")
    second = load(v / zero / "sealed/measurements.json")
    assert first["run"]["time_key"] != second["run"]["time_key"]
    assert first["run"]["system_key"] == second["run"]["system_key"]
    assert first["run"]["config_key"] == second["run"]["config_key"]
    print(json.dumps({"flag_off_t0_to_end_s": first["times"]["wall_s"]}))


def reassembled_frames(entity):
    events = []
    for frame in entity.split(b"\r\n\r\n")[:-1]:
        if frame.startswith(b"data: {"):
            events.append(json.loads(frame[6:]))
    return events


def rewrite(path, data):
    path.chmod(0o600)
    path.write_bytes(data)
    path.chmod(0o400)


def check_tamper(base, zero, multi, lmark):
    sealed = base / "verifier/record-v1"
    key = base / "verifier/record-key-v1/cosign.pub"
    for case, reason in {
        "body": "manifest_artifact_mismatch: artifacts/record/bodies/",
        "snapshot": "manifest_artifact_mismatch: artifacts/record/snapshots/",
        "delete-line": "chain_invalid: invalid chain link",
        "reorder-lines": "chain_invalid: invalid chain link",
        "truncate-tail": "chain_invalid: chain close missing",
        "swap-run": "wrong_run",
        "substitute-key": "untrusted_key_fingerprint",
        "alter-seal": "bad_signature",
        "body-symlink": "manifest_artifact_unavailable: artifacts/record/bodies/",
    }.items():
        verifier = base / "tamper" / case
        target = verifier / "record-v1" / multi / "sealed"
        trust = verifier / "record-key-v1"
        trust.mkdir(parents=True, mode=0o700)
        shutil.copytree(sealed / (zero if case == "swap-run" else multi) / "sealed", target)
        if case != "substitute-key":
            os.link(key, trust / "cosign.pub")
        else:
            private = trust / "fixture-key"
            subprocess.run(["openssl", "genpkey", "-algorithm", "EC", "-pkeyopt",
                            "ec_paramgen_curve:P-256", "-out", str(private)], check=True)
            subprocess.run(["openssl", "pkey", "-in", str(private), "-pubout",
                            "-out", str(trust / "cosign.pub")], check=True)
        chain = target / "artifacts/record/chain.jsonl"
        if case in ("body", "snapshot"):
            group = "bodies" if case == "body" else "snapshots"
            artifact = next((target / "artifacts/record" / group).iterdir())
            rewrite(artifact, artifact.read_bytes() + b"corruption")
        elif case == "body-symlink":
            folder = target / "artifacts/record/bodies"
            folder.chmod(0o700)
            artifact = next(folder.iterdir())
            artifact.rename(folder / ".moved-aside")
            artifact.symlink_to(".moved-aside")
            folder.chmod(0o500)
        elif case in ("delete-line", "reorder-lines", "truncate-tail"):
            lines = chain.read_bytes().splitlines(keepends=True)
            if case == "delete-line":
                del lines[2]
            elif case == "reorder-lines":
                lines[2], lines[3] = lines[3], lines[2]
            else:
                lines.pop()
            rewrite(chain, b"".join(lines))
        elif case == "alter-seal":
            seal = target / "seal.json"
            rewrite(seal, seal.read_bytes().replace(b"jailed, unofficial", b"jailed, forged"))
        result = subprocess.run(
            [lmark, "verify", "--verifier-root", str(verifier), multi],
            capture_output=True, check=False,
        )
        actual = json.loads(result.stdout)
        assert result.returncode == 1 and any(r.startswith(reason) for r in actual["reasons"]), case
        print(json.dumps({"tamper": case, "exit": result.returncode, "failing_check": reason}))


if __name__ == "__main__":
    directory, zero_run, multi_run, command = sys.argv[1:]
    check_controls(Path(directory), zero_run, multi_run)
    check_tamper(Path(directory), zero_run, multi_run, command)
