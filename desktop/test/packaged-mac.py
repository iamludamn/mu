#!/usr/bin/env python3
"""Launch a signed Mu.app in isolation and verify a renderer edit on disk."""
import hashlib
import json
import os
from pathlib import Path
import signal
import subprocess
import sys
import tempfile


def check(bundle):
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
        config = home / "Library/Application Support/Mu/workspaces"
        config.mkdir(parents=True)
        marker = hashlib.sha256(str(notes).encode()).hexdigest()
        (config / (marker + ".json")).write_text(json.dumps({"current": note.name, "keySound": "Off"}))
        env = dict(os.environ, HOME=str(home), CFFIXED_USER_HOME=str(home), MU_STARTUP_CHECK_HOME=str(home))
        env.pop("ELECTRON_RUN_AS_NODE", None)
        proc = subprocess.Popen([executable, "--mu-check-startup", "--use-mock-keychain", "--dir", str(notes),
                                 "--user-data-dir=" + str(home / "chromium-profile")],
                                cwd=home, env=env, stdin=subprocess.DEVNULL, start_new_session=True)
        try:
            code = proc.wait(timeout=40)
            if code:
                raise RuntimeError(f"Packaged Mu startup check exited with status {code}")
            saved = note.read_text()
            if saved.count("StartupProbe") != 1 or saved.replace("StartupProbe", "") != original:
                raise RuntimeError("The packaged renderer failed to persist its test edit")
        finally:
            if proc.poll() is None:
                os.killpg(proc.pid, signal.SIGKILL)
                proc.wait()
    print("PASS packaged macOS Electron startup, sandboxed renderer and Markdown save")


if __name__ == "__main__":
    if sys.platform != "darwin" or len(sys.argv) != 2:
        sys.exit("Usage on macOS: python3 desktop/test/packaged-mac.py /path/to/Mu.app")
    check(Path(sys.argv[1]))
