"""Match W46 output positions and account for one Nsight timeline per context.

Export traces with nsys export -t sqlite -o <trace>.sqlite <trace>.nsys-rep.
Optional path evidence supplies reviewed absolute trace intervals and their
dependency evidence. Unmapped time stays unresolved.
"""
import argparse
from collections import Counter, defaultdict
import json
from pathlib import Path
import re
import sqlite3
from statistics import mean, median

PHASES = ("before", "trace", "after")
CATEGORIES = ("fp4_moe", "tp_all_reduce", "ep_dispatch_combine", "sampling",
              "cpu", "attention_other_gpu", "idle", "unresolved")
ALL_REDUCE = re.compile(r"nccl.*all[_ ]?reduce", re.I)


def load(path):
    return json.loads(path.read_text())


def timing(root, count, phase):
    tag = f"w46-{count}-{phase}"
    paths = (root / f"{tag}.http.json", root / f"{tag}.engine.jsonl")
    if not all(path.is_file() for path in paths):
        raise ValueError(f"missing response or engine events for {tag}")
    http = load(paths[0])
    events = [json.loads(line) for line in paths[1].read_text().splitlines()]
    (admit,) = [event for event in events if event["event"] == "w46-admit"]
    tokens = [event for event in events if event["event"] == "w46-token-ready"]
    times = [event["ns"] for event in tokens]
    schedules = [event for event in events if event["event"] == "w46-scheduled"]
    if admit["prompt_tokens"] != count or http["prompt_tokens"] != count:
        raise ValueError(f"{tag}: unexpected prompt length")
    if [token["token"] for token in tokens] != http["ids"]:
        raise ValueError(f"{tag}: engine and HTTP output IDs differ")
    if [token["position"] for token in tokens] != list(range(1, len(tokens) + 1)) or len(tokens) > 65:
        raise ValueError(f"{tag}: invalid output positions")
    if times and (admit["ns"] >= times[0] or any(a >= b for a, b in zip(times, times[1:]))):
        raise ValueError(f"{tag}: out-of-order engine timestamps")
    if len(tokens) > 1:
        decode = [event for event in schedules if event["position"] > 0]
        if [event["context"] for event in decode] != list(range(count + 1, count + len(tokens))):
            raise ValueError(f"{tag}: decode context did not advance by one token")
    return {"ids": http["ids"], "times": times, "cached_tokens": http["cached_tokens"],
            "finish_reason": http["finish_reason"], "stop_reason": http["stop_reason"],
            "first_token_ms": (times[0] - admit["ns"]) / 1e6 if times else None}


def union_ns(intervals):
    cursor = total = 0
    for start, end in sorted(intervals):
        total += max(0, end - max(cursor, start))
        cursor = max(cursor, end)
    return total


def partition(left, right, spans):
    """Require exclusive, evidence-backed path spans. Preserve every gap."""
    elapsed = dict.fromkeys(CATEGORIES, 0)
    cursor = left
    for span in sorted(spans, key=lambda item: item["start_ns"]):
        start, end = span["start_ns"], span["end_ns"]
        category = span["category"]
        if (category not in CATEGORIES or not span.get("evidence")
                or not cursor <= start < end <= right):
            raise ValueError(f"invalid or overlapping critical-path span: {span}")
        elapsed["unresolved"] += start - cursor
        elapsed[category] += end - start
        cursor = end
    elapsed["unresolved"] += right - cursor
    return elapsed


def scope_gpu(db, left, right):
    tables = {row[0] for row in db.execute("SELECT name FROM sqlite_master WHERE type='table'")}
    events = defaultdict(list)
    schema = {
        "CUPTI_ACTIVITY_KIND_KERNEL": ("kernel", "s.value", " JOIN StringIds s ON s.id=e.shortName"),
        "CUPTI_ACTIVITY_KIND_MEMCPY": ("memcpy", "CAST(e.copyKind AS TEXT)", ""),
        "CUPTI_ACTIVITY_KIND_MEMSET": ("memset", "NULL", ""),
    }
    for table, (kind, name, join) in schema.items():
        if table not in tables:
            continue
        sql = (f"SELECT e.start,e.end,e.deviceId,{name} FROM {table} e{join} "
               "WHERE e.start < ? AND e.end > ? ORDER BY e.start")
        for start, end, device, label in db.execute(sql, (right, left)):
            events[device].append((max(start, left), min(end, right), kind, label))
    result = {}
    for device, rows in events.items():
        counts = Counter(kind for _, _, kind, _ in rows)
        result[device] = {
            "busy_ns": union_ns((start, end) for start, end, _, _ in rows),
            "summed_event_ns": sum(end - start for start, end, _, _ in rows),
            "event_counts": counts,
            "named_nccl_all_reduce_kernel_count": sum(
                kind == "kernel" and bool(ALL_REDUCE.search(name)) for _, _, kind, name in rows),
        }
    return result


def trace_bounds(db, tag):
    sql = "SELECT start,text,globalTid FROM NVTX_EVENTS WHERE text LIKE ? ORDER BY start"
    rows = db.execute(sql, (f"w46-token-ready:{tag}:%",)).fetchall()
    if not rows or len({tid for _, _, tid in rows}) != 1:
        raise ValueError(f"{tag}: expected token-ready NVTX marks on one thread")
    times = []
    for position, (start, label, _) in enumerate(rows, 1):
        if label != f"w46-token-ready:{tag}:{position}" or (times and times[-1] >= start):
            raise ValueError(f"{tag}: invalid NVTX token order")
        times.append(start)
    return times, rows[0][2]


def os_runtime(db, tid, left, right):
    if not db.execute("SELECT 1 FROM sqlite_master WHERE name='OSRT_API'").fetchone():
        return None
    rows = db.execute(
        "SELECT s.value FROM OSRT_API a JOIN StringIds s ON s.id=a.nameId "
        "WHERE a.globalTid=? AND a.start < ? AND a.end > ?", (tid, right, left)
    )
    return dict(Counter(name for (name,) in rows))


def validate_collectives(collectives, elapsed):
    for field in ("tp_attention_all_reduces", "tp_other_all_reduces", "tp_payload_bytes_per_rank",
                  "tp_exposed_ns", "ep_payload_bytes_per_rank", "ep_exposed_ns"):
        if type(collectives.get(field)) is not int or collectives[field] < 0:
            raise ValueError(f"missing or invalid collective observation: {field}")
    if (not collectives.get("evidence") or collectives["tp_exposed_ns"] != elapsed["tp_all_reduce"]
            or collectives["ep_exposed_ns"] != elapsed["ep_dispatch_combine"]):
        raise ValueError("collective durations differ from the reviewed critical path")


def accounting(db, tag, traced, steps, evidence):
    boundaries, core_tid = trace_bounds(db, tag)
    if len(boundaries) != len(traced["times"]):
        raise ValueError(f"{tag}: NVTX and engine output counts differ")
    if any(int(key) not in range(2, steps + 2) for key in evidence.get("positions", {})):
        raise ValueError(f"{tag}: path evidence outside matched positions")
    records = []
    for position, (left, right) in enumerate(zip(boundaries[:steps], boundaries[1:steps + 1]), 2):
        entry = evidence.get("positions", {}).get(str(position), {})
        spans = entry.get("spans", [])
        elapsed = partition(left, right, spans)
        raw = scope_gpu(db, left, right)
        collectives = entry.get("collectives")
        if collectives is not None:
            validate_collectives(collectives, elapsed)
        layers = entry.get("layers")
        if layers is not None and any(
            not left <= layer["start_ns"] < layer["end_ns"] <= right or not layer.get("evidence")
            for layer in layers
        ):
            raise ValueError(f"{tag}: invalid layer range at position {position}")
        records.append({"output_position": position, "start_ns": left, "end_ns": right,
                        "wall_ns": right - left, "elapsed_ns": elapsed, "critical_path": spans,
                        "gpu_by_device": raw, "core_os_runtime_call_counts": os_runtime(db, core_tid, left, right),
                        "layer_ranges": layers, "collectives": collectives})
    totals = {category: sum(row["elapsed_ns"][category] for row in records) for category in CATEGORIES}
    wall = sum(row["wall_ns"] for row in records)
    ((admit,),) = db.execute("SELECT start FROM NVTX_EVENTS WHERE text=? AND globalTid=?",
                            (f"w46-admit:{tag}:0", core_tid)).fetchall()
    prefill_end = evidence.get("prefill_end_ns")
    if prefill_end is not None and (not evidence.get("prefill_evidence") or not admit <= prefill_end <= boundaries[0]):
        raise ValueError(f"{tag}: invalid prefill endpoint evidence")
    return {"intervals": records, "mean_ms": wall / steps / 1e6,
            "median_ms": median(row["wall_ns"] for row in records) / 1e6,
            "mean_ms_by_category": {name: value / steps / 1e6 for name, value in totals.items()},
            "percent_by_category": {name: 100 * value / wall for name, value in totals.items()},
            "prefill_ms": (prefill_end - admit) / 1e6 if prefill_end is not None else None,
            "prefill_to_first_token_ms": (boundaries[0] - prefill_end) / 1e6 if prefill_end is not None else None,
            "trace_first_token_ms": (boundaries[0] - admit) / 1e6,
            "complete_attribution": bool(prefill_end is not None and all(
                row["layer_ranges"] and row["collectives"] is not None
                and len(row["gpu_by_device"]) == 2 for row in records)
                and totals["unresolved"] == 0)}


def context(root, count, evidence):
    passes = {phase: timing(root, count, phase) for phase in PHASES}
    cached = {data["cached_tokens"] for data in passes.values()}
    if len(cached) != 1 or next(iter(cached)) <= 0:
        raise ValueError(f"{count}: control and trace cache states differ")
    matched = 0
    for ids in zip(*(passes[phase]["ids"] for phase in PHASES)):
        if len(set(ids)) != 1:
            break
        matched += 1
    intervals = matched - 1
    if intervals < 1:
        raise ValueError(f"{count}: fewer than two matched emitted tokens")
    summaries = {}
    for phase, data in passes.items():
        times = data["times"][:matched]
        timing_ms = [(end - start) / 1e6 for start, end in zip(times, times[1:])]
        summaries[phase] = {key: value for key, value in data.items() if key != "times"}
        summaries[phase] |= {"mean_ms": mean(timing_ms), "median_ms": median(timing_ms),
                             "matched_intervals_ms": timing_ms, "unmatched_emitted_tokens": len(data["ids"]) - matched}
    control_mean = mean(summaries[phase]["mean_ms"] for phase in ("before", "after"))
    tag = f"w46-{count}-trace"
    sqlite_path = root / f"{tag}.sqlite"
    result = {"status": "missing SQLite trace", "starting_context_including_decode_input": count + 1,
              "matched_intervals": intervals, "passes": summaries,
              "profiler_slowdown_pct": 100 * (summaries["trace"]["mean_ms"] / control_mean - 1)}
    if sqlite_path.is_file():
        with sqlite3.connect(f"{sqlite_path.resolve().as_uri()}?mode=ro", uri=True) as db:
            result["accounting"] = accounting(db, tag, passes["trace"], intervals, evidence)
        result["status"] = "complete" if result["accounting"]["complete_attribution"] else "partial attribution"
    return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("directory", type=Path)
    parser.add_argument("--path-evidence", type=Path,
                        help="JSON with context keys and reviewed prefill, layer, collective and critical-path evidence")
    args = parser.parse_args()
    evidence = load(args.path_evidence) if args.path_evidence else {}
    result = {"provisional": True, "contexts": {}}
    for count in (8192, 150000):
        try:
            status = context(args.directory, count, evidence.get(str(count), {}))
        except (KeyError, TypeError, ValueError, sqlite3.Error) as exc:
            status = {"status": "unmeasured", "reason": str(exc)}
        result["contexts"][count] = status
    print(json.dumps(result, indent=2))
    return 0 if all(row["status"] == "complete" for row in result["contexts"].values()) else 2


if __name__ == "__main__":
    raise SystemExit(main())
