#!/usr/bin/env python3
"""Creates dist/documents/Tenso.sh (with the cover embedded as the library icon)
and dist/documents/Tenso.sh.sdr/icon.png from launcher/Tenso.sh.in + assets/brand/Tenso-cover.png."""
import base64, io, os, sys
from PIL import Image

root = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
out = sys.argv[1] if len(sys.argv) > 1 else os.path.join(root, "dist")
cover = Image.open(os.path.join(root, "assets/brand/Tenso-cover.png")).convert("L")

small = io.BytesIO()
cover.resize((400, 600), Image.LANCZOS).save(small, "PNG", optimize=True)
icon = base64.b64encode(small.getvalue()).decode()

docs = os.path.join(out, "documents")
sdr = os.path.join(docs, "Tenso.sh.sdr")
os.makedirs(sdr, exist_ok=True)
tpl = open(os.path.join(root, "launcher/Tenso.sh.in")).read()
with open(os.path.join(docs, "Tenso.sh"), "w", newline="\n") as f:
    f.write(tpl.replace("@@ICON@@", icon))
cover.save(os.path.join(sdr, "icon.png"))
print("launcher written to", docs)
