#!/usr/bin/env python3
"""Build Mu's shared editor for the Go workspace host or a static website."""
import argparse
import base64
import hashlib
import json
from pathlib import Path
import shutil
import subprocess

root = Path(__file__).resolve().parent.parent
parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("--standalone", action="store_true", help="build a browser-only notebook in dist/web")
args = parser.parse_args()

client = root / "internal/webeditor"
output = root / "dist/web" if args.standalone else root / "internal/webhost/assets/client"
subprocess.run(["npm", "ci", "--prefer-offline", "--no-audit", "--no-fund"], cwd=client, check=True)
if not args.standalone:
    subprocess.run(["npm", "run", "build:preview"], cwd=client, check=True)
    subprocess.run(["npm", "run", "build:render"], cwd=client, check=True)
subprocess.run(["npm", "run", "build", "--", f"--outfile={output / 'app.js'}"], cwd=client, check=True)
shutil.copytree(root / "internal/theme/fonts", output / "fonts", dirs_exist_ok=True)
if args.standalone:
    shutil.copyfile(root / "assets/icon.svg", output / "icon.svg")
    # Keep the server's fixed filenames, but pin each request to its contents.
    assets = []

    def asset(filename):
        digest = hashlib.sha256((output / filename).read_bytes()).digest()
        checksum = base64.b64encode(digest).decode()
        url = f"./{filename}?sha256={checksum}"
        assets.append(url)
        return url, "sha256-" + checksum

    css = (output / "app.css").read_text()
    for font in sorted((root / "internal/theme/fonts").iterdir()):
        if font.suffix not in {".otf", ".woff2"}:
            continue
        filename = "fonts/" + font.name
        css = css.replace("./" + filename, asset(filename)[0])
    (output / "app.css").write_text(css)
    page = (client / "index.html").read_text()
    for filename in ("app.js", "app.css", "icon.svg"):
        url, integrity = asset(filename)
        page = page.replace(f'"./{filename}"', f'"{url}" integrity="{integrity}"')
    manifest = f'<!-- mu-assets {json.dumps(assets)} -->'
    (output / "index.html").write_text(page.replace("</head>", manifest + "\n</head>"))
    shutil.copyfile(client / "offline-worker.js", output / "sw.js")
