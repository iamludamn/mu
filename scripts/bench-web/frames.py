#!/usr/bin/env python3
"""Compare the same Mu editor frames on a native Go runtime and in Chromium."""
import argparse
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile

here = Path(__file__).resolve().parent
parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("runtime", choices=["native", "web"])
parser.add_argument("--repo", type=Path, default=here.parents[1],
                    help="prepared Mu checkout to measure, e.g. an older revision")
parser.add_argument("--browser", help="Chromium executable for the Web run")
args = parser.parse_args()
repo = args.repo.resolve()

with tempfile.TemporaryDirectory(prefix="mu-frames-") as tmp:
    stage = Path(tmp)
    main = stage / "main.go"
    main.write_text("""package main

import (
    "fmt"
    "runtime"

    "github.com/iamludamn/mu/internal/ui"
)

func main() {
    fmt.Println(runtime.GOOS, runtime.GOARCH, runtime.Version())
    ui.MeasureClientFrames()
}
""")
    overlay = stage / "overlay.json"
    overlay.write_text(json.dumps({"Replace": {
        str(repo / "cmd/mu-frame-probe/main.go"): str(main),
        str(repo / "internal/ui/frame_probe.go"): str(here / "frames.go.txt"),
    }}))
    binary = stage / ("probe.wasm" if args.runtime == "web" else "frames")
    env = dict(os.environ)
    if args.runtime == "web":
        env.update(GOOS="js", GOARCH="wasm", CGO_ENABLED="0")
    subprocess.run(["go", "build", "-overlay", str(overlay), "-o", str(binary),
                    "./cmd/mu-frame-probe"], cwd=repo, env=env, check=True)
    if args.runtime == "native":
        subprocess.run([binary], check=True)
    else:
        goroot = subprocess.check_output(["go", "env", "GOROOT"], cwd=repo, text=True).strip()
        shutil.copyfile(Path(goroot) / "lib/wasm/wasm_exec.js", stage / "wasm_exec.js")
        shutil.copytree(repo / "internal/theme/fonts", stage / "fonts")
        command = ["node", str(here / "frame-browser.cjs"), str(stage)]
        if args.browser:
            command.append(args.browser)
        subprocess.run(command, check=True)
