"""Build a published Mu revision and atomically install it on the development Mac."""
import ctypes
import fcntl
import os
from pathlib import Path
import plistlib
import re
import subprocess
import sys
from tempfile import TemporaryDirectory

APP = Path("/Applications/Mu.app")
CACHE = Path.home() / "Library/Caches/com.iamludamn.mu/build"
REPO = CACHE / "source.git"
ORIGIN = "https://github.com/iamludamn/mu.git"
STAMP = Path("Contents/Resources/MuCommit")


def run(*args, cwd=None):
    subprocess.run(args, cwd=cwd, check=True)


def install(sha):
    if (APP / STAMP).is_file() and (APP / STAMP).read_text().strip() == sha:
        run("codesign", "--verify", "--deep", "--strict", APP)
        return

    if not (REPO / "HEAD").exists():
        run("git", "init", "--bare", REPO)
    if subprocess.run(["git", "-C", REPO, "cat-file", "-e", sha + "^{commit}"],
                      stderr=subprocess.DEVNULL).returncode:
        run("git", "-C", REPO, "fetch", "--depth=1", "--no-tags", ORIGIN, sha)

    with TemporaryDirectory(dir=CACHE) as temp:
        source = Path(temp) / "source"
        run("git", "-C", REPO, "worktree", "prune", "--expire", "now")
        run("git", "-C", REPO, "worktree", "add", "--detach", source, sha)
        try:
            patch_script = source / "scripts/patch-mygo.py"
            if patch_script.is_file():
                run(sys.executable, str(patch_script), str(source), cwd=source)
            run("go", "test", "./...", cwd=source)
            desktop = source / "desktop"
            if (desktop / "package-lock.json").is_file():
                run("npm", "ci", "--no-audit", "--no-fund", cwd=desktop)
                run("npm", "run", "package", "--", "--platform", "darwin", "--arch", "arm64", "--unpacked",
                    cwd=desktop)
                built = source / "dist/electron/Mu-darwin-arm64/Mu.app"
                run("codesign", "--verify", "--deep", "--strict", built)
            else:
                # Previously queued WebView revisions still use the MyGo packager.
                version = subprocess.check_output(
                    ["go", "list", "-m", "-f", "{{.Version}}", "github.com/egoist/mygo"],
                    cwd=source, text=True, env=dict(os.environ, GOWORK="off")).strip()
                run("go", "run", "github.com/egoist/mygo/cmd/mygo@" + version, "build",
                    "-platform", "darwin/arm64", "-skip-dmg", cwd=source)
                built = source / "dist/darwin-arm64/Mu.app"
            with (built / "Contents/Info.plist").open("rb") as info:
                if plistlib.load(info)["CFBundleIdentifier"] != "com.iamludamn.mu":
                    raise ValueError("Unexpected application identifier")
            run("lipo", built / "Contents/MacOS/Mu", "-verify_arch", "arm64")
            with TemporaryDirectory(prefix=".mu-install-", dir=APP.parent) as stage:
                staged = Path(stage) / "Mu.app"
                run("ditto", built, staged)
                (staged / STAMP).write_text(sha + "\n")
                # Only the outer seal changed. Keep the signatures and JIT
                # entitlements of the nested Chromium helpers intact.
                run("codesign", "--force", "--sign", "-", "--preserve-metadata=entitlements,flags", staged)
                run("codesign", "--verify", "--deep", "--strict", staged)
                startup_check = desktop / "test/packaged-mac.py"
                if startup_check.is_file():
                    run(sys.executable, startup_check, staged)
                if APP.exists():
                    # RENAME_SWAP keeps the live path valid throughout the replacement.
                    libc = ctypes.CDLL("/usr/lib/libSystem.B.dylib", use_errno=True)
                    if libc.renamex_np(os.fsencode(staged), os.fsencode(APP), 2):
                        err = ctypes.get_errno()
                        raise OSError(err, os.strerror(err))
                else:
                    staged.rename(APP)
        finally:
            run("git", "-C", REPO, "worktree", "remove", "--force", source)
    print(f"Installed {sha} at {APP}")


if __name__ == "__main__":
    revision, = sys.argv[1:]
    if not re.fullmatch(r"[0-9a-f]{40}", revision):
        sys.exit("Expected a full commit SHA")
    os.environ["PATH"] = "/opt/homebrew/bin:/usr/local/bin:" + os.environ["PATH"]
    os.environ["GIT_TERMINAL_PROMPT"] = "0"
    CACHE.mkdir(parents=True, exist_ok=True)
    with (CACHE / "install.lock").open("a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        install(revision)
