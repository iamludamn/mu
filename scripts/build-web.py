#!/usr/bin/env python3
"""Build the browser client and stage its matching Go loader and licensed fonts."""
import os
from pathlib import Path
import shutil
import subprocess
import sys

root = Path(__file__).resolve().parent.parent
out = root / "internal/webhost/assets"
subprocess.run([sys.executable, str(root / "scripts/patch-mygo.py")], cwd=root, check=True)
env = dict(os.environ, GOOS="js", GOARCH="wasm", CGO_ENABLED="0")
# A cross-compiled native host can supply a target compiler or a GOARM64,
# neither of which belongs to the browser client.
subprocess.run(["go", "build", "-trimpath", "-ldflags=-s -w -X github.com/egoist/mygo/audio.jsWorkletURL=audio-worklet.js", "-o", str(out / "app.wasm"), "./cmd/web"],
               cwd=root, env=env, check=True)
goroot = subprocess.check_output(["go", "env", "GOROOT"], cwd=root, text=True).strip()
shutil.copyfile(Path(goroot) / "lib/wasm/wasm_exec.js", out / "wasm_exec.js")
shutil.copyfile(root / ".mygo-patched/audio/output_worklet.js", out / "audio-worklet.js")
fonts = out / "fonts"
fonts.mkdir(exist_ok=True)
for source in (root / "internal/theme/fonts").iterdir():
    if source.suffix in (".otf", ".txt"):
        shutil.copyfile(source, fonts / source.name)
