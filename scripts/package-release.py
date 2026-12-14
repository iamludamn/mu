#!/usr/bin/env python3
"""Collect Mu's distributable artifacts under dist/release/v<version>."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import platform
import plistlib
import shutil
import subprocess
import tarfile
import tempfile
import zipfile


ROOT = Path(__file__).resolve().parents[1]
VERSION = json.loads((ROOT / "mygo.json").read_text())["version"]
OUTPUT = ROOT / "dist" / "release" / f"v{VERSION}"
CLOUD_TARGETS = ("linux-amd64", "linux-arm64", "darwin-amd64", "darwin-arm64", "windows-amd64")


def run(*args, **kwargs):
    subprocess.run(args, cwd=ROOT, check=True, **kwargs)


def mygo(work, targets, *options):
    module = "github.com/egoist/mygo"
    pin = subprocess.check_output(
        ["go", "list", "-m", "-f", "{{.Version}}", module], cwd=ROOT, text=True, env=dict(os.environ, GOWORK="off")
    ).strip()
    run("go", "run", f"{module}/cmd/mygo@{pin}", "build", "-o", work,
        "-platform", targets, *options)


def desktop(work, output):
    mygo(work, "linux/amd64,windows/amd64", "-skip-installer")
    linux = f"mu-{VERSION}-linux-amd64.tar.gz"
    shutil.copyfile(work / "linux-amd64" / linux, output / linux)
    with zipfile.ZipFile(output / f"mu-{VERSION}-windows-amd64.zip", "w", zipfile.ZIP_DEFLATED) as archive:
        for item in sorted((work / "windows-amd64").rglob("*")):
            if item.is_file():
                archive.write(item, item.relative_to(work / "windows-amd64"))


def apple(work, output):
    if platform.system() != "Darwin" or platform.machine() != "arm64":
        raise SystemExit("Build the universal Mac app and iPad simulator app on an Apple silicon Mac with Xcode.")
    mygo(work, "darwin/universal,ios/simulator")
    dmg = work / "darwin-universal" / f"mu-{VERSION}.dmg"
    run("codesign", "--verify", "--deep", "--strict", work / "darwin-universal" / "Mu.app")
    run("hdiutil", "verify", dmg)
    shutil.copyfile(dmg, output / dmg.name)
    ipad = work / "ios-simulator" / "Mu.app"
    run("codesign", "--verify", "--deep", "--strict", ipad)
    info = plistlib.loads((ipad / "Info.plist").read_bytes())
    # CoreSimulator reads the linked entitlements from the Mach-O executable.
    entitlements = work / "ipad-entitlements.plist"
    run("xcrun", "segedit", ipad / info["CFBundleExecutable"],
        "-extract", "__TEXT", "__entitlements", entitlements)
    ent = plistlib.loads(entitlements.read_bytes().rstrip(b"\0"))
    identifier = info["CFBundleIdentifier"]
    if ent.get("application-identifier") != identifier or ent.get("keychain-access-groups") != [identifier]:
        raise SystemExit("The iPad simulator app requires its own application identifier and Keychain group.")
    run("ditto", "-c", "-k", "--keepParent", ipad,
        output / f"mu-{VERSION}-ipad-simulator-arm64.zip")


def linux_cloud_permissions(member):
    executables = ("mu-server", "mu-sync", "deploy/install-user.sh")
    member.mode = 0o755 if member.name in executables else 0o644
    return member


def cloud(work, output):
    run("python3", "scripts/build-web.py")
    for target in CLOUD_TARGETS:
        system, arch = target.split("-")
        env = dict(os.environ, CGO_ENABLED="0", GOOS=system, GOARCH=arch)
        suffix = ".exe" if system == "windows" else ""
        paths = []
        for name in ("mu-server", "mu-sync"):
            path = work / (name + suffix)
            run("go", "build", "-trimpath", "-buildvcs=false", "-ldflags=-s -w",
                "-o", path, f"./cmd/{name}", env=env)
            paths.append(path)
        base = output / f"mu-cloud-{VERSION}-{target}"
        if system == "windows":
            with zipfile.ZipFile(str(base) + ".zip", "w", zipfile.ZIP_DEFLATED) as archive:
                for path in paths:
                    archive.write(path, path.name)
        else:
            with tarfile.open(str(base) + ".tar.gz", "w:gz") as archive:
                permissions = linux_cloud_permissions if system == "linux" else None
                for path in paths:
                    archive.add(path, arcname=path.name, filter=permissions)
                if system == "linux":
                    for name in ("deploy/install-user.sh", "deploy/mu-server.service", "docs/self-hosting.md"):
                        archive.add(ROOT / name, arcname=name, filter=permissions)


def checksums():
    expected = {
        f"mu-{VERSION}-linux-amd64.tar.gz", f"mu-{VERSION}-windows-amd64.zip",
        f"mu-{VERSION}.dmg", f"mu-{VERSION}-ipad-simulator-arm64.zip",
    }
    for target in CLOUD_TARGETS:
        extension = "zip" if target.startswith("windows-") else "tar.gz"
        expected.add(f"mu-cloud-{VERSION}-{target}.{extension}")
    found = {p.name for p in OUTPUT.iterdir()} - {"SHA256SUMS"}
    if found != expected:
        raise SystemExit(f"Missing packages: {sorted(expected - found)}; "
                         f"unexpected entries: {sorted(found - expected)}")
    files = [OUTPUT / name for name in sorted(expected)]
    sums = [f"{hashlib.sha256(p.read_bytes()).hexdigest()}  {p.name}\n" for p in files]
    (OUTPUT / "SHA256SUMS").write_text("".join(sums))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("group", choices=["desktop", "apple", "cloud", "checksums"])
    group = parser.parse_args().group
    OUTPUT.mkdir(parents=True, exist_ok=True)
    if group == "checksums":
        checksums()
    else:
        with tempfile.TemporaryDirectory(dir=OUTPUT.parent, prefix="staging-") as tmp:
            work = Path(tmp)
            output = work / "packages"
            output.mkdir()
            {"desktop": desktop, "apple": apple, "cloud": cloud}[group](work, output)
            (OUTPUT / "SHA256SUMS").unlink(missing_ok=True)
            for artifact in output.iterdir():
                artifact.replace(OUTPUT / artifact.name)
    print(OUTPUT)
