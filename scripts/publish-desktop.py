"""Validate both native artifacts offline. Only --publish changes releases."""
import argparse
import base64
import hashlib
import json
from pathlib import Path
import re
import subprocess
import tempfile
import zipfile

ROOT = Path(__file__).resolve().parents[1]
REPO = "zhangwei1763-oss/cineloom"
MANIFEST = "desktop-update.json"
FULL = {"windows-amd64": "CineLoom-Windows-x64-Portable.zip",
        "darwin-arm64": "CineLoom-macOS-arm64.zip"}


def require(ok, reason):
    if not ok:
        raise RuntimeError(reason)


def version_key(v):
    m = re.fullmatch(r"v(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-beta\.([1-9]\d*))?", v)
    require(m, "Invalid release version: " + v)
    return tuple(int(n or 0) for n in m.groups())


def payload(path):
    return json.loads(base64.b64decode(json.loads(path.read_bytes())["payload"], validate=True))


def digest(path):
    with path.open("rb") as stream:
        return "sha256:" + hashlib.file_digest(stream, "sha256").hexdigest()


def check(directory, version, commit):
    beta = bool(version_key(version)[3])
    key = ROOT / "desktop-update.pub"
    feeds, packages = {}, []
    for platform, filename in FULL.items():
        folder = directory / platform
        full = folder / filename
        tag = ("updates-beta-" if beta else "updates-") + platform
        manifest = folder / MANIFEST
        archive = folder / f"CineLoom-{platform}-{version}-{commit[:12]}.zip"
        subprocess.run(["go", "run", "./cmd/update-release", "verify-cineloom",
                        key, manifest, platform, archive], cwd=ROOT / "backend", check=True)
        data = payload(manifest)
        require((data["version"], data["commit"], data.get("channel", "")) ==
                (version, commit, "beta" if beta else ""), "Wrong build/channel")
        url = f"https://github.com/{REPO}/releases/download/{tag}/"
        require(list(data["platforms"]) == [platform] and
                data["platforms"][platform]["url"] == url + archive.name, "Wrong feed URL")
        exe = "CineLoom.exe" if platform.startswith("windows") else "CineLoom.app/Contents/MacOS/CineLoom"
        with zipfile.ZipFile(archive) as signed, zipfile.ZipFile(full) as portable:
            binary = signed.read(exe)
            require(binary == portable.read(exe) and key.read_bytes().strip() in binary
                    and (url + MANIFEST).encode() in binary and version.encode() in binary,
                    "Full and signed builds must carry the correct verification key, feed and version")
            require(portable.testzip() is None, "Corrupt full package")
        packages.append(full)
        feeds[tag] = (archive, manifest)
    sources = list((directory / "darwin-arm64").glob("*ffmpeg*tar.gz"))
    require(len(sources) == 1 and sources[0].stat().st_size, "Missing FFmpeg source packet")
    return feeds, packages + sources


def gh(*args):
    return subprocess.check_output(["gh", *args], cwd=ROOT, text=True)


def assets(tag):
    return {a["name"]: a.get("digest") for a in json.loads(
        gh("api", f"repos/{REPO}/releases/tags/{tag}"))["assets"]}


def upload(tag, file, replace=False):
    expected = digest(file)
    current = assets(tag)
    if current.get(file.name) == expected:
        return
    require(replace or file.name not in current, f"Conflicting immutable asset: {file.name}")
    gh("release", "upload", tag, file, "-R", REPO, *(["--clobber"] if replace else []))
    require(assets(tag).get(file.name) == expected, f"Remote digest mismatch: {file.name}")


def publish(feeds, packages, version, commit):
    beta = bool(version_key(version)[3])
    tags = set(gh("api", "--paginate", f"repos/{REPO}/releases?per_page=100",
                  "--jq", ".[].tag_name").splitlines())
    with tempfile.TemporaryDirectory() as tmp:
        prior = {}
        for tag, (_, manifest) in feeds.items():
            if tag not in tags or MANIFEST not in assets(tag):
                continue
            old = Path(tmp) / tag / MANIFEST
            old.parent.mkdir()
            gh("release", "download", tag, "-R", REPO, "-p", MANIFEST, "-D", old.parent)
            previous = payload(old)["version"]
            require(bool(version_key(previous)[3]) == beta and
                    (version_key(previous) < version_key(version) or
                     old.read_bytes() == manifest.read_bytes()), "Refusing downgrade or changed version")
            prior[tag] = old

        def ensure(tag):
            if tag not in tags:
                flags = ["--prerelease"] if beta or tag != version else []
                gh("release", "create", tag, "-R", REPO, "--target", commit,
                   "--latest=false", "--title", "CineLoom " + tag,
                   "--notes-file", ROOT / "UPDATE_NOTES.md", *flags)

        for tag, (archive, _) in feeds.items():
            ensure(tag)
            upload(tag, archive)
        ensure(version)
        for package in packages:
            upload(version, package)
        changed = []
        try:
            for tag, (_, manifest) in feeds.items():
                if tag in prior and prior[tag].read_bytes() == manifest.read_bytes():
                    continue
                changed.append(tag)
                upload(tag, manifest, True)
        except Exception:
            for tag in reversed(changed):
                try:
                    if tag in prior:
                        upload(tag, prior[tag], True)
                    elif MANIFEST in assets(tag):
                        gh("release", "delete-asset", tag, MANIFEST, "-R", REPO, "-y")
                except Exception as err:
                    print("MANUAL FEED RESTORE REQUIRED:", tag, err)
            raise
        if not beta:
            ensure("windows-latest")
            upload("windows-latest", packages[0], True)
            gh("release", "edit", version, "-R", REPO, "--latest")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--publish", action="store_true")
    args = parser.parse_args()
    version = (ROOT / "VERSION").read_text().strip()
    commit = subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=ROOT, text=True).strip()
    feeds, packages = check(ROOT / "artifacts", version, commit)
    print("Validated", version, commit, *feeds)
    if args.publish:
        publish(feeds, packages, version, commit)
