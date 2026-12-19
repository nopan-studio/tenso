"""Builds the centred 192px app icon (assets/brand/Tenso-icon-192.png) from the square logo
and embeds it as the web page logo + favicon (src/web/index.html).
Run from the art/ folder, after make_cover.py."""
import base64, io, re
import numpy as np
from PIL import Image

logo = Image.open("../assets/brand/Tenso-logo.png").convert("L")
ys, xs = np.where(np.asarray(logo) < 170)
crop = logo.crop((xs.min(), ys.min(), xs.max() + 1, ys.max() + 1))
S = 192
k = int(S * 0.80) / max(crop.size)
crop = crop.resize((max(1, int(crop.width * k)), max(1, int(crop.height * k))), Image.LANCZOS)
tile = Image.new("L", (S, S), 236)
tile.paste(crop, ((S - crop.width) // 2, (S - crop.height) // 2))
tile.save("../assets/brand/Tenso-icon-192.png")

buf = io.BytesIO(); tile.save(buf, "PNG", optimize=True)
b64 = base64.b64encode(buf.getvalue()).decode()
p = "../src/web/index.html"
html = re.sub(r'(src|href)="data:image/png;base64,[A-Za-z0-9+/=]+"',
              lambda m: f'{m.group(1)}="data:image/png;base64,{b64}"', open(p).read())
open(p, "w").write(html)
print("icon written, web page updated")
