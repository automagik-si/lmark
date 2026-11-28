#!/usr/bin/env python3
"""Make the fixture media for each run from tools/build/<set>-media-plan.json.

    python3 make_media.py [starter] [hidden] [--only <run-id-substring>] [--jobs N]

Run generate.py first (it writes the plans and the result.json files). Per run this writes,
next to result.json: screenshots/tNNN.png (960x540), timelapse/sNN.png (640x360) and, for runs
that passed the gate, video.mp4 (H.264, 640x360, yuv420p, under 600 KB). Everything is drawn
here from code: 01-viewer runs are mock-ups of a results site in the look of the system that
"built" it, 02-game runs are a procedural dusk sea with a storm rolling in. All of it is
synthetic and only exists to give the viewer something realistic to show.
"""

import argparse
import io
import json
import math
import multiprocessing as mp
import os
import subprocess
import sys
import zlib

from PIL import Image, ImageDraw, ImageFont

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.normpath(os.path.join(HERE, ".."))
sys.path.insert(0, HERE)
from lmk import media_game as G  # noqa: E402
from lmk import media_viewer as V  # noqa: E402

V.BRAND_FONT = os.path.join(ROOT, "starter", "brand", "fonts", "fredoka-latin.woff2")
VIDEO_TARGET = 480 * 1024  # re-encode at a higher CRF above this; the hard limit is 600 KB
VIDEO_COMMENT = "Synthetic lmark fixture: drawn by tools/make_media.py, not a capture of a real run."


def save_png(im, path, colors=256):
    os.makedirs(os.path.dirname(path), exist_ok=True)
    im = im.convert("RGB").quantize(colors, method=Image.Quantize.FASTOCTREE)
    im.save(path, "PNG", optimize=True)


def ease(x):
    x = min(1.0, max(0.0, x))
    return x * x * (3 - 2 * x)


def fmt_dur(s):
    h, m = divmod(int(round(s / 60)), 60)
    return f"{h} h {m:02d} min" if h else f"{m} min"


def showcase(out_dir):
    """The run every mock viewer shows on its run page: the best-scoring game run of the set."""
    best = None
    for dirpath, _, files in os.walk(os.path.join(out_dir, "results", "02-game")):
        if "result.json" in files:
            with open(os.path.join(dirpath, "result.json")) as f:
                r = json.load(f)
            if r["gate"]["passed"] and (best is None or r["score"]["lmark"] > best["score"]["lmark"]):
                best = r
    chk = {c["id"]: c for c in best["gate"]["checks"]}
    u = best["usage"]
    return {
        "run": best["run"], "display": f"{best['system']['display_name']}, run {best['run_number']}",
        "lmark": best["score"]["lmark"], "interval": best["score"]["interval95"], "layers": best["score"]["by_layer"],
        "gate_line": f"{len(chk)} of {len(chk)} checks. First frame after {chk['first_frame']['value'] / 1000:.1f} s, "
                     "no console errors, offline install and build.",
        "figs": [("Wall time", fmt_dur(best["times"]["wall_s"])),
                 ("First working", fmt_dur(best["times"]["first_working_s"])),
                 ("Cost", f"${u['cost_usd']:.2f}"), ("Turns", str(u["turns"])),
                 ("Output tokens", f"{round(u['tokens']['output'] / 1000)}k"), ("Compactions", str(u["compactions"]))],
        "frame_ms": best["layers"]["performance"]["timeline"]["frame_ms"],
    }


# ---------------------------------------------------------------- special frames

def browser_unreachable(W, H, detail):
    im = Image.new("RGB", (W, H), (246, 246, 248))
    d = ImageDraw.Draw(im)
    s = H / 540
    fb = ImageFont.truetype(V.NOTO_B, int(24 * s))
    f = ImageFont.truetype(V.NOTO, int(14 * s))
    fm = ImageFont.truetype(V.MONO, int(12 * s))
    x = W * 0.2
    d.rounded_rectangle([x, H * 0.24, x + 34 * s, H * 0.24 + 40 * s], radius=4 * s, outline=(120, 120, 128), width=2)
    d.line([x + 8 * s, H * 0.24 + 12 * s, x + 26 * s, H * 0.24 + 30 * s], fill=(120, 120, 128), width=2)
    d.text((x, H * 0.36), "This site can't be reached", font=fb, fill=(32, 33, 36))
    d.text((x, H * 0.36 + 42 * s), "127.0.0.1 refused to connect.", font=f, fill=(80, 80, 88))
    d.text((x, H * 0.36 + 66 * s), "ERR_CONNECTION_REFUSED", font=fm, fill=(110, 110, 118))
    d.text((x, H * 0.36 + 110 * s), detail.split(";")[0][:90], font=fm, fill=(140, 60, 60))
    return im


def failing_detail(result):
    for c in result["gate"]["checks"]:
        if c["status"] == "fail":
            return c["id"], c["detail"] or ""
    return None, ""


def app_shot(view, stack, board, info, result, fail):
    if view == "error":
        cid, detail = failing_detail(result)
        if cid == "start":
            return browser_unreachable(960, 540, detail)
        cmd = result["output"]["lmark_json"]["install"]
        return G.error_frame(960, 540, f"Gate: install failed ({cmd})", f"$ {cmd}\n{detail}\n\nnpm error A complete "
                             "log of this run can be found in: ~/.npm/_logs/debug-0.log")
    if view == "blank":
        return Image.new("RGB", (960, 540), (255, 255, 255))
    page = V.render_page(view, 960, stack, board, 1.0, info, fallback_type=(fail == "network"))
    return page.crop((0, 0, 960, 540))


def game_shot(level, stack, seed, size=(960, 540), t=None):
    t = (level - 1) * 12 + 6 if t is None else t
    return G.render(t, (level - 1) / 7, size[0], size[1], stack, 1.0, seed)


# ---------------------------------------------------------------- time-lapse

def timelapse(entry, states, plan, stack, board, info, result, seed):
    s = entry["snapshot"]
    n = len(states)
    stage = s / n
    first = next((i for i, ok in enumerate(states) if ok), None)
    regression = first is not None and s - 1 > first
    fail = plan["fail"]
    if plan["kind"] == "game":
        if entry["gate_passed"] or fail == "dependencies":
            return G.render(20 + 3 * s, 0.25 + 0.4 * stage, 640, 360, stack, stage, seed)
        if stage < 0.12:
            return G.render(0, 0, 640, 360, stack, stage, seed)
        if not regression and s % 3:  # draws something, but not yet enough to pass the gate
            return G.render(20 + 3 * s, 0.25, 640, 360, stack, min(stage, 0.5), seed)
        if regression and fail == "first_frame":
            return G.error_frame(640, 360, "No frame: the shader module did not compile", failing_detail(result)[1])
        return G.error_frame(640, 360, "GPUValidationError", ["Error while parsing WGSL: :88:5 error: expected ';'",
                                                              "Error while parsing WGSL: :141:22 error: unresolved "
                                                              "type 'Wave'"][s % 2])
    if entry["gate_passed"]:
        im = V.timelapse_frame(stack, board, stage, True, s, info)
    elif regression and fail == "console_errors":
        im = V.render_page("broken", 960, stack, board, 1.0, info).crop((0, 0, 960, 540))
    elif regression and fail == "non_blank":
        im = Image.new("RGB", (960, 540), (255, 255, 255))
    elif regression and fail == "network":
        im = V.render_page("leaderboard", 960, stack, board, stage, info, fallback_type=True).crop((0, 0, 960, 540))
    elif not regression and stage >= 0.12 and s % 3:
        im = V.timelapse_frame(stack, board, min(stage, 0.5), True, s, info)
    else:
        im = V.timelapse_frame(stack, board, stage, False, s, info)
    return im.resize((640, 360), Image.LANCZOS)


# ---------------------------------------------------------------- video

def cursor(d, x, y):
    d.polygon([(x, y), (x, y + 17), (x + 4.5, y + 13), (x + 7.5, y + 20), (x + 10, y + 19), (x + 7, y + 12),
               (x + 12.5, y + 12)], fill=(255, 255, 255), outline=(20, 20, 20))


def app_video_frames(stack, board, info, seed, dur, fps):
    views = ["leaderboard", "charts", "run", "arena"]
    pages = []
    for v in views:
        p = V.render_page(v, 960, stack, board, 1.0, info)
        pages.append(p.resize((640, p.height * 2 // 3), Image.LANCZOS))
    n = dur * fps
    seg = n // len(views)
    fade = max(4, fps // 4)
    rr = (seed * 2654435761) % 1000 / 1000

    def frame_of(k, i):
        p = pages[k]
        maxs = max(0, min(p.height - 360, 420))
        y = int(maxs * ease((i / seg - 0.25) / 0.6))
        im = p.crop((0, y, 640, y + 360))
        d = ImageDraw.Draw(im)
        cx = 120 + 380 * ((k * 0.37 + rr + i / seg * 0.5) % 1)
        cy = 90 + 200 * ease(i / seg) + 30 * math.sin(i / 9 + k)
        cursor(d, cx, cy)
        return im

    frames = []
    for k in range(len(views)):
        for i in range(seg):
            im = frame_of(k, i)
            if k + 1 < len(views) and i >= seg - fade:
                im = Image.blend(im, frame_of(k + 1, 0), (i - (seg - fade) + 1) / (fade + 1))
            frames.append(im)
    while len(frames) < n:
        frames.append(frames[-1])
    return frames


def game_video_frames(stack, seed, dur, fps):
    levels = [1, 3, 5, 8]
    n = dur * fps
    seg = n // len(levels)
    fade = max(4, fps // 4)
    off = (seed % 5) * 0.7

    def frame_of(k, i):
        lv = levels[k]
        t = (lv - 1) * 12 + 3 + off + i / fps
        storm = min(1.0, (lv - 1) / 7 + (i / fps) / 12 / 7)
        return G.render(t, storm, 640, 360, stack, 1.0, seed)

    frames = []
    for k in range(len(levels)):
        for i in range(seg):
            im = frame_of(k, i)
            if k + 1 < len(levels) and i >= seg - fade:
                im = Image.blend(im, frame_of(k + 1, 0), (i - (seg - fade) + 1) / (fade + 1))
            frames.append(im)
    while len(frames) < n:
        frames.append(frames[-1])
    return frames


def encode(frames, fps, path, title, crf):
    while True:
        cmd = ["ffmpeg", "-y", "-loglevel", "error", "-f", "rawvideo", "-pix_fmt", "rgb24", "-s", "640x360",
               "-r", str(fps), "-i", "-", "-an", "-c:v", "libx264", "-preset", "slow", "-crf", str(crf),
               "-pix_fmt", "yuv420p", "-g", str(fps * 2), "-movflags", "+faststart",
               "-metadata", f"title={title}", "-metadata", f"comment={VIDEO_COMMENT}", path]
        p = subprocess.Popen(cmd, stdin=subprocess.PIPE)
        for im in frames:
            p.stdin.write(im.convert("RGB").tobytes())
        p.stdin.close()
        if p.wait() != 0:
            raise RuntimeError(f"ffmpeg failed for {path}")
        size = os.path.getsize(path)
        if size <= VIDEO_TARGET or crf >= 45:
            return size, crf
        crf += 3


# ---------------------------------------------------------------- one run

def make_run(job):
    out_dir, run_id, plan, board, info = job
    rdir = os.path.join(out_dir, "results", run_id)
    with open(os.path.join(rdir, "result.json")) as f:
        result = json.load(f)
    stack = plan["stack"]
    seed = result["run_number"] * 7 + zlib.crc32(result["system"]["id"].encode()) % 97
    fail = plan["fail"]
    for t, view, _cap in plan["shots"]:
        path = os.path.join(rdir, "screenshots", f"t{t:03d}.png")
        if plan["kind"] == "game":
            im = G.blank_canvas(960, 540) if view == "blank" else game_shot(view, stack, seed, t=t)
        else:
            im = app_shot(view, stack, board, info, result, fail)
        save_png(im, path)
    for entry in plan["timelapse"]:
        im = timelapse(entry, plan["states"], plan, stack, board, info, result, seed)
        save_png(im, os.path.join(rdir, entry["path"]))
    note = ""
    vd = plan["video"]
    if vd:
        dur, fps = vd["duration_s"], vd["fps"]
        if plan["kind"] == "game":
            frames, crf = game_video_frames(stack, seed, dur, fps), 30
        else:
            frames, crf = app_video_frames(stack, board, info, seed, dur, fps), 28
        size, crf = encode(frames, fps, os.path.join(rdir, vd["path"]), f"lmark fixture {run_id}", crf)
        note = f" video {size // 1024} KB (crf {crf})"
    return f"{run_id}:{note} {len(plan['shots'])} shots, {len(plan['timelapse'])} time-lapse"


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("sets", nargs="*", default=["starter", "hidden"])
    ap.add_argument("--only", default=None)
    ap.add_argument("--jobs", type=int, default=10)
    a = ap.parse_args()
    if not os.path.isfile(V.BRAND_FONT):
        sys.exit("copy the brand folder to starter/brand first")
    jobs = []
    for s in a.sets:
        with open(os.path.join(HERE, "build", f"{s}-media-plan.json")) as f:
            plan = json.load(f)
        info = showcase(plan["out"])
        for run_id, rp in sorted(plan["runs"].items()):
            if a.only and a.only not in run_id:
                continue
            jobs.append((plan["out"], run_id, rp, plan["board"], info))
    with mp.get_context("fork").Pool(a.jobs) as pool:
        for line in pool.imap_unordered(make_run, jobs):
            print(line, flush=True)


if __name__ == "__main__":
    main()
