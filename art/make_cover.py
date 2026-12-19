import numpy as np, sys, io, base64, os
TITLE=os.environ.get('TITLE','TENSO'); SUB=os.environ.get('SUB','転送  ·  Wi-Fi book transfer'); NOTE=os.environ.get('NOTE','for jailbroken Kindle'); OUT=os.environ.get('OUT','Tenso-cover')
from PIL import Image, ImageDraw, ImageFilter, ImageFont
from brush import *

W, H = 1000, 1500
PAPER = 236
rng = np.random.default_rng(7)

def logo_layers(cw, ch, ox, oy, k=1.0):
    """returns (dark, grey) ink layers at SS scale for the mark, centred around (ox,oy)."""
    dark = np.zeros((ch * SS, cw * SS)); grey = np.zeros_like(dark)
    P = lambda pts: [(ox + x * k, oy + y * k) for x, y in pts]
    # ensō (wet grey): starts ~8 o'clock, sweeps clockwise almost closed
    ens = arc(0, 0, 318, 300, 135, 135 + 318)
    ens = np.array(P(ens))
    stroke(grey, ens, lambda t: (78 * (1 - t) + 20) * k * (1 + .25 * np.sin(t * 3)) , lambda t: max(0, (t - .45)) * 1.5, 11, bristles=130, ink=0.78)
    # transfer arrow (black), dry at the TAIL (left), crisp at the head
    body = np.array(P(bez([(-470, 70), (-250, 40), (40, -55), (400, -20)], 500)))
    stroke(dark, body, lambda t: (22 + 52 * np.sin(min(1, t * 1.6) * np.pi / 2)) * k * (1 - .15 * t),
           lambda t: max(0, 1.0 - t * 1.7) ** 0.8, 21, bristles=140)
    # arrowhead: two bold strokes back from the tip
    tip = np.array([400, -20])
    h1 = np.array(P(bez([tip + (8, 4), tip + (-95, -85), tip + (-190, -125)], 120)))
    h2 = np.array(P(bez([tip + (8, 4), tip + (-70, 78), tip + (-150, 150)], 120)))
    stroke(dark, h1, lambda t: (58 - 38 * t) * k, lambda t: t * .5, 31, bristles=70)
    stroke(dark, h2, lambda t: (58 - 40 * t) * k, lambda t: t * .5, 32, bristles=70)
    # pages dissolving off the tail
    pr = np.random.default_rng(5)
    cs, ss = [], []
    for i in range(34):
        u = pr.random() ** 0.8
        x = -345 - u * 215 + pr.normal(0, 16)
        y = 62 - u * 18 + pr.normal(0, 38 * (0.3 + u))
        cs.append((ox + x * k, oy + y * k)); ss.append(max(7, (1 - u) ** 1.3 * 30 + pr.uniform(-4, 6)) * k)
    particles(dark, cs, ss, 9)
    return dark, grey

def to_img(dark, grey, rng):
    d = roughen(dark, rng); g = roughen(grey, rng)
    ink = np.clip(d + g * (1 - d), 0, 1)
    gray = PAPER * (1 - ink) + (14 * d + 74 * g * (1 - d)) / np.maximum(d + g * (1 - d), 1e-6) * ink
    im = Image.fromarray(np.clip(gray, 0, 255).astype("uint8"))
    return im

def paper_noise(im, rng, s=1.0):
    a = np.asarray(im, float)
    n = rng.normal(size=a.shape)
    n = np.asarray(Image.fromarray(((n - n.min()) / np.ptp(n) * 255).astype("uint8")).filter(ImageFilter.GaussianBlur(1.2)), float) / 255 - .5
    return Image.fromarray(np.clip(a + n * 7 * s * (a / 255), 0, 255).astype("uint8"))

# ---------------- cover ----------------
dark, grey = logo_layers(W, H, 538, 565, 1.05)
cover = to_img(dark, grey, rng).resize((W, H), Image.LANCZOS)
cover = paper_noise(cover, rng)
d = ImageDraw.Draw(cover)
SERIF = "/usr/share/fonts/opentype/noto/NotoSerifCJK-Bold.ttc"
def txt_center(y, s, f, fill, track=0):
    ws = [d.textlength(c, font=f) for c in s]; tot = sum(ws) + track * (len(s) - 1)
    x = (W - tot) / 2
    for c, w_ in zip(s, ws):
        d.text((x, y), c, font=f, fill=fill); x += w_ + track

# title with ink-texture: render on its own layer and roughen
tl = Image.new("L", (W * SS, 340 * SS), 0); td = ImageDraw.Draw(tl)
ff = font(SERIF, 205 * SS, 2); s = TITLE; track = 26 * SS
ws = [td.textlength(c, font=ff) for c in s]; tot = sum(ws) + track * (len(s) - 1); x = (W * SS - tot) / 2
for c, w_ in zip(s, ws):
    td.text((x, 20 * SS), c, font=ff, fill=255); x += w_ + track
ta = roughen(np.asarray(tl, float) / 255, rng, 0.22)
tim = Image.fromarray((ta * 255).astype("uint8")).resize((W, 340), Image.LANCZOS)
ca = np.asarray(cover, float); y0 = 1040
reg = ca[y0:y0 + 340]; t_ = np.asarray(tim, float) / 255
ca[y0:y0 + 340] = reg * (1 - t_) + 14 * t_
cover = Image.fromarray(ca.astype("uint8")); d = ImageDraw.Draw(cover)
fS = font(SERIF, 54, 2)
txt_center(1330, SUB, fS, 70, track=3)
fF = font("/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc", 30, 2) if False else font(SERIF, 34, 2)
txt_center(1410, NOTE, fF, 110, track=4)
# hanko seal
sx, sy, sz = 770, 850, 128
seal = Image.new("L", (sz * SS, sz * SS), 0); sd = ImageDraw.Draw(seal)
sd.rectangle([0, 0, sz * SS - 1, sz * SS - 1], fill=255)
kf = font(SERIF, int(sz * 0.80) * SS, 2)
bb = sd.textbbox((0, 0), "転", font=kf)
sd.text(((sz * SS - (bb[2] - bb[0])) / 2 - bb[0], (sz * SS - (bb[3] - bb[1])) / 2 - bb[1]), "転", font=kf, fill=0)
sa = roughen(np.asarray(seal, float) / 255, rng, 0.5)
sim = Image.fromarray((sa * 255).astype("uint8")).resize((sz, sz), Image.LANCZOS)
ca = np.asarray(cover, float); reg = ca[sy:sy + sz, sx:sx + sz]; t_ = np.asarray(sim, float) / 255
ca[sy:sy + sz, sx:sx + sz] = reg * (1 - t_ * .92) + 22 * t_ * .92
cover = Image.fromarray(ca.astype("uint8"))
cover.convert("L").save(f"../assets/brand/{OUT}.png"); cover.convert("L").save(f"../assets/brand/{OUT}.jpg", quality=92)

# ---------------- square logo + web mark ----------------
S = 640
dk, gy = logo_layers(S, S, 378, 322, 0.575)
logo = to_img(dk, gy, rng).resize((S, S), Image.LANCZOS)
logo.save("../assets/brand/Tenso-logo.png")
mark = logo.resize((96, 96), Image.LANCZOS)
buf = io.BytesIO(); mark.save(buf, "PNG", optimize=True)
open("mark.b64", "w").write(base64.b64encode(buf.getvalue()).decode())
print("done", cover.size, logo.size, len(buf.getvalue()))
