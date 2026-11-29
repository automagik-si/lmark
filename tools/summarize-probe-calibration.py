#!/usr/bin/env python3
"""Render counts and issued receipt digests from a finished private calibration."""
import argparse
from collections import Counter
import hashlib
import json
from pathlib import Path
import re

CONTROL = re.compile(r"^control (\S+) (sha256:[0-9a-f]{64})$")
RECEIPT = re.compile(r"^(viewer\.\S+) calibrated=(true|false) (sha256:[0-9a-f]{64})$")
OUTCOMES = ("pass", "fail", "unverified", "skipped")
PROBES = tuple("viewer." + name for name in (
    "data", "bt", "pareto", "distribution", "offline", "layout",
    "keyboard", "contrast", "transfer", "tests",
))


def object_at(root, group, digest):
    expected = digest.removeprefix("sha256:")
    raw = (root / group / expected).read_bytes()
    if hashlib.sha256(raw).hexdigest() != expected:
        raise ValueError(f"{group} digest mismatch: {digest}")
    return json.loads(raw)


def summarize(verifier, log, diagnostic):
    controls = {}
    receipts = {}
    for line in log.read_text().splitlines():
        if match := CONTROL.fullmatch(line):
            name, digest = match.groups()
            if name in controls:
                raise ValueError(f"duplicate control: {name}")
            report = object_at(verifier, "probe-reports", digest)
            plan = [(case["probe_id"], case["case_name"]) for case in report["plan"]]
            rows = [(row["probe_id"], row["case_name"]) for row in report["rows"]]
            if plan != rows or any(row["outcome"] not in OUTCOMES for row in report["rows"]):
                raise ValueError(f"invalid ledger: {name}")
            counts = Counter((row["probe_id"], row["outcome"]) for row in report["rows"])
            controls[name] = (digest, report["app_gate"]["status"], counts)
        if match := RECEIPT.fullmatch(line):
            probe, passed, digest = match.groups()
            if probe in receipts:
                raise ValueError(f"duplicate receipt: {probe}")
            receipt = object_at(verifier, "calibration-receipts", digest)
            if receipt["probe_id"] != probe or receipt["passed"] != (passed == "true"):
                raise ValueError(f"receipt disagrees with command output: {probe}")
            receipts[probe] = (digest, passed, receipt["controls"])
    if not controls or (not diagnostic and set(receipts) != set(PROBES)):
        raise ValueError("calibration output is incomplete")
    for probe, (_, _, receipt_controls) in receipts.items():
        if len(receipt_controls) != len(controls):
            raise ValueError(f"incomplete control bindings: {probe}")
        seen = set()
        for item in receipt_controls:
            name = item["role"]
            if name in seen or name not in controls:
                raise ValueError(f"invalid control binding: {probe}")
            seen.add(name)
            report, gate, counts = controls[name]
            expected = {kind: counts[probe, kind] for kind in OUTCOMES if counts[probe, kind]}
            if (item["report_digest"], item["gate_status"], item["case_outcomes"]) != (report, gate, expected):
                raise ValueError(f"receipt disagrees with ledger: {probe}, {name}")

    print("Cells show pass / fail / unverified / skipped.")
    headers = ("Control", "App gate", *(p.removeprefix("viewer.") for p in PROBES), "Report digest")
    print("\n| " + " | ".join(headers) + " |")
    print("| " + " | ".join("---" for _ in headers) + " |")
    for name, (digest, gate, counts) in controls.items():
        cells = ["/".join(str(counts[probe, outcome]) for outcome in OUTCOMES) for probe in PROBES]
        print("| " + " | ".join((name, gate, *cells, f"`{digest}`")) + " |")
    if receipts:
        print("\n| Probe | Calibrated | Receipt digest |\n| --- | --- | --- |")
        for probe in PROBES:
            digest, passed, _ = receipts[probe]
            print(f"| {probe} | {passed} | `{digest}` |")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--verifier-root", type=Path, required=True)
    parser.add_argument("--log", type=Path, required=True)
    parser.add_argument("--diagnostic", action="store_true", help="allow observed ledgers without receipts")
    args = parser.parse_args()
    try:
        summarize(args.verifier_root, args.log, args.diagnostic)
    except (OSError, ValueError, KeyError) as err:
        parser.exit(1, f"calibration summary: {err}\n")


if __name__ == "__main__":
    main()
