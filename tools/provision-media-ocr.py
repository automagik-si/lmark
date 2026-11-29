#!/usr/bin/env python3
"""Install the locked private OCR and decoder environment on linux-64."""

import hashlib
import json
import os
from pathlib import Path
import re
import stat
import subprocess

LOCK = Path(__file__).with_name("media-ocr-linux-64.lock")
CHANNEL = "https://conda.anaconda.org/conda-forge/"
MANIFEST = "manifest.json"


def sha256(path):
    with path.open("rb") as file:
        return hashlib.file_digest(file, "sha256").hexdigest()


def install(root):
    # Never write through an unexpected directory or replace an existing pin.
    if root.resolve(strict=True) != root or stat.S_IMODE(root.stat().st_mode) != 0o700:
        raise SystemExit("verifier must be a real mode-0700 directory")
    tools = root / "tools"
    tools.mkdir(mode=0o700, exist_ok=True)
    if tools.is_symlink() or not tools.is_dir() or tools.stat().st_mode & 0o022:
        raise SystemExit("unsafe verifier tools directory")
    install = tools / "ocr"
    install.mkdir(mode=0o700)
    cache = install / "provisioning"
    cache.mkdir()
    package_dir = cache / "packages"
    package_dir.mkdir()
    archives = []
    for line in LOCK.read_text().splitlines():
        if line.startswith("#") or not line:
            continue
        expected, url = line.split()
        if not re.fullmatch(r"[a-f0-9]{64}", expected) or not url.startswith(CHANNEL):
            raise SystemExit("invalid package pin")
        relative = url.removeprefix(CHANNEL)
        if not re.fullmatch(r"(linux-64|noarch)/[a-zA-Z0-9_.!+-]+\.(conda|tar\.bz2)", relative):
            raise SystemExit("invalid package URL")
        dest = package_dir / Path(relative).name
        if dest.exists():
            raise SystemExit("duplicate package archive")
        print(f"Downloading {dest.name}", flush=True)
        subprocess.run([
            "curl", "--disable", "--proto", "=https", "--fail", "--silent",
            "--show-error", "--retry", "2", "--output", str(dest), url,
        ], check=True)
        if sha256(dest) != expected:
            raise SystemExit(f"package checksum mismatch for {dest.name}")
        archives.append(dest.as_uri())
    explicit = cache / "explicit.txt"
    explicit.write_text("@EXPLICIT\n" + "\n".join(archives) + "\n")
    prefix = install / "env"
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
                files[rel] = {"sha256": "sha256:" + sha256(file)}
            elif not stat.S_ISDIR(info.st_mode):
                raise SystemExit(f"unsupported package file: {rel}")
    manifest = install / MANIFEST
    with manifest.open("x") as file:
        json.dump({
            "version": "media-tools/1",
            "packages_sha256": "sha256:" + sha256(LOCK),
            "commands": commands,
            "versions": versions,
            "tessdata": tessdata,
            "files": files,
        }, file, sort_keys=True, separators=(",", ":"))
        file.write("\n")
    print(f"manifest sha256:{sha256(manifest)}")


if __name__ == "__main__":
    os.umask(0o077)
    install(Path.home() / ".local/share/lmark/verifier")
