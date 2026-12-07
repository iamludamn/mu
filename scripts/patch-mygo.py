#!/usr/bin/env python3
"""Prepare a local patched MyGo workspace from patches/mygo-*.patch.

Copies the pinned github.com/egoist/mygo module from GOMODCACHE into
.mygo-patched/, applies all patches/mygo-*.patch files, and writes a local
gitignored go.work so standard `go test`, `go build`, and `mygo build` commands
compile against the patched module without modifying go.mod or upstream.
"""
import hashlib
import json
import os
from pathlib import Path
import shutil
import stat
import subprocess
import sys


MODULE = "github.com/egoist/mygo"
DEST_NAME = ".mygo-patched"
STAMP_NAME = ".mu-patch-stamp"


def run(*args, cwd=None, capture=False, env=None):
    return subprocess.run(
        args,
        cwd=cwd,
        env=env,
        check=True,
        text=True,
        stdout=subprocess.PIPE if capture else None,
    )


def make_writable(root: Path):
    for dirpath, dirnames, filenames in os.walk(root):
        os.chmod(dirpath, os.stat(dirpath).st_mode | stat.S_IWUSR)
        for name in filenames:
            p = os.path.join(dirpath, name)
            if not os.path.islink(p):
                os.chmod(p, os.stat(p).st_mode | stat.S_IWUSR)


def remove_tree(root: Path):
    if root.exists():
        make_writable(root)
        shutil.rmtree(root)


def go_version(repo: Path) -> str:
    for line in (repo / "go.mod").read_text().splitlines():
        parts = line.split()
        if len(parts) == 2 and parts[0] == "go":
            return parts[1]
    return "1.27.3"


def resolve_module(repo: Path) -> tuple[str, Path]:
    env = dict(os.environ, GOWORK="off")
    raw = run("go", "list", "-m", "-json", MODULE, cwd=repo, capture=True, env=env).stdout
    info = json.loads(raw)
    version = info["Version"]
    mod_dir = info.get("Dir")
    if not mod_dir or not Path(mod_dir).is_dir():
        run("go", "mod", "download", f"{MODULE}@{version}", cwd=repo, env=env)
        raw = run("go", "list", "-m", "-json", MODULE, cwd=repo, capture=True, env=env).stdout
        info = json.loads(raw)
        mod_dir = info["Dir"]
    return version, Path(mod_dir)


def patch_stamp(version: str, patches: list[Path]) -> str:
    h = hashlib.sha256()
    h.update(version.encode())
    for p in patches:
        h.update(b"\0")
        h.update(p.name.encode())
        h.update(b"\0")
        h.update(p.read_bytes())
    return h.hexdigest()


def ensure_patched(repo: Path):
    patches = sorted((repo / "patches").glob("mygo-*.patch"))
    if not patches:
        sys.exit("No patches/mygo-*.patch files found")

    version, src_dir = resolve_module(repo)
    dest = repo / DEST_NAME
    stamp_file = dest / STAMP_NAME
    want = patch_stamp(version, patches)

    if not (stamp_file.is_file() and stamp_file.read_text().strip() == want):
        remove_tree(dest)
        shutil.copytree(src_dir, dest, symlinks=True)
        make_writable(dest)
        for p in patches:
            run("patch", "-p1", "-i", str(p), cwd=dest)
        stamp_file.write_text(want + "\n")

    work = repo / "go.work"
    work_content = f"go {go_version(repo)}\n\nuse (\n\t.\n\t./{DEST_NAME}\n)\n"
    if not work.is_file() or work.read_text() != work_content:
        work.write_text(work_content)

    print(f"Prepared patched {MODULE}@{version} in {dest} ({len(patches)} patch(es))")


if __name__ == "__main__":
    root = Path(sys.argv[1]).resolve() if len(sys.argv) > 1 else Path(__file__).resolve().parent.parent
    ensure_patched(root)
