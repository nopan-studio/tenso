"""Procedural dry-brush ink renderer (numpy + Pillow). Grayscale, built for e-ink."""
import numpy as np
from PIL import Image, ImageDraw, ImageFilter, ImageFont

SS = 2  # supersample

def smooth_noise(n, scale, rng):
    k = max(3, int(scale))
    a = rng.normal(size=n + 4 * k)
    ker = np.hanning(2 * k + 1); ker /= ker.sum()
    a = np.convolve(a, ker, mode="same")[2 * k:2 * k + n]
    a = (a - a.mean()) / (a.std() + 1e-9)
    return a

def bez(pts, n=400):
    pts = np.array(pts, float)
    t = np.linspace(0, 1, n)[:, None]
    m = len(pts) - 1
    from math import comb
    out = sum(comb(m, i) * (1 - t) ** (m - i) * t ** i * pts[i] for i in range(m + 1))
    return out

def arc(cx, cy, r0, r1, a0, a1, n=500):
    a = np.radians(np.linspace(a0, a1, n))
    r = np.linspace(r0, r1, n)
    return np.stack([cx + r * np.cos(a), cy + r * np.sin(a)], 1)

def stroke(canvas, path, width, dry, seed, bristles=110, ink=1.0):
    """canvas: float HxW (ink amount 0..1, SS scale). path Nx2 in final px.
    width/dry: callables of t in [0,1] -> px width / dryness 0..1."""
    rng = np.random.default_rng(seed)
    H, W = canvas.shape
    p = np.array(path) * SS
    n = len(p)
    t = np.linspace(0, 1, n)
    d = np.gradient(p, axis=0)
    d /= (np.linalg.norm(d, axis=1, keepdims=True) + 1e-9)
    nrm = np.stack([-d[:, 1], d[:, 0]], 1)
    w = np.array([width(x) for x in t]) * SS
    dr = np.array([dry(x) for x in t])
    layer = Image.new("L", (W, H), 0)
    dw = ImageDraw.Draw(layer)
    order = rng.permutation(bristles)
    for bi in order:
        u = (bi + rng.uniform(-.4, .4)) / (bristles - 1) * 2 - 1
        edge = abs(u)
        # bristle presence along stroke: smooth noise vs rising dryness threshold
        nz = smooth_noise(n, rng.uniform(6, 22), rng)
        thr = -1.2 + 3.2 * dr + 0.9 * edge * dr
        vis = nz > thr
        # width wobble so edges are ragged
        wob = 1 + 0.06 * smooth_noise(n, 30, rng)
        pos = p + nrm * (u * 0.5 * w * wob)[:, None]
        th = max(2, int(w.mean() / bristles * 2.1 + rng.uniform(0, 2)))
        base = 255 * ink * (0.82 + 0.18 * rng.random())
        for i in range(n - 1):
            if vis[i] and vis[i + 1]:
                dw.line([tuple(pos[i]), tuple(pos[i + 1])], fill=int(base * (1 - 0.25 * dr[i])), width=th)
    a = np.asarray(layer, float) / 255
    np.maximum(canvas, a, out=canvas)

def particles(canvas, centers, sizes, seed, ink=1.0):
    """small tilted page-like specks."""
    rng = np.random.default_rng(seed)
    H, W = canvas.shape
    layer = Image.new("L", (W, H), 0)
    dw = ImageDraw.Draw(layer)
    for (x, y), s in zip(centers, sizes):
        s *= SS
        ang = rng.uniform(-0.8, 0.8)
        w, h = s * 0.72, s
        c, sn = np.cos(ang), np.sin(ang)
        pts = [(-w / 2, -h / 2), (w / 2 - w * .28, -h / 2), (w / 2, -h / 2 + h * .28), (w / 2, h / 2), (-w / 2, h / 2)]
        pts = [(x * SS + px * c - py * sn, y * SS + px * sn + py * c) for px, py in pts]
        dw.polygon(pts, fill=int(255 * ink * rng.uniform(.7, 1)))
    a = np.asarray(layer, float) / 255
    np.maximum(canvas, a, out=canvas)

def roughen(a, rng, amt=0.35):
    """ink bleed + ragged edge: blur, add fine noise, re-threshold softly."""
    im = Image.fromarray((a * 255).astype("uint8")).filter(ImageFilter.GaussianBlur(1.6 * SS))
    b = np.asarray(im, float) / 255
    fine = rng.normal(size=a.shape)
    fine = np.asarray(Image.fromarray(((fine - fine.min()) / np.ptp(fine) * 255).astype("uint8"))
                      .filter(ImageFilter.GaussianBlur(1.1 * SS)), float) / 255 - .5
    out = np.clip((b + fine * amt * 0.5 - 0.5) * 3.2 + 0.5, 0, 1)
    return np.maximum(out * 0.96, 0)

def font(path, size, idx=0):
    return ImageFont.truetype(path, size, index=idx)
