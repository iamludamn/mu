#!/usr/bin/env python3
"""Copy a quiesced Mu notebook to a matching workspace, verifying every body."""
import argparse
import hashlib
import ipaddress
import json
from pathlib import Path
from urllib.error import URLError
from urllib.parse import urlencode, urlsplit
from urllib.request import HTTPRedirectHandler, Request, build_opener


class NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, *args):
        return None


class Notebook:
    def __init__(self, base, token_file):
        url = urlsplit(base)
        try:
            loopback = ipaddress.ip_address(url.hostname or "").is_loopback
        except ValueError:
            loopback = url.hostname == "localhost"
        if not url.hostname or url.username is not None or url.query or url.fragment:
            raise ValueError("invalid endpoint")
        if url.scheme != "https" and not (loopback and url.scheme == "http"):
            raise ValueError("remote endpoints require HTTPS")
        self.base = base.rstrip("/")
        self.token = token_file.read_text().rstrip("\r\n")
        if not self.token or "\n" in self.token or "\r" in self.token:
            raise ValueError("invalid token file")
        self.http = build_opener(NoRedirect())

    def request(self, route, headers=None, data=None, method="GET"):
        req = Request(self.base + route, data=data, method=method, headers={
            "Authorization": "Bearer " + self.token, **(headers or {})})
        with self.http.open(req, timeout=60) as response:
            return response.read()

    def manifest(self):
        manifest = json.loads(self.request("/v1/notes"))
        if not manifest.get("workspace") or not isinstance(manifest.get("notes"), dict):
            raise ValueError("invalid notebook manifest")
        return manifest

    def verified_note(self, route, workspace, revision):
        body = self.request(route, {"Mu-Workspace": workspace})
        if hashlib.sha256(body).hexdigest() != revision:
            raise ValueError("downloaded note differs from the original manifest")
        return body


def migrate(source, target):
    original = source.manifest()
    dest = target.manifest()
    workspace, notes = original["workspace"], original["notes"]
    if workspace != dest["workspace"]:
        raise ValueError("workspace IDs differ; seed the target with the source workspace ID")
    if any(notes.get(k) != v for k, v in dest["notes"].items()):
        raise ValueError("target has unrelated or changed notes; refusing to overwrite")
    copied = 0
    for name, revision in notes.items():
        route = "/v1/note?" + urlencode({"path": name})
        body = source.verified_note(route, workspace, revision)
        if name not in dest["notes"]:
            target.request(route, {"Mu-Workspace": workspace, "If-None-Match": "*"},
                           data=body, method="PUT")
            copied += 1
        target.verified_note(route, workspace, revision)
    if source.manifest() != original or target.manifest() != original:
        raise ValueError("manifest changed; keep writers paused and reconcile before cutover")
    print(f"Verified workspace and {len(notes)} note hashes; copied {copied}.")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    for side in ("source", "target"):
        parser.add_argument("--" + side, required=True)
        parser.add_argument("--" + side + "-token-file", required=True, type=Path)
    args = parser.parse_args()
    try:
        src = Notebook(args.source, args.source_token_file)
        dst = Notebook(args.target, args.target_token_file)
        if src.base == dst.base:
            raise ValueError("source and target must differ")
        migrate(src, dst)
    except (ValueError, KeyError, OSError, URLError) as exc:
        parser.exit(1, f"Migration stopped: {exc}\n")
