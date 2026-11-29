#!/usr/bin/env python3
"""Install the locked private OCR and decoder environment on linux-64."""

import fcntl
import hashlib
import json
import os
from pathlib import Path
import re
import stat
import subprocess
from urllib.parse import quote, unquote
from uuid import uuid4

LOCK = Path(__file__).with_name("media-ocr-linux-64.lock")
CHANNEL = "https://conda.anaconda.org/conda-forge/"
MANIFEST = "manifest.json"


def sha256(path):
    with path.open("rb") as file:
        return hashlib.file_digest(file, "sha256").hexdigest()


def real_directory(path, mode=0o700):
    path.mkdir(mode=mode, exist_ok=True)
    info = path.lstat()
    if not stat.S_ISDIR(info.st_mode) or info.st_uid != os.getuid() or info.st_mode & 0o022:
        raise SystemExit(f"unsafe verifier directory: {path.name}")


def install_tools(root):
    if root.resolve(strict=True) != root or stat.S_IMODE(root.stat().st_mode) != 0o700:
        raise SystemExit("verifier must be a real mode-0700 directory")
    tools = root / "tools"
    install = tools / "ocr"
    cache = install / "provisioning"
    package_dir = cache / "packages"
    for directory in [tools, install, cache, package_dir]:
        real_directory(directory)
    with os.fdopen(os.open(cache / "lock", os.O_CREAT | os.O_RDWR | os.O_NOFOLLOW, 0o600), "r+") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        provision(install, cache, package_dir)


def provision(install, cache, package_dir):
    manifest = install / MANIFEST
    if manifest.exists() or manifest.is_symlink():
        raise SystemExit("the tool manifest already exists")
    archives = []
    for line in LOCK.read_text().splitlines():
        if line.startswith("#") or not line:
            continue
        expected, url = line.split()
        if not re.fullmatch(r"[a-f0-9]{64}", expected) or not url.startswith(CHANNEL):
            raise SystemExit("invalid package pin")
        encoded = url.removeprefix(CHANNEL)
        relative = unquote(encoded)
        if (not re.fullmatch(r"(linux-64|noarch)/[a-zA-Z0-9_.!+-]+\.(conda|tar\.bz2)", relative)
                or encoded not in (relative, quote(relative, safe="/"))):
            raise SystemExit("invalid package URL")
        dest = package_dir / Path(relative).name
        if dest.as_uri() in archives:
            raise SystemExit("duplicate package archive")
        if dest.is_symlink() or (dest.exists() and (not dest.is_file() or sha256(dest) != expected)):
            raise SystemExit(f"unsafe or changed package archive: {dest.name}")
        if not dest.exists():
            pending = cache / f"download-{uuid4().hex}"
            print(f"Downloading {dest.name}", flush=True)
            subprocess.run([
                "curl", "--disable", "--proto", "=https", "--fail", "--silent",
                "--show-error", "--retry", "2", "--output", str(pending), url,
            ], check=True)
            if sha256(pending) != expected:
                raise SystemExit(f"package checksum mismatch for {dest.name}")
            pending.rename(dest)
        archives.append(dest.as_uri())
    explicit = cache / f"explicit-{uuid4().hex}.txt"
    explicit.write_text("@EXPLICIT\n" + "\n".join(archives) + "\n")
    prefix = install / "env"
    if prefix.exists() or prefix.is_symlink():
        prefix.rename(cache / f"incomplete-env-{uuid4().hex}")
    subprocess.run([
        "micromamba", "create", "--yes", "--no-rc", "--offline", "--copy",
        "--root-prefix", str(cache / "mamba"), "--prefix", str(prefix),
        "--file", str(explicit),
    ], env={**os.environ, "XDG_CACHE_HOME": str(cache)}, check=True)

    commands = {
        "ffmpeg": "env/bin/ffmpeg",
        "ffprobe": "env/bin/ffprobe",
        "tesseract": "env/bin/tesseract",
    }
    tessdata = "env/share/tessdata"
    if not (install / tessdata / "eng.traineddata").is_file():
        raise SystemExit("locked Tesseract environment has no English trained data")
    versions = {}
    for name, rel in commands.items():
        flag = "--version" if name == "tesseract" else "-version"
        version = subprocess.check_output([str(install / rel), flag], text=True)
        versions[name] = version.splitlines()[0]
        print(versions[name])

    files = {}
    for directory, dirs, names in os.walk(prefix):
        for name in sorted(dirs + names):
            file = Path(directory) / name
            rel = str(file.relative_to(install))
            info = file.lstat()
            if info.st_mode & (stat.S_ISUID | stat.S_ISGID):
                raise SystemExit(f"privileged file mode for {rel}")
            if file.is_symlink():
                if not file.resolve(strict=True).is_relative_to(prefix):
                    raise SystemExit(f"package link escapes the environment: {rel}")
                files[rel] = {"link": os.readlink(file)}
            elif stat.S_ISREG(info.st_mode):
                file.chmod(stat.S_IMODE(info.st_mode) & ~0o022)
                files[rel] = {"sha256": "sha256:" + sha256(file)}
            elif stat.S_ISDIR(info.st_mode):
                file.chmod(stat.S_IMODE(info.st_mode) & ~0o022)
            else:
                raise SystemExit(f"unsupported package file: {rel}")
    temporary_manifest = cache / f"manifest-{uuid4().hex}.json"
    with temporary_manifest.open("x") as file:
        json.dump({
            "version": "media-tools/1",
            "packages_sha256": "sha256:" + sha256(LOCK),
            "commands": commands,
            "versions": versions,
            "tessdata": tessdata,
            "files": files,
        }, file, sort_keys=True, separators=(",", ":"))
        file.write("\n")
    temporary_manifest.rename(manifest)
    print(f"manifest sha256:{sha256(manifest)}")


if __name__ == "__main__":
    os.umask(0o077)
    install_tools(Path.home() / ".local/share/lmark/verifier")
