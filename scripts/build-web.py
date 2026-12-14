#!/usr/bin/env python3
"""Build Mu's shared editor for the Go workspace host or a static website."""
import argparse
import hashlib
import json
from pathlib import Path
import shutil
import subprocess
import sys

root = Path(__file__).resolve().parent.parent
parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("--standalone", action="store_true", help="build a browser-only notebook in dist/web")
args = parser.parse_args()

client = root / "internal/webeditor"
output = root / "dist/web" if args.standalone else root / "internal/webhost/assets/client"
if not args.standalone:
    subprocess.run([sys.executable, str(root / "scripts/patch-mygo.py")], cwd=root, check=True)
subprocess.run(["npm", "ci", "--prefer-offline", "--no-audit", "--no-fund"], cwd=client, check=True)
if not args.standalone:
    subprocess.run(["npm", "run", "build:render"], cwd=client, check=True)
subprocess.run(["npm", "run", "build", "--", f"--outfile={output / 'app.js'}"], cwd=client, check=True)
shutil.copytree(root / "internal/theme/fonts", output / "fonts", dirs_exist_ok=True)
if args.standalone:
    shutil.copyfile(root / "assets/icon.svg", output / "icon.svg")
    shutil.copyfile(client / "index.html", output / "index.html")
    assets = ["index.html", "app.js", "app.css", "icon.svg"]
    assets += sorted(str(path.relative_to(output)) for path in (output / "fonts").glob("*.otf"))
    digest = hashlib.sha256()
    for filename in assets:
        digest.update(filename.encode() + hashlib.sha256((output / filename).read_bytes()).digest())
    manifest = {"version": digest.hexdigest(), "assets": assets}
    worker = (client / "offline-worker.js").read_text()
    (output / "sw.js").write_text(worker.replace("MU_OFFLINE_BUILD", json.dumps(manifest), 1))
