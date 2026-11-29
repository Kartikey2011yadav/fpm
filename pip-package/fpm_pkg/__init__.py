"""fpm-cli: Fast Package Manager for Python — binary wrapper.

On first run this downloads the fpm release that matches this package's version,
verifies its SHA256 against the release's checksums.txt, and caches the native
binary. All arguments are then passed through to it.

Environment:
  FPM_RELEASE_BASE_URL   mirror of <base>/v<version>/<asset> (default: GitHub releases)
"""

import hashlib
import io
import os
import platform
import stat
import sys
import tarfile
import tempfile
import urllib.request
import zipfile

__version__ = "0.1.0"  # stamped from the git tag at publish time

REPO = "Kartikey2011yadav/fpm"
GUARD_ENV = "FPM_PIP_WRAPPER_ACTIVE"


def get_platform():
    system = platform.system().lower()
    machine = platform.machine().lower()
    if system not in ("darwin", "linux", "windows"):
        raise RuntimeError(f"Unsupported OS: {system}")
    if machine in ("x86_64", "amd64"):
        arch = "amd64"
    elif machine in ("aarch64", "arm64"):
        arch = "arm64"
    else:
        raise RuntimeError(f"Unsupported architecture: {machine}")
    return system, arch


def asset_name(version, os_name, arch):
    ext = "zip" if os_name == "windows" else "tar.gz"
    return f"fpm-{version}-{os_name}-{arch}.{ext}"


def base_url():
    return os.environ.get("FPM_RELEASE_BASE_URL", f"https://github.com/{REPO}/releases/download").rstrip("/")


def binary_dirs():
    """Candidate cache dirs, most preferred first. Never the scripts dir: the
    console script is also called `fpm`, so using it would recurse forever."""
    dirs = [os.path.join(os.path.dirname(os.path.abspath(__file__)), "bin")]
    if platform.system() == "Windows":
        root = os.environ.get("LOCALAPPDATA") or os.path.expanduser("~")
    elif platform.system() == "Darwin":
        root = os.path.expanduser("~/Library/Caches")
    else:
        root = os.environ.get("XDG_CACHE_HOME") or os.path.expanduser("~/.cache")
    dirs.append(os.path.join(root, "fpm-cli", __version__))
    return dirs


def binary_name():
    return "fpm.exe" if platform.system() == "Windows" else "fpm"


def _http_get(url):
    req = urllib.request.Request(url, headers={"User-Agent": "fpm-cli"})
    with urllib.request.urlopen(req, timeout=120) as resp:
        return resp.read()


def parse_checksum(text, asset):
    for line in text.splitlines():
        parts = line.split()
        if len(parts) == 2 and parts[1].lstrip("*") == asset:
            return parts[0].lower()
    raise RuntimeError(f"no checksum listed for {asset}")


def extract_binary(data, asset, name):
    """Return the bytes of `name` from the archive (matched by base name only)."""
    if asset.endswith(".zip"):
        with zipfile.ZipFile(io.BytesIO(data)) as zf:
            for member in zf.namelist():
                if os.path.basename(member) == name:
                    return zf.read(member)
    else:
        with tarfile.open(fileobj=io.BytesIO(data), mode="r:gz") as tf:
            for member in tf.getmembers():
                if member.isfile() and os.path.basename(member.name) == name:
                    return tf.extractfile(member).read()
    raise RuntimeError(f"{name} not found in {asset}")


def download_binary(version=None):
    version = version or __version__
    os_name, arch = get_platform()
    asset = asset_name(version, os_name, arch)
    base = f"{base_url()}/v{version}"
    print(f"Downloading fpm {version} ({asset})...", file=sys.stderr)

    data = _http_get(f"{base}/{asset}")
    want = parse_checksum(_http_get(f"{base}/checksums.txt").decode(), asset)
    got = hashlib.sha256(data).hexdigest()
    if got != want:
        raise RuntimeError(f"checksum mismatch for {asset}: expected {want}, got {got}")
    binary = extract_binary(data, asset, binary_name())

    last_err = None
    for d in binary_dirs():
        try:
            os.makedirs(d, exist_ok=True)
            fd, tmp = tempfile.mkstemp(dir=d, prefix=".fpm-")
            with os.fdopen(fd, "wb") as f:
                f.write(binary)
            os.chmod(tmp, os.stat(tmp).st_mode | stat.S_IXUSR | stat.S_IXGRP | stat.S_IXOTH)
            dest = os.path.join(d, binary_name())
            os.replace(tmp, dest)
            return dest
        except OSError as e:
            last_err = e
    raise RuntimeError(f"cannot store the fpm binary: {last_err}")


def find_binary():
    for d in binary_dirs():
        p = os.path.join(d, binary_name())
        if os.path.isfile(p) and os.access(p, os.X_OK):
            return p
    return download_binary()


def main():
    if os.environ.get(GUARD_ENV):
        print("fpm-cli: refusing to start recursively (wrapper re-entered itself)", file=sys.stderr)
        sys.exit(1)
    try:
        binary = find_binary()
    except Exception as e:  # network, checksum, unsupported platform
        print(f"fpm-cli: could not obtain the fpm binary: {e}", file=sys.stderr)
        print(f"Install manually: https://github.com/{REPO}#installation", file=sys.stderr)
        sys.exit(1)

    os.environ[GUARD_ENV] = "1"
    if platform.system() == "Windows":
        import subprocess

        sys.exit(subprocess.run([binary] + sys.argv[1:]).returncode)
    os.execv(binary, [binary] + sys.argv[1:])


if __name__ == "__main__":
    main()
