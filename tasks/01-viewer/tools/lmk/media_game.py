"""Procedural dusk-sea frames for the 02-game fixtures (numpy + PIL).

render(t, storm, W, H, style, stage) draws one frame: a dusk sky with a low sun, a storm front
rolling in from the left (clouds, darkening, rain, lightning), a sea shaded from an analytic
wave field (fresnel sky reflection, sun glitter, foam), a sailing boat and a HUD. `stage`
(0..1) drops features to show an output that is still being built (for time-lapse frames).
"""

import math
import textwrap

import numpy as np
from PIL import Image, ImageDraw, ImageFont

FONT = "/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf"
FONT_B = "/usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf"
MONO = "/usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf"

STYLES = {
    "kestrelpro": dict(detail=1.0, clouds=1.0, foam=1.0, glitter=1.0, haze=0.35, warm=1.0, lightning=True, hud="full",
                       facets=0, rain=1.0, boat="sloop"),
    "sable": dict(detail=0.95, clouds=0.9, foam=0.8, glitter=0.9, haze=0.6, warm=1.12, lightning=True, hud="minimal",
                  facets=0, rain=0.9, boat="sloop"),
    "aurora": dict(detail=0.9, clouds=0.85, foam=0.9, glitter=1.1, haze=0.3, warm=0.95, lightning=True, hud="full",
                   facets=0, rain=0.8, boat="cutter"),
    "kestrel": dict(detail=0.6, clouds=0.6, foam=0.4, glitter=0.7, haze=0.2, warm=0.9, lightning=False, hud="basic",
                    facets=0, rain=0.6, boat="dinghy", deep=(10, 38, 50)),
    "tern": dict(detail=0.55, clouds=0.5, foam=0.3, glitter=0.6, haze=0.15, warm=0.85, lightning=False, hud="basic",
                 facets=0, rain=0.5, boat="dinghy"),
    "localmoe": dict(detail=0.45, clouds=0.35, foam=0.0, glitter=0.4, haze=0.0, warm=0.8, lightning=False, hud="debug",
                     facets=10, rain=0.4, boat="dinghy", deep=(26, 70, 120), refl=0.45),
    "heron": dict(detail=0.62, clouds=0.55, foam=0.45, glitter=0.75, haze=0.25, warm=1.05, lightning=False,
                  hud="basic", facets=0, rain=0.55, boat="dinghy"),
    "lark": dict(detail=0.58, clouds=0.5, foam=0.35, glitter=0.7, haze=0.2, warm=0.92, lightning=True, hud="minimal",
                 facets=0, rain=0.7, boat="sloop"),
}

_NOISE = None


def noise_tex():
    """Tileable fBm value noise, 512 x 512, values 0..1."""
    global _NOISE
    if _NOISE is None:
        rng = np.random.default_rng(1234)
        acc = np.zeros((512, 512), np.float32)
        amp, tot = 1.0, 0.0
        for octave in range(6):
            n = 4 * 2 ** octave
            g = rng.random((n, n)).astype(np.float32)
            idx = np.arange(512) * n / 512.0
            i0 = np.floor(idx).astype(int)
            f = idx - i0
            f = f * f * (3 - 2 * f)
            i1 = (i0 + 1) % n
            rows = g[i0][:, i0] * (1 - f)[None, :] + g[i0][:, i1] * f[None, :]
            rows2 = g[i1][:, i0] * (1 - f)[None, :] + g[i1][:, i1] * f[None, :]
            layer = rows * (1 - f)[:, None] + rows2 * f[:, None]
            acc += amp * layer
            tot += amp
            amp *= 0.55
        acc /= tot
        acc = (acc - acc.min()) / (acc.max() - acc.min())
        _NOISE = acc
    return _NOISE


def sample(tex, u, v):
    """Nearest sample of the tileable texture at (u, v) in texels."""
    return tex[(v.astype(np.int64)) % 512, (u.astype(np.int64)) % 512]


def smooth(e0, e1, x):
    t = np.clip((x - e0) / (e1 - e0), 0, 1)
    return t * t * (3 - 2 * t)


def mix(a, b, t):
    return a + (b - a) * t[..., None]


def render(t, storm, W, H, style_key, stage=1.0, seed=0):
    st = STYLES[style_key]
    tex = noise_tex()
    ys, xs = np.mgrid[0:H, 0:W].astype(np.float32)
    bob = math.sin(t * 0.9) * 0.004 * H * (1 + 2 * storm)
    hy = 0.43 * H + bob
    img = np.zeros((H, W, 3), np.float32)

    if stage < 0.12:  # device up, nothing drawn yet
        im = Image.new("RGB", (W, H), (6, 6, 10))
        d = ImageDraw.Draw(im)
        f = ImageFont.truetype(MONO, max(11, H // 34))
        d.text((W * 0.04, H * 0.06), "WebGPU adapter ready\ncanvas 1920 x 1080, preferred format bgra8unorm",
                fill=(150, 220, 150), font=f)
        return im

    # ---------------- sky
    sky_mask = ys < hy
    v = np.clip(ys / max(hy, 1), 0, 1)
    warm = st["warm"]
    zen = np.array([22, 26, 66], np.float32)
    mid = np.array([104, 58, 112], np.float32)
    hor = np.array([min(255, 246 * warm), 146 * warm, 78], np.float32)
    sky = mix(np.broadcast_to(zen, (H, W, 3)), np.broadcast_to(mid, (H, W, 3)), smooth(0.0, 0.65, v))
    sky = mix(sky, np.broadcast_to(hor, (H, W, 3)), smooth(0.55, 1.0, v))
    if stage < 0.4:  # plain gradient before the dusk pass
        sky = mix(np.broadcast_to(np.array([70, 110, 170], np.float32), (H, W, 3)),
                  np.broadcast_to(np.array([170, 190, 210], np.float32), (H, W, 3)), v)
    sx, sy = 0.7 * W, hy - 0.055 * H
    d2 = ((xs - sx) ** 2 + ((ys - sy) * 1.15) ** 2) / (H * H)
    storm_front = np.clip(storm * 1.25 - xs / W * 0.7 + 0.1, 0, 1) * smooth(0, 0.25, np.array(storm, np.float32))
    if stage >= 0.4:
        glow = np.exp(-d2 / 0.012) * 0.9 + np.exp(-d2 / 0.0012) * 0.6
        sky += (glow * (1 - 0.8 * storm_front))[..., None] * np.array([255, 170, 90], np.float32)
        disc = d2 < (0.028 ** 2)
        k_disc = (0.8 * (1 - storm_front[disc]) ** 2)[:, None]
        sky[disc] = sky[disc] * (1 - k_disc) + np.array([255, 230, 180], np.float32) * k_disc
    # clouds
    if stage >= 0.7 or (stage >= 0.4 and st["clouds"] > 0.8):
        cover = 0.12 + 0.75 * storm_front * st["clouds"] + 0.05
        u = xs * (900.0 / W) + t * 6.0
        vv = ys * (1400.0 / H) + 30
        n = sample(tex, u, vv) * 0.65 + sample(tex, u * 2.1 + 77, vv * 2.1) * 0.35 * st["detail"]
        dens = np.clip((n - (1 - cover)) * 3.2, 0, 1) * smooth(hy + 2, hy - 0.08 * H, ys)
        lit = np.array([250, 160, 110], np.float32) * (1 - storm_front[..., None]) + \
            np.array([58, 56, 72], np.float32) * storm_front[..., None]
        shade = np.array([40, 34, 58], np.float32)
        ccol = lit * (1 - n[..., None] * 0.6) + shade * (n[..., None] * 0.6)
        sky = sky * (1 - dens[..., None] * 0.92) + ccol * dens[..., None] * 0.92
        sky *= (1 - 0.55 * storm_front * storm)[..., None]
    img[sky_mask] = sky[sky_mask]

    # ---------------- sea
    sea = ~sky_mask
    dy = np.maximum(ys - hy, 0.5)
    z = (0.12 * H) / dy * 10.0             # depth along the view
    wx = (xs - W / 2) * z / (0.5 * W) * 6.0  # world x
    amp = (0.35 + 2.2 * storm) * (1.0 if stage >= 0.25 else 0.0)
    sxs = np.zeros_like(xs)
    szs = np.zeros_like(xs)
    comps = [(1.0, 0.0, 0.9, 1.0), (0.7, 0.7, 1.6, 0.55), (-0.5, 0.86, 2.7, 0.33), (0.2, -0.98, 4.1, 0.2),
             (0.9, 0.43, 6.5, 0.12), (-0.8, 0.6, 9.8, 0.07)]
    ncomp = 3 + int(round(3 * st["detail"]))
    for i, (dx, dz, k, a) in enumerate(comps[:ncomp]):
        ph = k * (dx * wx + dz * z * 3.0) - (1.2 + 0.4 * i) * math.sqrt(k) * t + i * 1.7
        fade = np.exp(-(k * z) / 40.0)  # distant high frequencies fade instead of aliasing
        c = np.cos(ph) * a * k * amp * fade
        sxs += c * dx
        szs += c * dz
    if st["facets"]:
        q = st["facets"] / 10.0
        sxs = np.round(sxs * 2 / q) * q / 2
        szs = np.round(szs * 2 / q) * q / 2
    slope = np.sqrt(sxs ** 2 + szs ** 2)
    ny = 1.0 / np.sqrt(1 + 0.04 * slope ** 2)
    near = smooth(0, 0.6 * H, ys - hy)  # 0 at the horizon, 1 near the camera
    fres = np.clip((1 - ny) * 3 + (1 - near) ** 2 * 0.85, 0, 1)
    deep = np.array(st.get("deep", (8, 26, 44)), np.float32) * (1 - 0.35 * storm)
    if stage < 0.4:
        deep = np.array([30, 70, 120], np.float32)
    refl_v = np.clip(1 - (ys - hy) / (0.9 * H), 0, 1)
    refl = mix(np.broadcast_to(mid, (H, W, 3)), np.broadcast_to(hor, (H, W, 3)), smooth(0.3, 1.0, refl_v))
    refl *= (1 - 0.6 * storm_front * storm)[..., None]
    water = deep * (1 - fres[..., None]) + refl * fres[..., None] * 0.9 * st.get("refl", 1.0)
    water += (np.tanh(sxs * 0.5) * (18 + 10 * storm))[..., None] * np.array([0.6, 0.8, 1.0], np.float32)
    grey = np.array([70, 74, 84], np.float32)
    water = water * (1 - 0.45 * storm) + grey * 0.45 * storm * (0.6 + 0.4 * near[..., None])
    if stage >= 0.4:
        col = np.exp(-((xs - sx) / (W * (0.035 + 0.06 * (1 - near) ** 0.5 + 0.03 * near))) ** 2)
        spark = np.clip(np.tanh((sxs * 0.9 + szs * 0.4) * 0.35) * 0.6 + 0.25, 0, 1) ** 3
        gl = col * spark * st["glitter"] * (1 - 0.9 * storm_front) * 330
        water += gl[..., None] * np.array([1.0, 0.8, 0.55], np.float32)
        haze = (1 - near) ** 6 * st["haze"]
        water = water * (1 - haze[..., None]) + np.broadcast_to(hor * 0.8, (H, W, 3)) * haze[..., None]
    if st["foam"] > 0 and stage >= 0.55:
        foam = np.clip((slope - (5.5 - 2.5 * storm)) * 0.25, 0, 0.7) * st["foam"] * storm * near
        water = water * (1 - foam[..., None]) + np.array([210, 215, 220], np.float32) * foam[..., None]
    img[sea] = water[sea]

    # lightning flash
    flash = 0.0
    if st["lightning"] and storm > 0.72 and stage >= 0.85:
        ph = (t * 0.37 + seed * 0.13) % 1.0
        if ph < 0.05:
            flash = 1 - ph / 0.05
            img += flash * 70 * smooth(hy + 0.1 * H, 0, ys)[..., None]
    # vignette and grade
    vig = 1 - 0.35 * (((xs - W / 2) / W) ** 2 + ((ys - H / 2) / H) ** 2) * 2.2
    img *= vig[..., None]
    img = np.clip(img, 0, 255).astype(np.uint8)
    im = Image.fromarray(img, "RGB")
    d = ImageDraw.Draw(im, "RGBA")

    if flash > 0.3:
        bx = W * (0.12 + 0.2 * ((seed * 7919) % 100) / 100)
        pts = [(bx, 0)]
        rr = np.random.default_rng(int(t * 10) + seed)
        y = 0
        while y < hy - 4:
            y += H * 0.04
            pts.append((pts[-1][0] + rr.normal(0, W * 0.012), min(y, hy - 2)))
        d.line(pts, fill=(235, 235, 255, int(230 * flash)), width=max(1, W // 400))

    # boat
    if stage >= 0.55:
        bxp = W * (0.38 + 0.03 * math.sin(t * 0.21))
        byp = hy + 0.30 * H + math.sin(t * 1.7) * 0.012 * H * (1 + storm * 2)
        sc = H / 540.0
        heel = (0.12 + 0.25 * storm) * math.sin(t * 0.8 + 0.4) * 0.6 + 0.12 + 0.2 * storm
        ca, sa = math.cos(heel), math.sin(heel)

        def rot(px, py):
            return (bxp + (px * ca - py * sa) * sc, byp + (px * sa + py * ca) * sc)
        hull_len = {"sloop": 70, "cutter": 80, "dinghy": 52}[st["boat"]]
        hull = [rot(-hull_len, 0), rot(hull_len * 0.9, 0), rot(hull_len * 0.6, 14), rot(-hull_len * 0.8, 12)]
        d.polygon(hull, fill=(28, 22, 30, 255))
        d.line([rot(-hull_len, 0), rot(hull_len * 0.9, 0)], fill=(230, 190, 140, 200), width=max(1, int(2 * sc)))
        mast_h = {"sloop": 120, "cutter": 135, "dinghy": 84}[st["boat"]]
        d.line([rot(0, 0), rot(0, -mast_h)], fill=(40, 30, 36, 255), width=max(1, int(3 * sc)))
        main = [rot(4, -mast_h + 6), rot(4, -8), rot(hull_len * 0.75, -10)]
        d.polygon(main, fill=(236, 214, 190, 245))
        d.line([main[0], main[2]], fill=(255, 196, 140, 180), width=max(1, int(2 * sc)))
        if st["boat"] != "dinghy":
            jib = [rot(-4, -mast_h + 14), rot(-hull_len * 0.85, -4), rot(-6, -6)]
            d.polygon(jib, fill=(214, 196, 180, 235))
        # wake
        for i in range(10):
            wx0 = bxp - (hull_len + 12 * i) * sc
            d.ellipse([wx0 - 9 * sc, byp + 8 * sc, wx0 + 9 * sc, byp + 12 * sc], fill=(220, 220, 225, 60 - 5 * i))
        # buoy
        bx2, by2 = W * 0.84, hy + 0.12 * H
        d.rectangle([bx2 - 3 * sc, by2 - 18 * sc, bx2 + 3 * sc, by2], fill=(230, 80, 40, 255))
        d.ellipse([bx2 - 7 * sc, by2 - 3 * sc, bx2 + 7 * sc, by2 + 3 * sc], fill=(200, 60, 30, 255))

    # rain
    if storm > 0.3 and stage >= 0.85:
        rr = np.random.default_rng(int(t * 24) * 31 + seed)
        n = int((storm - 0.3) * 1700 * st["rain"] * (W * H) / (960 * 540))
        x0 = rr.random(n) * W * 1.1 - W * 0.05
        y0 = rr.random(n) * H
        ln = (8 + rr.random(n) * 14) * H / 540
        alpha = int(70 + 70 * storm)
        for i in range(n):
            d.line([(x0[i], y0[i]), (x0[i] - ln[i] * 0.35, y0[i] + ln[i])], fill=(200, 210, 230, alpha), width=1)

    # HUD
    if stage >= 0.85:
        draw_hud(d, W, H, t, storm, st["hud"])
    return im


def draw_hud(d, W, H, t, storm, kind):
    s = H / 540.0
    f = ImageFont.truetype(FONT_B, int(15 * s))
    fs = ImageFont.truetype(FONT, int(11 * s))
    knots = 5.2 + 2.4 * storm + 0.6 * math.sin(t * 0.4)
    wind = 9 + 22 * storm
    buoy = 1 + min(5, int(t / 16))
    if kind == "full":
        d.rounded_rectangle([16 * s, 14 * s, 214 * s, 74 * s], radius=10 * s, fill=(10, 10, 20, 120))
        d.text((28 * s, 20 * s), f"{knots:4.1f} kn", font=f, fill=(255, 240, 220, 255))
        d.text((28 * s, 44 * s), f"wind {wind:2.0f} kn NE  |  buoy {buoy}/6", font=fs, fill=(230, 220, 210, 230))
        cx, cy, r = W - 50 * s, 50 * s, 28 * s
        d.ellipse([cx - r, cy - r, cx + r, cy + r], outline=(255, 240, 220, 200), width=max(1, int(2 * s)))
        a = -0.6 + 0.4 * storm
        d.line([(cx, cy), (cx + r * 0.85 * math.sin(a), cy - r * 0.85 * math.cos(a))], fill=(255, 140, 90, 255),
               width=max(1, int(3 * s)))
        d.text((cx - 4 * s, cy - r - 14 * s), "N", font=fs, fill=(255, 240, 220, 220))
        bar = W * 0.3
        d.rounded_rectangle([W / 2 - bar / 2, H - 26 * s, W / 2 + bar / 2, H - 18 * s], radius=4 * s,
                            fill=(255, 255, 255, 50))
        d.rounded_rectangle([W / 2 - bar / 2, H - 26 * s, W / 2 - bar / 2 + bar * min(1, t / 96), H - 18 * s],
                            radius=4 * s, fill=(255, 150, 90, 200))
        d.text((W / 2 - bar / 2, H - 42 * s), "storm", font=fs, fill=(255, 240, 220, 200))
    elif kind == "minimal":
        d.text((22 * s, H - 40 * s), f"{knots:3.1f} kn   buoy {buoy} of 6", font=fs, fill=(255, 245, 235, 210))
    elif kind == "basic":
        d.text((12 * s, 10 * s), f"Speed {knots:3.1f} kn  Wind {wind:2.0f} kn  Buoy {buoy}/6", font=fs,
               fill=(255, 255, 255, 255))
    elif kind == "debug":
        fm = ImageFont.truetype(MONO, int(11 * s))
        d.rectangle([0, 0, 150 * s, 34 * s], fill=(0, 0, 0, 160))
        d.text((6 * s, 4 * s), f"three.js r182\n{58 - 30 * storm:4.0f} FPS", font=fm, fill=(0, 255, 0, 255))


def error_frame(W, H, title, body, dark=True):
    im = Image.new("RGB", (W, H), (18, 16, 22) if dark else (250, 250, 250))
    d = ImageDraw.Draw(im)
    s = H / 540.0
    fb = ImageFont.truetype(FONT_B, int(18 * s))
    fm = ImageFont.truetype(MONO, int(12 * s))
    d.rectangle([0, 0, W, 6 * s], fill=(200, 40, 50))
    d.text((32 * s, 34 * s), title, font=fb, fill=(240, 90, 90))
    y = 74 * s
    width = max(40, int((W - 64 * s) / (7.3 * s)))
    for para in body.splitlines():
        for line in textwrap.wrap(para, width, subsequent_indent="  ") or [""]:
            d.text((32 * s, y), line, font=fm, fill=(220, 214, 226) if dark else (40, 40, 40))
            y += 18 * s
    return im


def blank_canvas(W, H, label="Dusk Regatta"):
    im = Image.new("RGB", (W, H), (0, 0, 0))
    d = ImageDraw.Draw(im)
    s = H / 540.0
    d.text((12 * s, 8 * s), label, font=ImageFont.truetype(FONT, int(11 * s)), fill=(60, 60, 64))
    return im
