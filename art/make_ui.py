"""Pre-renders every fixed piece of the on-device Tenso screen (grayscale, design width 1072)."""
from PIL import Image, ImageDraw, ImageFont, ImageOps
import numpy as np, os
OUT = "../src/assets"
SERIF = "/usr/share/fonts/opentype/noto/NotoSerifCJK-Bold.ttc"
SANS  = "/usr/share/fonts/opentype/noto/NotoSansCJK-Bold.ttc"
MONO  = "/usr/share/fonts/truetype/dejavu/DejaVuSansMono-Bold.ttf"
def F(p, s, i=2): return ImageFont.truetype(p, s, index=i) if p.endswith(".ttc") else ImageFont.truetype(p, s)

def center_text(d, box, text, font, fill, track=0):
    x0, y0, x1, y1 = box
    ws = [d.textlength(c, font=font) for c in text]; tot = sum(ws) + track * (len(text) - 1)
    bb = font.getbbox(text); th = bb[3] - bb[1]
    x = x0 + (x1 - x0 - tot) / 2; y = y0 + (y1 - y0 - th) / 2 - bb[1]
    for c, w in zip(text, ws): d.text((x, y), c, font=font, fill=fill); x += w + track

# ---- header: logo + wordmark
W, HH = 1072, 360
hdr = Image.new("L", (W, HH), 255)
logo = Image.open("../assets/brand/Tenso-logo.png").convert("L")
a = np.asarray(logo, float); a = np.clip(a * 255 / 236, 0, 255).astype("uint8")   # paper -> pure white
logo = Image.fromarray(a).resize((330, 330), Image.LANCZOS)
hdr.paste(logo, (20, 15))
d = ImageDraw.Draw(hdr)
d.text((380, 48), "Tenso", font=F(SERIF, 150), fill=15)
d.text((386, 266), "転送  ·  Wi-Fi book transfer", font=F(SERIF, 40), fill=80)
hdr.save(f"{OUT}/header.png")

# ---- buttons
def button(name, label, filled):
    w, h = 880, 150
    im = Image.new("L", (w, h), 255); d = ImageDraw.Draw(im)
    if filled:
        d.rounded_rectangle([0, 0, w - 1, h - 1], 28, fill=20)
        center_text(d, (0, 0, w, h), label, F(SANS, 64), 255, track=6)
    else:
        d.rounded_rectangle([0, 0, w - 1, h - 1], 28, fill=255, outline=20, width=6)
        center_text(d, (0, 0, w, h), label, F(SANS, 54), 20, track=4)
    im.save(f"{OUT}/{name}.png")
button("btn_start", "START  TENSO", True)
button("btn_stop",  "STOP  TENSO", True)
button("btn_lib",   "BACK TO LIBRARY", False)

# ---- labels (transparent-less: white bg, drawn by max/min compositing in Go -> keep tight crops)
def label(name, text, size, w=1072, h=None, font=SANS, fill=20, idx=2, track=0):
    f = F(font, size, idx); h = h or int(size * 1.5)
    im = Image.new("L", (w, h), 255); d = ImageDraw.Draw(im)
    center_text(d, (0, 0, w, h), text, f, fill, track); im.save(f"{OUT}/{name}.png")
label("lbl_running", "●  RUNNING", 78, track=4)
label("lbl_stopped", "○  STOPPED", 78, fill=90, track=4)
label("lbl_nowifi",  "No Wi-Fi - connect, then tap START", 40, h=70, fill=90)
label("lbl_open",    "Open on your phone", 42, h=70, fill=70, font=SERIF)
label("lbl_pin",     "PIN", 42, h=70, fill=70, font=SERIF, track=8)
label("lbl_hint",    "Phone and Kindle must be on the same Wi-Fi", 34, h=60, fill=110, font=SERIF)
label("lbl_idle",    "Tap START to receive books from your phone", 38, h=70, fill=70, font=SERIF)
label("lbl_err",     "Could not start - see tenso/server.log", 38, h=70, fill=20)

# ---- monospace glyph atlases (ASCII 32..126, 19 columns x 5 rows)
def atlas(name, size):
    f = ImageFont.truetype(MONO, size)
    cw = int(f.getlength("M")) + 2; ch = int(size * 1.3)
    cols, rows = 19, 5
    im = Image.new("L", (cw * cols, ch * rows), 255); d = ImageDraw.Draw(im)
    for i in range(95):
        c = chr(32 + i); x, y = (i % cols) * cw, (i // cols) * ch
        d.text((x + 1, y + 2), c, font=f, fill=10)
    im.save(f"{OUT}/{name}.png"); return cw, ch
print("big", atlas("atlas_big", 120), "mid", atlas("atlas_mid", 54), "small", atlas("atlas_small", 30))
for n in sorted(os.listdir(OUT)): print(n, Image.open(f"{OUT}/{n}").size)


# ---- proportional UI fonts (Fira Sans): glyph grid + advance table
import math
FIRA="/usr/share/fonts/truetype/google-fonts/ofl/firasans/FiraSans-%s.ttf"
CHARS="".join(chr(i) for i in range(32,127))+"\u203a\u2039\u00b7\u2026\u2014"
def pfont(name, weight, size):
    f=ImageFont.truetype(FIRA%weight,size); asc,desc=f.getmetrics()
    pad=6; adv=[int(math.ceil(f.getlength(c))) for c in CHARS]
    cw=max(adv)+2*pad; ch=asc+desc+6; cols=21; rows=(len(CHARS)+cols-1)//cols
    im=Image.new("L",(cw*cols,ch*rows),255); d=ImageDraw.Draw(im)
    for i,c in enumerate(CHARS):
        d.text(((i%cols)*cw+pad,(i//cols)*ch+3+asc),c,font=f,fill=0,anchor="ls")
    im.save(f"{OUT}/font_{name}.png")
    open(f"{OUT}/font_{name}.txt","w").write(f"{cw} {ch} {pad} {cols}\n"+" ".join(map(str,adv)))
    return cw,ch
for n,w,sz in [("title","SemiBold",74),("head","SemiBold",44),("body","Regular",42),("small","Regular",31),("btn","SemiBold",48)]:
    print(n,pfont(n,w,sz))
