#!/bin/sh
# Build a fake GitHub-style release tree for installer tests.
# Usage: make-fixtures.sh OUTDIR [ARCH]   (ARCH: amd64|arm64, default: host)
# Layout: OUTDIR/dl/v<ver>/{fpm-<ver>-linux-<arch>.tar.gz,checksums.txt}, OUTDIR/api/latest
# Versions: 9.9.8 (older), 9.9.9 (latest), 9.9.7 (checksum deliberately wrong)
set -eu
OUT="$1"
ARCH="${2:-}"
if [ -z "$ARCH" ]; then
    case "$(uname -m)" in x86_64|amd64) ARCH=amd64 ;; *) ARCH=arm64 ;; esac
fi
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
MODULE=github.com/Kartikey2011yadav/fpm
sha() { if command -v sha256sum >/dev/null 2>&1; then sha256sum "$1" | awk '{print $1}'; else shasum -a 256 "$1" | awk '{print $1}'; fi; }

rm -rf "$OUT"; mkdir -p "$OUT/api"
for v in 9.9.7 9.9.8 9.9.9; do
    d="$OUT/dl/v$v"; mkdir -p "$d/stage"
    (cd "$ROOT" && CGO_ENABLED=0 GOOS=linux GOARCH="$ARCH" go build \
        -ldflags "-s -w -X $MODULE/internal/cli.Version=$v" -o "$d/stage/fpm" ./cmd/fpm)
    asset="fpm-$v-linux-$ARCH.tar.gz"
    tar -czf "$d/$asset" -C "$d/stage" fpm
    # Windows zip fixture: contains the linux binary named fpm.exe (only for PowerShell-on-Linux tests)
    zasset="fpm-$v-windows-amd64.zip"
    cp "$d/stage/fpm" "$d/stage/fpm.exe" && (cd "$d/stage" && zip -q "../$zasset" fpm.exe)
    rm -rf "$d/stage"
    if [ "$v" = 9.9.7 ]; then
        { echo "0000000000000000000000000000000000000000000000000000000000000000  $asset"
          echo "0000000000000000000000000000000000000000000000000000000000000000  $zasset"; } > "$d/checksums.txt"
    else
        { echo "$(sha "$d/$asset")  $asset"; echo "$(sha "$d/$zasset")  $zasset"; } > "$d/checksums.txt"
    fi
done
printf '{"tag_name":"v9.9.9"}' > "$OUT/api/latest"
echo "fixtures ready in $OUT (linux/$ARCH)"
