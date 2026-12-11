#!/usr/bin/env python3
"""Build the offline DOM/CodeMirror client embedded in the Go workspace host."""
from pathlib import Path
import shutil
import subprocess
import sys

root = Path(__file__).resolve().parent.parent
subprocess.run([sys.executable, str(root / "scripts/patch-mygo.py")], cwd=root, check=True)
client = root / "internal/webeditor"
subprocess.run(["npm", "ci", "--prefer-offline", "--no-audit", "--no-fund"], cwd=client, check=True)
subprocess.run(["npm", "run", "build"], cwd=client, check=True)
shutil.copytree(root / "internal/theme/fonts", root / "internal/webhost/assets/client/fonts",
                dirs_exist_ok=True)
