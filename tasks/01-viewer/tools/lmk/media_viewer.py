"""Drawn mock-ups of lmark viewer sites for the 01-viewer fixtures (PIL).

Each system's output gets its own look (theme, layout, type, density, how faithful it is to
the brand). Pages: leaderboard, charts, run, compare, arena. `stage` (0..1) draws the site as
it grew, for time-lapse frames. Figures on the mock pages come from the fixture aggregates.
"""

import math
import zlib

from PIL import Image, ImageDraw, ImageFont

from . import media_game as G

BRAND_FONT = None  # set by make_media.py (path of brand/fonts/fredoka-latin.woff2)
NOTO = "/usr/share/fonts/truetype/noto/NotoSans-Regular.ttf"
NOTO_B = "/usr/share/fonts/truetype/noto/NotoSans-Bold.ttf"
DJ = "/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf"
DJ_B = "/usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf"
SERIF = "/usr/share/fonts/truetype/dejavu/DejaVuSerif.ttf"
SERIF_B = "/usr/share/fonts/truetype/dejavu/DejaVuSerif-Bold.ttf"
MONO = "/usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf"

TRI = ["#15bde0", "#ee5496", "#b586e7", "#007087", "#e39a1f", "#04ae84", "#a73d83", "#5cbdd1"]

STYLES = {
    "aurora": dict(bg="#f6eee2", paper="#fffdf9", ink="#3c3049", muted="#6c6175", accent="#007087", ring="#a73d83",
                   line="#e6dccd", radius=16, nav="top", head="fredoka", body=NOTO, body_b=NOTO_B, hero=None,
                   colors=TRI, density=1.0),
    "sable": dict(bg="#1e1923", paper="#2b2431", ink="#f3e9dd", muted="#bdb0c4", accent="#7fd8ea", ring="#f2a6dc",
                  line="#3e3447", radius=20, nav="side", head="fredoka", body=NOTO, body_b=NOTO_B, hero=None,
                  colors=["#7fd8ea", "#f2a6dc", "#c9a8f0", "#91f1be", "#f4cc7e", "#5cbdd1", "#ee5496", "#15bde0"],
                  density=1.0),
    "kestrel": dict(bg="#fbf6ee", paper="#ffffff", ink="#2f2a36", muted="#6b6470", accent="#00859d", ring="#a73d83",
                    line="#e9e2d8", radius=8, nav="top", head="fredoka", body=NOTO, body_b=NOTO_B, hero=None,
                    colors=["#00859d", "#a73d83", "#945e06", "#047960", "#5b4fa0", "#d0583a", "#3b7dd8", "#888"],
                    density=1.25),
    "kestrelpro": dict(bg="#f6eee2", paper="#fffdf9", ink="#3c3049", muted="#6c6175", accent="#007087",
                       ring="#a73d83", line="#e6dccd", radius=22, nav="top", head="fredoka", body=NOTO, body_b=NOTO_B,
                       hero="#2a2033", colors=TRI, density=0.95),
    "tern": dict(bg="#f4f6fa", paper="#ffffff", ink="#1f2937", muted="#6b7280", accent="#3b82f6", ring="#3b82f6",
                 line="#e5e7eb", radius=6, nav="top", head="sans_b", body=DJ, body_b=DJ_B, hero=None,
                 colors=["#3b82f6", "#10b981", "#f59e0b", "#ef4444", "#8b5cf6", "#14b8a6", "#64748b", "#ec4899"],
                 density=1.1),
    "localmoe": dict(bg="#ffffff", paper="#ffffff", ink="#000000", muted="#555555", accent="#0000ee", ring="#0000ee",
                     line="#999999", radius=0, nav="links", head="serif_b", body=SERIF, body_b=SERIF_B, hero=None,
                     colors=["#0000ee", "#cc0000", "#008800", "#aa00aa", "#cc8800", "#008888", "#444", "#888"],
                     density=1.2),
    "heron": dict(bg="#f7f1e8", paper="#fffdf9", ink="#3c3049", muted="#6c6175", accent="#1d4753", ring="#a73d83",
                  line="#e6dccd", radius=12, nav="side", head="fredoka", body=NOTO, body_b=NOTO_B, hero=None,
                  colors=["#1d4753", "#ee5496", "#b586e7", "#15bde0", "#945e06", "#047960", "#a73d83", "#5cbdd1"],
                  density=1.05),
    "lark": dict(bg="#18141c", paper="#262029", ink="#f6eee2", muted="#b9adc0", accent="#5cbdd1", ring="#f2a6dc",
                 line="#3a3140", radius=14, nav="top", head="fredoka", body=NOTO, body_b=NOTO_B, hero=None,
                 colors=["#5cbdd1", "#f2a6dc", "#c9a8f0", "#91f1be", "#f4cc7e", "#15bde0", "#ee5496", "#b586e7"],
                 density=1.1),
}

_FONTS = {}


def font(kind, size, st=None):
    key = (kind, size, st["head"] if st else None, st["body"] if st else None)
    if key in _FONTS:
        return _FONTS[key]
    if kind == "head":
        h = st["head"]
        if h == "fredoka":
            f = ImageFont.truetype(BRAND_FONT, size)
            f.set_variation_by_axes([560])
        elif h == "sans_b":
            f = ImageFont.truetype(DJ_B, size)
        else:
            f = ImageFont.truetype(SERIF_B, size)
    elif kind == "body":
        f = ImageFont.truetype(st["body"], size)
    elif kind == "bold":
        f = ImageFont.truetype(st["body_b"], size)
    else:
        f = ImageFont.truetype(MONO, size)
    _FONTS[key] = f
    return f


def rgb(h):
    h = h.lstrip("#")
    if len(h) == 3:
        h = "".join(c * 2 for c in h)
    return tuple(int(h[i:i + 2], 16) for i in (0, 2, 4))


def card(d, box, st, fill=None):
    if st["radius"]:
        d.rounded_rectangle(box, radius=st["radius"], fill=fill or st["paper"], outline=st["line"])
    else:
        d.rectangle(box, fill=fill or st["paper"], outline=st["line"])


def short(name):
    return name.replace("omp + ", "")


# ---------------------------------------------------------------- page chrome

def chrome(d, W, st, active, stage):
    """Navigation; returns (x0, y0) where the content starts."""
    links = ["Leaderboard", "Charts", "Tasks", "Arena", "Methodology"]
    if st["nav"] == "side" and stage >= 0.35:
        d.rectangle([0, 0, 190, 4000], fill=st["paper"])
        d.line([190, 0, 190, 4000], fill=st["line"])
        d.text((26, 26), "lmark", font=font("head", 30, st), fill=st["ink"])
        d.text((26, 64), "benchmark for coding agents", font=font("body", 11, st), fill=st["muted"])
        for i, l in enumerate(links):
            y = 112 + i * 40
            if l == active:
                d.rounded_rectangle([14, y - 8, 176, y + 24], radius=10, fill=st["accent"])
                d.text((28, y - 2), l, font=font("bold", 15, st), fill=st["bg"])
            else:
                d.text((28, y - 2), l, font=font("body", 15, st), fill=st["ink"])
        return 214, 24
    if st["nav"] == "links" or stage < 0.35:
        f = font("body", 15, st) if stage >= 0.35 else ImageFont.truetype(SERIF, 15)
        d.text((16, 12), "lmark viewer", font=ImageFont.truetype(SERIF_B, 24), fill="#000")
        x = 16
        for l in links:
            d.text((x, 46), l, font=f, fill="#0000ee")
            w = d.textlength(l, font=f)
            d.line([x, 64, x + w, 64], fill="#0000ee")
            x += w + 16
        return 16, 84
    top = 64
    if st["hero"]:
        d.rectangle([0, 0, W, top], fill=st["hero"])
        ink = "#f6eee2"
    else:
        d.rectangle([0, 0, W, top], fill=st["paper"])
        d.line([0, top, W, top], fill=st["line"])
        ink = st["ink"]
    d.text((28, 14), "lmark", font=font("head", 28, st), fill=ink)
    x = 170
    for l in links:
        f = font("bold" if l == active else "body", 14, st)
        d.text((x, 23), l, font=f, fill=st["accent"] if (l == active and not st["hero"]) else ink)
        if l == active:
            w = d.textlength(l, font=f)
            d.line([x, 44, x + w, 44], fill=st["ring"] if st["hero"] else st["accent"], width=2)
        x += d.textlength(l, font=f) + 26
    d.text((W - 150, 23), "spec lmark/0.1", font=font("body", 12, st), fill=ink)
    return 28, top + 24


# ---------------------------------------------------------------- pages

def page_leaderboard(W, st, board, stage, broken=False):
    H = 1500
    im = Image.new("RGB", (W, H), st["bg"] if stage >= 0.35 else "#ffffff")
    d = ImageDraw.Draw(im)
    x0, y = chrome(d, W, st, "Leaderboard", stage)
    if stage < 0.35:  # unstyled: a raw list
        f = ImageFont.truetype(SERIF, 14)
        d.text((16, y), "Leaderboard", font=ImageFont.truetype(SERIF_B, 20), fill="#000")
        y += 34
        for task, rows in board.items():
            d.text((16, y), task, font=ImageFont.truetype(SERIF_B, 15), fill="#000")
            y += 22
            for r in rows:
                d.text((28, y), f"{r['system']}  {r['score']:.1f}  ${r['cost']:.2f}  {r['passed']}/{r['runs']}",
                       font=f, fill="#000")
                y += 20
            y += 10
        return im
    d.text((x0, y), "Leaderboard", font=font("head", 34, st), fill=st["ink"])
    d.text((x0, y + 46), "Systems ranked by lmark score. Bars show the 95% interval; faded rows are provisional.",
           font=font("body", 13, st), fill=st["muted"])
    y += 82
    chips = ["All tasks", "01-viewer", "02-game", "Harness: omp", "Family: all"]
    cx = x0
    for i, c in enumerate(chips):
        f = font("body", 12, st)
        w = d.textlength(c, font=f) + 24
        if i == 1:
            d.rounded_rectangle([cx, y, cx + w, y + 28], radius=14 if st["radius"] else 0, fill=st["accent"])
            d.text((cx + 12, y + 6), c, font=f, fill=st["paper"])
        else:
            d.rounded_rectangle([cx, y, cx + w, y + 28], radius=14 if st["radius"] else 0, outline=st["line"],
                                fill=st["paper"])
            d.text((cx + 12, y + 6), c, font=f, fill=st["ink"])
        cx += w + 8
    y += 46
    for task, rows in board.items():
        rh = int(46 / st["density"])
        h = 56 + rh * len(rows)
        card(d, [x0, y, W - 24, y + h], st)
        d.text((x0 + 18, y + 14), f"Task {task}", font=font("head", 18, st), fill=st["ink"])
        cols = [(x0 + 18, "#"), (x0 + 48, "System"), (x0 + 330, "Score"), (x0 + 560, "Layers"),
                (x0 + 700, "Cost"), (x0 + 780, "Gate")]
        for cx_, lab in cols:
            if cx_ < W - 40:
                d.text((cx_, y + 40), lab, font=font("bold", 11, st), fill=st["muted"])
        ry = y + 58
        for i, r in enumerate(rows):
            if broken and i >= 2:
                break
            d.text((x0 + 18, ry + 8), str(i + 1), font=font("bold", 14, st), fill=st["ink"])
            d.text((x0 + 48, ry + 8), short(r["system"])[:30], font=font("body", 14, st), fill=st["ink"])
            sc = r["score"]
            d.text((x0 + 330, ry + 6), f"{sc:.0f}", font=font("bold", 16, st), fill=st["ink"])
            bx = x0 + 382
            scale = 160 / 1400
            d.line([bx + r["lo"] * scale, ry + 16, bx + r["hi"] * scale, ry + 16], fill=st["muted"], width=2)
            d.ellipse([bx + sc * scale - 4, ry + 12, bx + sc * scale + 4, ry + 20], fill=st["accent"])
            if stage >= 0.6:
                for k in range(6):
                    hh = 6 + ((zlib.crc32(f"{r['system']}|{k}".encode()) % 100) / 100) * 18 * (sc / 1200)
                    d.rectangle([x0 + 560 + k * 14, ry + 26 - hh, x0 + 570 + k * 14, ry + 26],
                                fill=st["colors"][k % len(st["colors"])])
            if x0 + 700 < W - 60:
                d.text((x0 + 700, ry + 8), f"${r['cost']:.2f}", font=font("body", 13, st), fill=st["ink"])
            if x0 + 780 < W - 60:
                ok = r["passed"] == r["runs"]
                d.text((x0 + 780, ry + 8), f"{r['passed']}/{r['runs']}", font=font("body", 13, st),
                       fill=st["accent"] if ok else "#b4462f")
            d.line([x0 + 18, ry + rh - 4, W - 42, ry + rh - 4], fill=st["line"])
            ry += rh
        y += h + 24
    if broken:
        d.rectangle([x0, y - 10, W - 24, H], fill=st["bg"])
    return im


def page_charts(W, st, board, stage):
    H = 1100
    im = Image.new("RGB", (W, H), st["bg"])
    d = ImageDraw.Draw(im)
    x0, y = chrome(d, W, st, "Charts", stage)
    d.text((x0, y), "Score against cost", font=font("head", 30, st), fill=st["ink"])
    d.text((x0, y + 42), "01-viewer, mean per system; the line joins the systems no other beats on both.",
           font=font("body", 13, st), fill=st["muted"])
    y += 76
    for ti, (task, rows) in enumerate(board.items()):
        bw, bh = W - x0 - 30, 420
        card(d, [x0, y, x0 + bw, y + bh], st)
        px0, py0, px1, py1 = x0 + 60, y + 30, x0 + bw - 30, y + bh - 50
        for g in range(5):
            gy = py1 - (py1 - py0) * g / 4
            d.line([px0, gy, px1, gy], fill=st["line"])
            d.text((px0 - 44, gy - 8), f"{g * 350}", font=font("body", 11, st), fill=st["muted"])
        costs = [max(r["cost"], 0.05) for r in rows]
        lo, hi = math.log10(0.05), math.log10(max(costs) * 1.6)

        def X(c):
            return px0 + (math.log10(max(c, 0.05)) - lo) / (hi - lo) * (px1 - px0)

        def Y(s):
            return py1 - s / 1400 * (py1 - py0)
        for v in (0.1, 1, 10, 100):
            if lo <= math.log10(v) <= hi:
                d.text((X(v) - 10, py1 + 8), f"${v:g}", font=font("body", 11, st), fill=st["muted"])
        pts = sorted(rows, key=lambda r: r["cost"])
        best, front = -1, []
        for r in pts:
            if r["score"] > best:
                front.append(r)
                best = r["score"]
        if stage >= 0.7:
            path = []
            for r in front:
                if path:
                    path.append((X(r["cost"]), path[-1][1]))
                path.append((X(r["cost"]), Y(r["score"])))
            d.line(path, fill=st["ring"], width=2)
        for i, r in enumerate(rows):
            c = st["colors"][i % len(st["colors"])]
            cx, cy = X(r["cost"]), Y(r["score"])
            d.ellipse([cx - 7, cy - 7, cx + 7, cy + 7], fill=c, outline=st["paper"], width=2)
            d.text((cx + 10, cy - 18), short(r["system"])[:22], font=font("body", 11, st), fill=st["ink"])
        d.text((px0, y + bh - 28), f"Task {task}: cost per run (log scale)", font=font("body", 12, st),
               fill=st["muted"])
        y += bh + 24
    return im


def video_box(im, box, t, storm, seed):
    x0, y0, x1, y1 = [int(v) for v in box]
    w, h = x1 - x0, y1 - y0
    frame = G.render(t, storm, w, h, "aurora" if seed % 2 else "kestrelpro", 1.0, seed)
    im.paste(frame, (x0, y0))


def page_run(W, st, board, stage, info):
    H = 1500
    im = Image.new("RGB", (W, H), st["bg"])
    d = ImageDraw.Draw(im)
    x0, y = chrome(d, W, st, "Leaderboard", stage)
    d.text((x0, y), "  /  ".join(info["run"].split("/")[:2]) + f"  /  run {info['run'].split('/')[2]}",
           font=font("body", 12, st), fill=st["muted"])
    d.text((x0, y + 20), info["display"], font=font("head", 26, st), fill=st["ink"])
    y += 64
    vw = int((W - x0 - 30) * 0.64)
    vh = int(vw * 9 / 16)
    video_box(im, [x0, y, x0 + vw, y + vh], 54, 0.56, 1)
    d.polygon([(x0 + 18, y + vh - 34), (x0 + 18, y + vh - 14), (x0 + 36, y + vh - 24)], fill="#ffffff")
    d.rectangle([x0 + 46, y + vh - 26, x0 + vw - 18, y + vh - 22], fill="#ffffff80")
    d.rectangle([x0 + 46, y + vh - 26, x0 + 46 + (vw - 64) * 0.56, y + vh - 22], fill=st["ring"])
    sx = x0 + vw + 20
    card(d, [sx, y, W - 24, y + vh], st)
    d.text((sx + 18, y + 16), "lmark score", font=font("body", 13, st), fill=st["muted"])
    d.text((sx + 18, y + 34), f"{info['lmark']}", font=font("head", 54, st), fill=st["ink"])
    lo, hi = info["interval"]
    d.text((sx + 18, y + 100), f"95%: {lo:.0f} to {hi:.0f}", font=font("body", 12, st), fill=st["muted"])
    layers = [(n_, min(1.0, info["layers"][k_] / 1500)) for n_, k_ in
              (("Judge", "judge"), ("Arena", "arena"), ("Probes", "probes"), ("Efficiency", "efficiency"),
               ("Performance", "performance"), ("Self-use", "self_use"))]
    for i, (name, v) in enumerate(layers):
        ly = y + 132 + i * 26
        d.text((sx + 18, ly), name, font=font("body", 12, st), fill=st["ink"])
        bw = (W - 24 - sx - 130)
        d.rounded_rectangle([sx + 108, ly + 4, sx + 108 + bw, ly + 14], radius=5 if st["radius"] else 0,
                            fill=st["line"])
        d.rounded_rectangle([sx + 108, ly + 4, sx + 108 + bw * v, ly + 14], radius=5 if st["radius"] else 0,
                            fill=st["colors"][i % len(st["colors"])])
    y += vh + 24
    if stage >= 0.55:
        card(d, [x0, y, W - 24, y + 70], st)
        d.ellipse([x0 + 18, y + 24, x0 + 40, y + 46], fill="#04ae84")
        d.text((x0 + 52, y + 14), "Gate passed", font=font("bold", 15, st), fill=st["ink"])
        d.text((x0 + 52, y + 38), info["gate_line"],
               font=font("body", 12, st), fill=st["muted"])
        y += 90
        ch = 230
        card(d, [x0, y, W - 24, y + ch], st)
        d.text((x0 + 18, y + 14), "Frame time across the scored pass", font=font("head", 17, st), fill=st["ink"])
        px0, px1, py0, py1 = x0 + 50, W - 50, y + 50, y + ch - 30
        budget = py1 - (16.7 / 60) * (py1 - py0)
        d.line([px0, budget, px1, budget], fill=st["ring"], width=1)
        d.text((px1 - 70, budget - 16), "16.7 ms", font=font("body", 11, st), fill=st["ring"])
        fm = info["frame_ms"]
        pts = [(px0 + (px1 - px0) * i / (len(fm) - 1), py1 - min(ft, 60) / 60 * (py1 - py0)) for i, ft in enumerate(fm)]
        d.line(pts, fill=st["accent"], width=2)
        for lv in range(8):
            xx = px0 + (px1 - px0) * lv / 8
            d.line([xx, py0, xx, py1], fill=st["line"])
            d.text((xx + 4, py1 + 6), f"L{lv + 1}", font=font("body", 10, st), fill=st["muted"])
        y += ch + 24
        card(d, [x0, y, W - 24, y + 150], st)
        d.text((x0 + 18, y + 14), "Process", font=font("head", 17, st), fill=st["ink"])
        figs = info["figs"]
        for i, (k, v) in enumerate(figs):
            fx = x0 + 18 + (i % 3) * ((W - x0 - 60) / 3)
            fy = y + 48 + (i // 3) * 48
            d.text((fx, fy), k, font=font("body", 12, st), fill=st["muted"])
            d.text((fx, fy + 16), v, font=font("bold", 16, st), fill=st["ink"])
    return im


def page_compare(W, st, board, stage):
    H = 1100
    im = Image.new("RGB", (W, H), st["bg"])
    d = ImageDraw.Draw(im)
    x0, y = chrome(d, W, st, "Leaderboard", stage)
    d.text((x0, y), "Compare three runs", font=font("head", 28, st), fill=st["ink"])
    y += 50
    n = 3
    gap = 14
    tw = int((W - x0 - 24 - gap * (n - 1)) / n)
    th = int(tw * 9 / 16)
    for i in range(n):
        tx = x0 + i * (tw + gap)
        video_box(im, [tx, y, tx + tw, y + th], 40 + i * 0.1, 0.4, i + 2)
        d.rectangle([tx, y + th, tx + tw, y + th + 26], fill=st["paper"])
        d.text((tx + 8, y + th + 5), short(board["02-game"][i]["system"])[:26], font=font("body", 12, st),
               fill=st["ink"])
    wx = x0 + tw * 0.55
    d.line([wx, y, wx, y + th], fill="#ffffff", width=2)
    d.ellipse([wx - 9, y + th / 2 - 9, wx + 9, y + th / 2 + 9], fill="#ffffff", outline=st["accent"], width=2)
    y += th + 50
    ch = 260
    card(d, [x0, y, W - 24, y + ch], st)
    d.text((x0 + 18, y + 14), "Frame time, overlaid", font=font("head", 17, st), fill=st["ink"])
    px0, px1, py0, py1 = x0 + 40, W - 50, y + 48, y + ch - 24
    for k in range(3):
        base = (178, 152, 164)[k]
        dec = (0.735, 0.74, 0.72)[k]
        pts = [(px0 + (px1 - px0) * i / 159,
                py1 - min(1000 / (base * dec ** (i // 20)) * (1 + 0.05 * math.sin(i * (1.3 + k))), 60) / 60 * (py1 - py0))
               for i in range(160)]
        d.line(pts, fill=st["colors"][k], width=2)
    y += ch + 24
    card(d, [x0, y, W - 24, y + 200], st)
    d.text((x0 + 18, y + 14), "Layers", font=font("head", 17, st), fill=st["ink"])
    for li, name in enumerate(["Judge", "Arena", "Probes", "Efficiency", "Performance", "Self-use"]):
        gx = x0 + 30 + li * ((W - x0 - 80) / 6)
        for k in range(3):
            hh = 40 + ((li * 7 + k * 13) % 9) * 11
            d.rectangle([gx + k * 16, y + 170 - hh, gx + k * 16 + 12, y + 170], fill=st["colors"][k])
        d.text((gx, y + 176), name, font=font("body", 11, st), fill=st["muted"])
    return im


def page_arena(W, st, board, stage):
    H = 900
    im = Image.new("RGB", (W, H), st["bg"])
    d = ImageDraw.Draw(im)
    x0, y = chrome(d, W, st, "Arena", stage)
    d.text((x0, y), "Which one is better?", font=font("head", 30, st), fill=st["ink"])
    d.text((x0, y + 42), "Watch both for at least 30 seconds. Who made them is shown after you vote.",
           font=font("body", 13, st), fill=st["muted"])
    y += 80
    gap = 18
    tw = int((W - x0 - 24 - gap) / 2)
    th = int(tw * 9 / 16)
    for i, lab in enumerate("AB"):
        tx = x0 + i * (tw + gap)
        video_box(im, [tx, y, tx + tw, y + th], 30 + 20 * i, 0.3 + 0.2 * i, 7 + i)
        d.rounded_rectangle([tx + 10, y + 10, tx + 40, y + 40], radius=8 if st["radius"] else 0, fill=st["paper"])
        d.text((tx + 19, y + 14), lab, font=font("head", 18, st), fill=st["ink"])
        d.rectangle([tx, y + th + 6, tx + tw, y + th + 12], fill=st["line"])
        d.rectangle([tx, y + th + 6, tx + tw * (0.9 if i == 0 else 0.7), y + th + 12], fill=st["accent"])
    y += th + 40
    btns = ["A is better", "Tie", "Both bad", "B is better"]
    bw = (W - x0 - 24 - 3 * 12) / 4
    for i, b in enumerate(btns):
        bx = x0 + i * (bw + 12)
        filled = i in (0, 3)
        if st["radius"]:
            d.rounded_rectangle([bx, y, bx + bw, y + 48], radius=min(24, st["radius"] + 8),
                                fill=st["accent"] if filled else st["paper"], outline=st["line"])
        else:
            d.rectangle([bx, y, bx + bw, y + 48], fill="#eeeeee", outline="#777")
        f = font("bold", 15, st)
        d.text((bx + bw / 2 - d.textlength(b, font=f) / 2, y + 13), b, font=f,
               fill=st["paper"] if filled else st["ink"])
    return im


def scaffold_page(W, H, stack):
    im = Image.new("RGB", (W, H), "#242424" if stack in ("kestrelpro", "tern", "aurora", "heron", "lark") else "#ffffff")
    d = ImageDraw.Draw(im)
    dark = stack in ("kestrelpro", "tern", "aurora", "heron", "lark")
    ink = "#e8e8e8" if dark else "#111"
    title = {"aurora": "Vite + Preact", "kestrelpro": "Vite + React", "tern": "Vite + React", "heron": "Vite + Vue",
             "lark": "Vite + TypeScript", "sable": "Welcome to Astro", "kestrel": "Welcome to SvelteKit",
             "localmoe": "lmark"}[stack]
    f = ImageFont.truetype(DJ_B, 38)
    d.text((W / 2 - d.textlength(title, font=f) / 2, H * 0.4), title, font=f, fill=ink)
    if dark:
        d.rounded_rectangle([W / 2 - 70, H * 0.56, W / 2 + 70, H * 0.56 + 40], radius=8, fill="#1a1a1a")
        d.text((W / 2 - 46, H * 0.56 + 10), "count is 0", font=ImageFont.truetype(DJ, 16), fill=ink)
    return im


def error_overlay(W, H, st, msg):
    im = Image.new("RGB", (W, H), "#1b1b1f")
    d = ImageDraw.Draw(im)
    d.rectangle([40, 40, W - 40, H - 40], fill="#2a1f24", outline="#e0525a", width=2)
    d.text((64, 64), "[plugin:vite] Internal server error", font=ImageFont.truetype(MONO, 15), fill="#ff6b6b")
    y = 100
    for line in msg.splitlines():
        d.text((64, y), line, font=ImageFont.truetype(MONO, 13), fill="#f0e0e6")
        y += 20
    return im


PAGES = {"leaderboard": page_leaderboard, "charts": page_charts, "compare": page_compare, "arena": page_arena}


def render_page(view, W, st_key, board, stage=1.0, info=None, fallback_type=False):
    st = STYLES[st_key]
    if fallback_type:  # web fonts blocked: the browser falls back to its default sans
        st = dict(st, head="sans_b", body=DJ, body_b=DJ_B)
    if view == "run":
        return page_run(W, st, board, stage, info)
    if view == "broken":
        return page_leaderboard(W, st, board, stage, broken=True)
    return PAGES[view](W, st, board, stage)


def timelapse_frame(stack, board, stage, passed, rng_i, info):
    """A 960x540 view of the site as it was at a snapshot."""
    W, H = 960, 540
    if stage < 0.12:
        return scaffold_page(W, H, stack)
    if not passed and stage < 0.95:
        msgs = ["src/lib/bt.ts:42:17: ERROR: Expected \";\" but found \"theta\"",
                "Failed to resolve import \"./charts/Scatter\" from \"src/pages/Charts.tsx\"",
                "TypeError: Cannot read properties of undefined (reading 'by_layer')"]
        return error_overlay(W, H, STYLES[stack], msgs[(rng_i // 3) % len(msgs)])
    view = "leaderboard" if stage < 0.55 else ("charts" if stage < 0.75 else ("run" if stage < 0.9 else "leaderboard"))
    page = render_page(view, W, stack, board, stage, info)
    return page.crop((0, 0, W, H))
