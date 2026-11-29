#!/bin/bash
# Test install.sh + `fpm self update` inside Docker containers against a mock release server.
# Usage: scripts/test-installers.sh [image ...]   (default: debian, ubuntu, alpine, fedora)
set -u
ROOT=$(cd "$(dirname "$0")/.." && pwd)
FIX=$(mktemp -d)
NET=fpm-inst-net
MOCK=fpm-mock
IMAGES=("$@")
[ ${#IMAGES[@]} -eq 0 ] && IMAGES=(debian:12-slim ubuntu:22.04 alpine:3.20 fedora:40)

case "$(uname -m)" in x86_64|amd64) ARCH=amd64 ;; *) ARCH=arm64 ;; esac
sh "$ROOT/scripts/installers/make-fixtures.sh" "$FIX" "$ARCH" || exit 1

cleanup() { docker rm -f $MOCK >/dev/null 2>&1; docker network rm $NET >/dev/null 2>&1; rm -rf "$FIX"; }
trap cleanup EXIT
docker network create $NET >/dev/null 2>&1
docker run -d --rm --name $MOCK --network $NET -v "$FIX":/srv:ro -w /srv python:3-alpine python -m http.server 8000 >/dev/null || exit 1
sleep 2

FAILED=0
for img in "${IMAGES[@]}"; do
    echo "=== $img"
    prep=':'
    case "$img" in
        debian*|ubuntu*) prep='apt-get update -qq >/dev/null && apt-get install -y -qq curl ca-certificates python3 python3-venv >/dev/null 2>&1' ;;
        fedora*) prep='dnf install -y -q python3 gawk >/dev/null 2>&1' ;;
        alpine*) prep='sed -i s/https/http/ /etc/apk/repositories; apk add -q python3 >/dev/null 2>&1' ;;  # busybox wget/tar/awk, no curl
    esac
    docker run --rm --platform linux/$ARCH --network $NET \
        -e FPM_RELEASE_BASE_URL=http://$MOCK:8000/dl -e FPM_API_URL=http://$MOCK:8000/api/latest \
        -v "$ROOT/install.sh":/install.sh:ro -v "$ROOT/scripts/installers/run-cases.sh":/run-cases.sh:ro -v "$ROOT/scripts/installers/pty-drive.py":/pty-drive.py:ro \
        "$img" sh -c "$prep; sh /run-cases.sh" || FAILED=1
done
if [ $# -eq 0 ]; then
    echo "=== pip wrapper (fpm-cli) in python:3"
    # Build the wheel on the host (containers may not trust a corporate TLS proxy), stamped as 9.9.9.
    rm -rf "$FIX/pkg" "$FIX/wheel"; cp -r "$ROOT/pip-package" "$FIX/pkg"
    sed -i.bak 's/^__version__ = ".*"/__version__ = "9.9.9"/' "$FIX/pkg/fpm_pkg/__init__.py"
    sed -i.bak 's/^version = ".*"/version = "9.9.9"/' "$FIX/pkg/pyproject.toml"
    python3 -m pip wheel --no-deps -q -w "$FIX/wheel" "$FIX/pkg" >/dev/null 2>&1 || { echo "  could not build wheel on host"; FAILED=1; }
    docker run --rm --platform linux/$ARCH --network $NET \
        -e FPM_RELEASE_BASE_URL=http://$MOCK:8000/dl \
        -v "$FIX/wheel":/wheel:ro -v "$ROOT/scripts/installers/run-pip.sh":/run-pip.sh:ro \
        python:3-slim sh /run-pip.sh || FAILED=1
fi
if [ -z "${SKIP_POWERSHELL:-}" ] && [ $# -eq 0 ]; then
    echo "=== powershell (install.ps1 on Linux pwsh 7.4)"
    PWSH_ARCH=x64; [ "$ARCH" = arm64 ] && PWSH_ARCH=arm64
    PWSH_URL="https://github.com/PowerShell/PowerShell/releases/download/v7.4.6/powershell-7.4.6-linux-$PWSH_ARCH.tar.gz"
    docker run --rm --platform linux/$ARCH --network $NET \
        -e FPM_RELEASE_BASE_URL=http://$MOCK:8000/dl -e FPM_API_URL=http://$MOCK:8000/api/latest \
        -e DOTNET_SYSTEM_GLOBALIZATION_INVARIANT=1 \
        -v "$ROOT/install.ps1":/install.ps1:ro -v "$ROOT/scripts/installers/run-cases.ps1":/run-cases.ps1:ro \
        ubuntu:22.04 sh -c "apt-get update -qq >/dev/null && apt-get install -y -qq curl ca-certificates libicu70 >/dev/null 2>&1 \
            && mkdir -p /opt/pwsh && curl -fsSL $PWSH_URL | tar -xz -C /opt/pwsh && chmod +x /opt/pwsh/pwsh \
            && /opt/pwsh/pwsh -NoProfile -File /run-cases.ps1" || FAILED=1
fi
[ $FAILED -eq 0 ] && echo "ALL INSTALLER TESTS PASSED" || echo "SOME INSTALLER TESTS FAILED"
exit $FAILED
