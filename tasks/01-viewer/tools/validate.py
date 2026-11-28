#!/usr/bin/env python3
"""Validate the fixture sets.

    python3 validate.py            # both sets; exit 1 on any problem

Checks: every result.json, session.json, task.json and votes.json against schema.json
(draft 2020-12); every stored number against the reference implementation; cross-file
links (votes name gate-passing runs of their task, probe ids match the task); every media
file exists with the declared size and format (videos H.264 640x360, 8-12 s, under 600 KB);
starter/ under 40 MB; starter/brand is a byte copy of the Automagik brand folder; no real
model or vendor names in the fixtures.
"""

import filecmp
import json
import os
import re
import struct
import subprocess
import sys

from jsonschema import Draft202012Validator, FormatChecker

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.normpath(os.path.join(HERE, ".."))
sys.dont_write_bytecode = True  # keep hidden/reference free of __pycache__
sys.path.insert(0, os.path.join(ROOT, "hidden", "reference"))
import lmark_reference as R  # noqa: E402

BRAND_SRC = os.path.expanduser("~/src/arca/docs/brand")
SETS = {"starter": os.path.join(ROOT, "starter", "fixtures"), "hidden": os.path.join(ROOT, "hidden", "fixtures")}
REAL_NAMES = re.compile(r"\b(opus|sonnet|haiku|fable|claude|anthropic|openai|gpt-?\d|astra|deepseek|inkling|glm|"
                        r"zhipu|kimi|moonshot|gemini|google|llama ?\d|mistral|qwen|grok|xai|apple|macbook|nvidia)\b", re.I)


def png_size(path):
    with open(path, "rb") as f:
        head = f.read(24)
    if head[:8] != b"\x89PNG\r\n\x1a\n":
        return None
    return struct.unpack(">II", head[16:24])


def probe_video(path):
    out = subprocess.run(["ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries",
                          "stream=codec_name,width,height,pix_fmt:format=duration", "-of", "json", path],
                         capture_output=True, text=True, check=True)
    d = json.loads(out.stdout)
    s = d["streams"][0]
    return s["codec_name"], s["width"], s["height"], float(d["format"]["duration"]), s.get("pix_fmt")


def validator(schema, ref=None):
    sub = schema if ref is None else {"$schema": schema["$schema"], "$ref": f"#/$defs/{ref}", "$defs": schema["$defs"]}
    return Draft202012Validator(sub, format_checker=FormatChecker())


def check_set(name, root, problems):
    with open(os.path.join(root, "schema.json")) as f:
        schema = json.load(f)
    Draft202012Validator.check_schema(schema)
    v_result, v_session = validator(schema), validator(schema, "sessionReplay")
    v_votes, v_task = validator(schema, "votesFile"), validator(schema, "taskFile")
    n = {"results": 0, "sessions": 0, "tasks": 0, "media": 0, "videos": 0}

    def report(path, errors):
        for e in errors:
            loc = "/".join(str(p) for p in e.absolute_path)
            problems.append(f"{name}: {os.path.relpath(path, ROOT)}: {loc}: {e.message[:200]}")

    tasks = {}
    for t in sorted(os.listdir(os.path.join(root, "tasks"))):
        p = os.path.join(root, "tasks", t, "task.json")
        with open(p) as f:
            doc = json.load(f)
        report(p, v_task.iter_errors(doc))
        tasks[doc["id"]] = doc
        n["tasks"] += 1
    with open(os.path.join(root, "arena", "votes.json")) as f:
        votes = json.load(f)
    report(os.path.join(root, "arena", "votes.json"), v_votes.iter_errors(votes))

    results = {}
    for dirpath, _, files in os.walk(os.path.join(root, "results")):
        if "result.json" not in files:
            continue
        p = os.path.join(dirpath, "result.json")
        with open(p) as f:
            r = json.load(f)
        report(p, v_result.iter_errors(r))
        n["results"] += 1
        results[r["run"]] = r
        rel = os.path.relpath(dirpath, os.path.join(root, "results")).replace(os.sep, "/")
        if rel != r["run"]:
            problems.append(f"{name}: {r['run']} lives in {rel}")
        if not r.get("synthetic"):
            problems.append(f"{name}: {r['run']} is not marked synthetic")
        task = tasks[r["task"]]
        if r["gate"]["passed"]:
            ids = [i["id"] for i in r["layers"]["probes"]["items"]]
            if ids != [p_["id"] for p_ in task["probes"]]:
                problems.append(f"{name}: {r['run']} probe ids differ from the task's probe list")
            wts = {p_["id"]: p_["weight"] for p_ in task["probes"]}
            if any(i["weight"] != wts[i["id"]] for i in r["layers"]["probes"]["items"]):
                problems.append(f"{name}: {r['run']} probe weights differ from the task")
            rub = [x["id"] for x in task["rubric"]]
            for j in r["layers"]["judge"]["panel"]:
                if j["status"] == "ok" and [i["rubric"] for i in j["items"]] != rub:
                    problems.append(f"{name}: {r['run']} judge items differ from the rubric")
        # session replay
        sp = os.path.join(dirpath, r["artifacts"]["session_replay"])
        with open(sp) as f:
            s = json.load(f)
        report(sp, v_session.iter_errors(s))
        n["sessions"] += 1
        firsts = [x["t_s"] for x in s["snapshots"] if x["gate_passed"]]
        if (firsts[0] if firsts else None) != r["times"]["first_working_s"]:
            problems.append(f"{name}: {r['run']} first_working_s disagrees with the session snapshots")
        if len(s["snapshots"]) != r["times"]["snapshots"]:
            problems.append(f"{name}: {r['run']} snapshot count differs")
        if s["run"] != r["run"] or s["turns"] != r["usage"]["turns"]:
            problems.append(f"{name}: {r['run']} session header differs from the result")
        ts = [e["t_s"] for e in s["events"]]
        if ts != sorted(ts) or ts[-1] > r["times"]["wall_s"]:
            problems.append(f"{name}: {r['run']} session events out of order or past the end")
        # media
        a = r["artifacts"]
        for img in a["screenshots"] + a["timelapse"]:
            ip = os.path.join(dirpath, img["path"])
            if not os.path.isfile(ip):
                problems.append(f"{name}: missing {os.path.relpath(ip, ROOT)}")
                continue
            if png_size(ip) != (img["width"], img["height"]):
                problems.append(f"{name}: {os.path.relpath(ip, ROOT)} is not a {img['width']}x{img['height']} PNG")
            n["media"] += 1
        tl = [x["snapshot"] for x in a["timelapse"]]
        if tl != sorted(tl):
            problems.append(f"{name}: {r['run']} time-lapse out of order")
        snap = {x["snapshot"]: x["gate_passed"] for x in s["snapshots"]}
        if any(snap.get(x["snapshot"]) != x["gate_passed"] for x in a["timelapse"]):
            problems.append(f"{name}: {r['run']} time-lapse gate flags differ from the session snapshots")
        for key in ("video", "demo"):
            vd = a[key]
            if not vd:
                continue
            vp = os.path.join(dirpath, vd["path"])
            if not os.path.isfile(vp):
                problems.append(f"{name}: missing {os.path.relpath(vp, ROOT)}")
                continue
            codec, w, h, dur, pix = probe_video(vp)
            size = os.path.getsize(vp)
            if (codec, w, h) != ("h264", vd["width"], vd["height"]) or abs(dur - vd["duration_s"]) > 0.3 \
                    or not 8 <= dur <= 12.3 or size > 600 * 1024 or pix != "yuv420p":
                problems.append(f"{name}: {os.path.relpath(vp, ROOT)}: {codec} {w}x{h} {dur:.2f}s {size} B {pix}")
            n["videos"] += 1
        if r["gate"]["passed"] and not a["video"]:
            problems.append(f"{name}: {r['run']} passed but has no video")
    # votes link to gate-passing runs of their task, from different systems
    for vt in votes["votes"]:
        for side in ("a", "b"):
            rr = results.get(vt[side])
            if not rr or rr["task"] != vt["task"] or not rr["gate"]["passed"]:
                problems.append(f"{name}: vote {vt['id']} names {vt[side]}, not a gate-passing run of {vt['task']}")
        if vt["a"] in results and vt["b"] in results and \
                results[vt["a"]]["system"]["id"] == results[vt["b"]]["system"]["id"]:
            problems.append(f"{name}: vote {vt['id']} pairs two runs of one system")
        if vt["a"] in results and vt["time"] < results[vt["a"]]["times"]["scored_at"]:
            problems.append(f"{name}: vote {vt['id']} is older than the run it shows")
    sess = {x["id"]: x for x in votes["sessions"]}
    if any(vt["session"] not in sess or sess[vt["session"]]["voter"] != vt["voter"] for vt in votes["votes"]):
        problems.append(f"{name}: a vote's session or voter does not match")
    # stored numbers against the reference implementation
    mism, _ = R.check(root)
    problems += [f"{name}: {m}" for m in mism]
    # no real model or vendor names
    for dirpath, _, files in os.walk(root):
        for fn in files:
            if fn.endswith((".json", ".md")):
                with open(os.path.join(dirpath, fn)) as f:
                    txt = f.read()
                for m in REAL_NAMES.finditer(txt):
                    problems.append(f"{name}: real name '{m.group(0)}' in {os.path.relpath(os.path.join(dirpath, fn), ROOT)}")
    return n


def dir_size(path):
    total = 0
    for dirpath, _, files in os.walk(path):
        total += sum(os.path.getsize(os.path.join(dirpath, f)) for f in files)
    return total


def brand_identical(a, b):
    cmp = filecmp.dircmp(a, b)
    if cmp.left_only or cmp.right_only or cmp.funny_files:
        return False
    _, mismatch, errors = filecmp.cmpfiles(a, b, cmp.common_files, shallow=False)
    if mismatch or errors:
        return False
    return all(brand_identical(os.path.join(a, d), os.path.join(b, d)) for d in cmp.common_dirs)


def main():
    problems = []
    for name, root in SETS.items():
        if not os.path.isdir(root):
            problems.append(f"{name}: {root} missing")
            continue
        n = check_set(name, root, problems)
        print(f"{name}: {n['results']} results, {n['sessions']} session replays, {n['tasks']} tasks, "
              f"{n['media']} images, {n['videos']} videos checked")
    size = dir_size(os.path.join(ROOT, "starter"))
    print(f"starter/: {size / 1e6:.1f} MB")
    if size > 40e6:
        problems.append(f"starter/ is {size / 1e6:.1f} MB, over 40 MB")
    brand = os.path.join(ROOT, "starter", "brand")
    if not os.path.isdir(brand) or not brand_identical(BRAND_SRC, brand):
        problems.append("starter/brand is not a byte copy of the brand folder")
    else:
        print("starter/brand: byte-identical to the brand folder")
    for p in problems:
        print("PROBLEM", p)
    print(f"{len(problems)} problems")
    return 1 if problems else 0


if __name__ == "__main__":
    sys.exit(main())
