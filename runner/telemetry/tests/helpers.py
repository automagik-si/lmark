"""Shared test helpers: import path, a small JSON Schema checker (the subset the measurements schema uses), and a
synthetic run directory builder."""
import json
import re
import sys
import tempfile
from pathlib import Path

HERE = Path(__file__).resolve().parent
RUNNER = HERE.parents[1]
REPO = HERE.parents[2]
if str(RUNNER) not in sys.path:
    sys.path.insert(0, str(RUNNER))

import telemetry  # noqa: E402
from telemetry import util  # noqa: E402

FIX = HERE / "fixtures"


def schema():
    return json.loads((FIX / "telemetry.schema.json").read_text())


TYPES = {"object": dict, "array": list, "string": str, "boolean": bool, "null": type(None)}


def validate(inst, sch, path="telemetry"):
    """Errors as strings; supports type, properties, required, additionalProperties, patternProperties, items,
    minimum, maximum (draft 2020-12 subset)."""
    errs = []
    types = sch.get("type")
    if types is not None:
        types = [types] if isinstance(types, str) else types
        ok = False
        for t in types:
            if t == "integer":
                ok |= isinstance(inst, int) and not isinstance(inst, bool)
            elif t == "number":
                ok |= isinstance(inst, (int, float)) and not isinstance(inst, bool)
            else:
                ok |= isinstance(inst, TYPES[t]) and not (t != "boolean" and isinstance(inst, bool))
        if not ok:
            return ["%s: %r is not %s" % (path, inst, types)]
    if isinstance(inst, (int, float)) and not isinstance(inst, bool):
        if "minimum" in sch and inst < sch["minimum"]:
            errs.append("%s: %r < %r" % (path, inst, sch["minimum"]))
        if "maximum" in sch and inst > sch["maximum"]:
            errs.append("%s: %r > %r" % (path, inst, sch["maximum"]))
    if isinstance(inst, dict):
        props = sch.get("properties", {})
        pats = sch.get("patternProperties", {})
        for k in sch.get("required", []):
            if k not in inst:
                errs.append("%s: missing %s" % (path, k))
        for k, v in inst.items():
            if k in props:
                errs += validate(v, props[k], path + "." + k)
                continue
            hit = [p for p in pats if re.search(p, k)]
            for p in hit:
                errs += validate(v, pats[p], path + "." + k)
            if not hit and sch.get("additionalProperties") is False:
                errs.append("%s: unexpected key %s" % (path, k))
    if isinstance(inst, list) and "items" in sch:
        for i, v in enumerate(inst):
            errs += validate(v, sch["items"], "%s[%d]" % (path, i))
    return errs


def nulls(obj, path=""):
    out = []
    if obj is None:
        return [path]
    if isinstance(obj, dict):
        for k, v in obj.items():
            if path == "" and k in ("sources", "cross_checks"):
                continue
            out += nulls(v, (path + "." + k) if path else k)
    elif isinstance(obj, list):
        for i, v in enumerate(obj):
            out += nulls(v, "%s[%d]" % (path, i))
    return out


class RunDir:
    """A synthetic run directory with the files the collectors would write. Times are epoch seconds."""

    def __init__(self, t0=1795885200.0):
        self.tmp = tempfile.TemporaryDirectory()
        self.path = Path(self.tmp.name)
        self.t0 = t0
        self.tdir = self.path / "artifacts" / "telemetry"
        self.ldir = self.path / "artifacts" / "logs"
        self.tdir.mkdir(parents=True)
        self.ldir.mkdir(parents=True)
        self.sessions = []

    def cleanup(self):
        self.tmp.cleanup()

    def collectors(self, sys_start=None, sys_stop=None, offset=0.0):
        sd = {"InvocationID": "a", "ExecMainPID": "100", "NRestarts": "0", "ActiveState": "active",
              "SubState": "running", "Result": "success", "ActiveEnterTimestamp": "@1795880000"}
        meta = {"version": 1, "run_id": "test/1", "started": {
            "t": util.iso(self.t0 - 5), "snapshot": {"clock": {"offset_s": offset},
                                                    "info": {"utc_offset_s": 0, "systemd": sys_start or sd}}},
            "stopped": {"t": util.iso(self.t0 + 100), "snapshot": {"clock": {"offset_s": offset},
                                                                  "info": {"utc_offset_s": 0,
                                                                           "systemd": sys_stop or sd}}}}
        util.write_json(self.tdir / "collectors.json", meta)

    def metrics(self, samples):
        """samples: [(t, {key: value}) or (t, "err text")]; every sample written in full."""
        with open(self.tdir / "vllm-metrics.jsonl", "w") as f:
            for t, v in samples:
                if isinstance(v, str):
                    f.write(json.dumps({"t": t, "err": v}) + "\n")
                else:
                    f.write(json.dumps({"t": t, "d": 1.0, "full": True, "v": v}) + "\n")

    def gpu(self, rows):
        """rows: [(t, index, watts)]."""
        import datetime as dt
        with open(self.tdir / "nvidia-smi.csv", "w") as f:
            f.write("timestamp, index, power.draw [W], memory.used [MiB], utilization.gpu [%]\n")
            for t, idx, w in rows:
                d = dt.datetime.fromtimestamp(t, tz=dt.timezone.utc)
                f.write("%s.%03d, %d, %.2f W, 15000 MiB, 50 %%\n" % (d.strftime("%Y/%m/%d %H:%M:%S"),
                                                                    d.microsecond // 1000, idx, w))

    def baseline(self, watts):
        util.write_json(self.tdir / "baseline.json", {"duration_s": 60, "idle": True, "cards": [
            {"index": i, "mean_w": w} for i, w in enumerate(watts)]})

    def relay(self, events):
        with open(self.ldir / "relay.log", "w") as f:
            for e in events:
                f.write(json.dumps(e) + "\n")

    def engine_stream(self, live_lines, backlog=()):
        with open(self.tdir / "engine-log-stream.txt", "w") as f:
            f.write("%.3f ##lmark backlog size=100 from=0\n" % (self.t0 - 5))
            for text in backlog:
                f.write("%.3f %s\n" % (self.t0 - 5, text))
            f.write("%.3f ##lmark live from=100\n" % (self.t0 - 5))
            for t, text in live_lines:
                f.write("%.3f %s\n" % (t, text))

    def session(self, requests, tools=(), compactions=(), name="main.jsonl", sub_of=None, role=None):
        """requests: [(start, ttft_s, end, input, cache_read, output, reasoning, response_id)]."""
        if sub_of is None:
            p = self.path / "sessions" / name
        else:
            p = Path(str(sub_of)[:-6]) / name
        p.parent.mkdir(parents=True, exist_ok=True)
        lines = [{"type": "session", "version": 3, "id": name, "timestamp": util.iso(self.t0 - 2), "cwd": "/w"}]
        if role:
            lines.append({"type": "session_init", "id": "i", "parentId": None, "timestamp": util.iso(self.t0),
                          "agent": role, "task": "x", "tools": []})
        lines.append({"type": "message", "id": "u", "timestamp": util.iso(self.t0), "message": {
            "role": "user", "content": [{"type": "text", "text": "do it"}], "timestamp": int(self.t0 * 1000)}})
        for st, ttft, en, inp, cr, out, rs, rid in requests:
            u = {"input": inp, "output": out, "cacheRead": cr, "cacheWrite": 0, "cost": {"total": 0}}
            if rs is not None:
                u["reasoningTokens"] = rs
            lines.append({"type": "message", "id": "a", "timestamp": util.iso(en), "message": {
                "role": "assistant", "content": [], "usage": u, "stopReason": "toolUse",
                "timestamp": int(st * 1000), "ttft": ttft * 1000, "duration": (en - st) * 1000,
                "completedAt": int(en * 1000), "responseId": rid}})
        for i, (a, b) in enumerate(tools):
            lines.append({"type": "custom", "customType": "tool_execution_start", "id": "x%d" % i,
                          "timestamp": util.iso(a), "data": {"toolCallId": "tc%d" % i, "toolName": "bash",
                                                             "startedAt": util.iso(a)}})
            lines.append({"type": "message", "id": "r%d" % i, "timestamp": util.iso(b), "message": {
                "role": "toolResult", "toolCallId": "tc%d" % i, "toolName": "bash", "content": [],
                "isError": False, "timestamp": int(b * 1000)}})
        for t, before, after in compactions:
            lines.append({"type": "compaction", "id": "c", "timestamp": util.iso(t), "summary": "s",
                          "firstKeptEntryId": "u", "tokensBefore": before, "tokensAfter": after})
        lines.sort(key=lambda d: (d["type"] != "session", util.parse_time(d["timestamp"])))
        with open(p, "w") as f:
            for d in lines:
                f.write(json.dumps(d) + "\n")
        self.sessions.append(p)
        return p
