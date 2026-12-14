#!/usr/bin/env python3
"""Launch a signed Mu.app in isolation and verify a renderer edit on disk."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import shutil
import signal
import subprocess
import sys
import tempfile


def check(bundle, screenshot=None):
    contents = bundle.resolve() / "Contents"
    # Older Mu packages ignore the check switch and would show their normal window.
    if b'"check-startup.cjs"' not in (contents / "Resources/app.asar").read_bytes():
        raise RuntimeError("This Mu package does not support the background startup check")
    executable = contents / "MacOS/Mu"
    with tempfile.TemporaryDirectory(prefix="mu-startup-check-") as temp:
        home = Path(temp).resolve()
        notes = home / "notes"
        notes.mkdir()
        (home / "chromium-profile").mkdir()
        note = notes / "Desk.md"
        original = "# Desk\n\nReady."
        note.write_text(original)
        for name in ("Alpha", "Beta"):
            (notes / (name + ".md")).write_text("# " + name)
        config = home / "Library/Application Support/Mu/workspaces"
        config.mkdir(parents=True)
        marker = hashlib.sha256(str(notes).encode()).hexdigest()
        (config / (marker + ".json")).write_text(json.dumps({"current": note.name, "keySound": "Off"}))
        env = dict(os.environ, HOME=str(home), CFFIXED_USER_HOME=str(home), MU_STARTUP_CHECK_HOME=str(home))
        env.pop("ELECTRON_RUN_AS_NODE", None)
        args = [executable, "--mu-check-startup", "--use-mock-keychain", "--dir", str(notes),
                "--user-data-dir=" + str(home / "chromium-profile")]
        if screenshot:
            args.append("--mu-capture-toolbar")
        proc = subprocess.Popen(args, cwd=home, env=env, stdin=subprocess.DEVNULL, start_new_session=True)
        try:
            code = proc.wait(timeout=60)
            if code:
                raise RuntimeError(f"Packaged Mu startup check exited with status {code}")
            saved = note.read_text()
            if saved != original + " Keyboard\n已存。":
                raise RuntimeError("The packaged renderer failed to persist its test edit")
            if (notes / "根目录新笔记.md").read_text() != "# 根目录新笔记\n正文。":
                raise RuntimeError("The New Note shortcut did not save the titled root note")
            if screenshot:
                shutil.copyfile(home / "toolbar.png", screenshot)
        finally:
            if proc.poll() is None:
                os.killpg(proc.pid, signal.SIGKILL)
                proc.wait()
    print("PASS packaged macOS Electron startup, CodeMirror input, Enter, IME, wrapped-line selection, Markdown save and integrated toolbar navigation")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("bundle", type=Path)
    parser.add_argument("--screenshot", type=Path, help="save the editor toolbar image from the isolated renderer")
    args = parser.parse_args()
    if sys.platform != "darwin":
        parser.error("This check requires macOS.")
    check(args.bundle, args.screenshot)
