#!/bin/sh
# fpm installer (POSIX sh) — downloads, verifies and installs the fpm binary.
#
#   curl -fsSL https://raw.githubusercontent.com/Kartikey2011yadav/fpm/main/install.sh | sh
#   curl -fsSL .../install.sh | sh -s -- --yes --bin-dir ~/bin
#
# After installing, the interactive setup wizard (`fpm setup`) is started when the
# installed fpm supports it and a terminal is available. Unknown options are
# forwarded to `fpm setup`.
#
# Environment:
#   FPM_INSTALL_DIR        where to put the binary (default: /usr/local/bin if writable, else ~/.local/bin)
#   FPM_VERSION            version to install, e.g. 0.3.0 (default: latest)
#   FPM_RELEASE_BASE_URL   mirror of <base>/v<version>/<asset>  (default: GitHub releases)
#   FPM_API_URL            URL returning {"tag_name": "vX.Y.Z"} (default: GitHub API)
#   FPM_INSECURE_SKIP_VERIFY=1  skip checksum verification (not recommended)
#   NO_COLOR               disable colors

set -eu

REPO="Kartikey2011yadav/fpm"
BASE_URL="${FPM_RELEASE_BASE_URL:-https://github.com/${REPO}/releases/download}"
API_URL="${FPM_API_URL:-https://api.github.com/repos/${REPO}/releases/latest}"
VERSION="${FPM_VERSION:-}"
BIN_DIR="${FPM_INSTALL_DIR:-}"
ASSUME_YES=0
MODIFY_PATH=1
SETUP_ARGS=""

if [ -z "${NO_COLOR:-}" ] && [ -t 1 ]; then
    GREEN='\033[0;32m'; YELLOW='\033[1;33m'; RED='\033[0;31m'; BOLD='\033[1m'; DIM='\033[2m'; NC='\033[0m'
else
    GREEN=''; YELLOW=''; RED=''; BOLD=''; DIM=''; NC=''
fi

info() { printf '  %b✓%b %s\n' "$GREEN" "$NC" "$1"; }
warn() { printf '  %b●%b %s\n' "$YELLOW" "$NC" "$1" >&2; }
err()  { printf '  %b✗%b %s\n' "$RED" "$NC" "$1" >&2; }
die()  { err "$1"; exit 1; }

usage() {
    cat <<'EOF'
fpm installer

Usage: install.sh [options] [-- fpm-setup-options]

  -y, --yes             Non-interactive: use recommended defaults
      --version VER     Install a specific version (default: latest)
      --bin-dir DIR     Install the binary into DIR
      --no-modify-path  Do not edit shell profile files
  -h, --help            Show this help

Any other option is passed to `fpm setup` (e.g. --advanced, --features a,b).
See the header of this script for supported environment variables.
EOF
}

while [ $# -gt 0 ]; do
    case "$1" in
        -y|--yes) ASSUME_YES=1 ;;
        --version) [ $# -ge 2 ] || die "--version needs a value"; VERSION="$2"; shift ;;
        --version=*) VERSION="${1#--version=}" ;;
        --bin-dir) [ $# -ge 2 ] || die "--bin-dir needs a value"; BIN_DIR="$2"; shift ;;
        --bin-dir=*) BIN_DIR="${1#--bin-dir=}" ;;
        --no-modify-path) MODIFY_PATH=0 ;;
        -h|--help) usage; exit 0 ;;
        --) shift; break ;;
        *) SETUP_ARGS="$SETUP_ARGS $1" ;;
    esac
    shift
done
# Everything after `--` goes to setup verbatim.
for a in "$@"; do SETUP_ARGS="$SETUP_ARGS $a"; done

# ── platform ────────────────────────────────────────────────────────────────

detect_platform() {
    os=$(uname -s | tr '[:upper:]' '[:lower:]')
    arch=$(uname -m)
    case "$arch" in
        x86_64|amd64) arch=amd64 ;;
        aarch64|arm64) arch=arm64 ;;
        *) die "Unsupported architecture: $arch" ;;
    esac
    case "$os" in
        linux|darwin) ;;
        mingw*|msys*|cygwin*) die "On Windows use PowerShell: irm https://raw.githubusercontent.com/${REPO}/main/install.ps1 | iex" ;;
        *) die "Unsupported OS: $os" ;;
    esac
    PLATFORM="${os}-${arch}"
}

# ── http helpers ────────────────────────────────────────────────────────────

fetch() { # fetch URL [OUTFILE]; prints to stdout when no OUTFILE
    if command -v curl >/dev/null 2>&1; then
        if [ $# -ge 2 ]; then curl -fsSL "$1" -o "$2"; else curl -fsSL "$1"; fi
    elif command -v wget >/dev/null 2>&1; then
        if [ $# -ge 2 ]; then wget -q -O "$2" "$1"; else wget -q -O - "$1"; fi
    else
        die "Need curl or wget to download fpm"
    fi
}

sha256_of() {
    if command -v sha256sum >/dev/null 2>&1; then sha256sum "$1" | awk '{print $1}'
    elif command -v shasum >/dev/null 2>&1; then shasum -a 256 "$1" | awk '{print $1}'
    elif command -v openssl >/dev/null 2>&1; then openssl dgst -sha256 "$1" | awk '{print $NF}'
    else return 1
    fi
}

latest_version() {
    json=$(fetch "$API_URL") || die "Could not look up the latest version from $API_URL (set FPM_VERSION to skip)"
    v=$(printf '%s' "$json" | sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"v\{0,1\}\([^"]*\)".*/\1/p' | head -n 1)
    [ -n "$v" ] || die "Could not parse the latest version from $API_URL"
    printf '%s' "$v"
}

# ── directories ─────────────────────────────────────────────────────────────

choose_bin_dir() {
    [ -n "$BIN_DIR" ] && return
    if [ -d /usr/local/bin ] && [ -w /usr/local/bin ]; then
        BIN_DIR=/usr/local/bin
    else
        BIN_DIR="$HOME/.local/bin"
    fi
}

# ── PATH ────────────────────────────────────────────────────────────────────

on_path() { case ":$PATH:" in *":$1:"*) return 0 ;; *) return 1 ;; esac; }

profile_for_shell() {
    case "$(basename "${SHELL:-/bin/sh}")" in
        zsh) echo "${ZDOTDIR:-$HOME}/.zshrc" ;;
        fish) echo "$HOME/.config/fish/config.fish" ;;
        bash)
            if [ -f "$HOME/.bashrc" ]; then echo "$HOME/.bashrc"
            elif [ -f "$HOME/.bash_profile" ]; then echo "$HOME/.bash_profile"
            else echo "$HOME/.profile"; fi ;;
        *) echo "$HOME/.profile" ;;
    esac
}

setup_path() {
    on_path "$BIN_DIR" && return 0
    profile=$(profile_for_shell)
    if [ "$MODIFY_PATH" -eq 0 ]; then
        warn "$BIN_DIR is not on PATH. Add it to $profile yourself."
        return 0
    fi
    if [ -f "$profile" ] && grep -qF "$BIN_DIR" "$profile" 2>/dev/null; then
        info "PATH entry already present in $profile"
        return 0
    fi
    mkdir -p "$(dirname "$profile")"
    case "$(basename "${SHELL:-/bin/sh}")" in
        fish) line="set -gx PATH \"$BIN_DIR\" \$PATH" ;;
        *) line="export PATH=\"$BIN_DIR:\$PATH\"" ;;
    esac
    printf '\n# fpm\n%s\n' "$line" >> "$profile"
    info "Added $BIN_DIR to PATH in $profile"
    NEED_SOURCE="$profile"
}

# ── main ────────────────────────────────────────────────────────────────────

main() {
    detect_platform
    choose_bin_dir

    printf '\n  %bfpm%b — Fast Package Manager for Python  %b(%s)%b\n\n' "$BOLD" "$NC" "$DIM" "$PLATFORM" "$NC"

    if [ -z "$VERSION" ]; then
        info "Looking up latest version..."
        VERSION=$(latest_version)
    fi
    VERSION="${VERSION#v}"

    asset="fpm-${VERSION}-${PLATFORM}.tar.gz"
    tmp=$(mktemp -d 2>/dev/null || mktemp -d -t fpm)
    trap 'rm -rf "$tmp"' EXIT INT TERM

    info "Downloading fpm ${VERSION} (${asset})..."
    fetch "${BASE_URL}/v${VERSION}/${asset}" "$tmp/$asset" \
        || die "Download failed: ${BASE_URL}/v${VERSION}/${asset}"

    if [ "${FPM_INSECURE_SKIP_VERIFY:-0}" = 1 ]; then
        warn "Skipping checksum verification (FPM_INSECURE_SKIP_VERIFY=1)"
    else
        fetch "${BASE_URL}/v${VERSION}/checksums.txt" "$tmp/checksums.txt" \
            || die "Could not download checksums.txt; refusing to install unverified binary"
        want=$(awk -v f="$asset" '$2 == f || $2 == "*" f {print $1; exit}' "$tmp/checksums.txt")
        [ -n "$want" ] || die "No checksum listed for $asset"
        got=$(sha256_of "$tmp/$asset") || die "No sha256 tool found (sha256sum/shasum/openssl)"
        [ "$got" = "$want" ] || die "Checksum mismatch for $asset (expected $want, got $got)"
        info "Integrity verified (SHA256)"
    fi

    command -v tar >/dev/null 2>&1 || die "tar is required"
    mkdir -p "$tmp/x"
    tar -xzf "$tmp/$asset" -C "$tmp/x" || die "Could not extract $asset"
    [ -f "$tmp/x/fpm" ] || die "Archive did not contain an fpm binary"
    chmod +x "$tmp/x/fpm"

    mkdir -p "$BIN_DIR" 2>/dev/null || true
    if [ -w "$BIN_DIR" ]; then
        mv -f "$tmp/x/fpm" "$BIN_DIR/fpm"
    else
        warn "$BIN_DIR is not writable; trying sudo"
        command -v sudo >/dev/null 2>&1 || die "Cannot write to $BIN_DIR (re-run with --bin-dir ~/.local/bin)"
        sudo mkdir -p "$BIN_DIR" && sudo mv -f "$tmp/x/fpm" "$BIN_DIR/fpm" || die "Could not install to $BIN_DIR"
    fi
    info "Installed $BIN_DIR/fpm"

    NEED_SOURCE=""
    setup_path

    # Hand over to the setup wizard when this fpm has one.
    if "$BIN_DIR/fpm" setup --help >/dev/null 2>&1; then
        KNOWN=""
        [ "$MODIFY_PATH" -eq 0 ] && KNOWN="--no-modify-path"
        interactive=0
        if [ "$ASSUME_YES" -eq 0 ] && (: </dev/tty) 2>/dev/null; then interactive=1; fi
        if [ "$interactive" -eq 1 ]; then
            # shellcheck disable=SC2086
            FPM_BIN_DIR="$BIN_DIR" "$BIN_DIR/fpm" setup --from-installer $KNOWN $SETUP_ARGS </dev/tty \
                || warn "fpm setup did not complete; run 'fpm setup' later"
        else
            # shellcheck disable=SC2086
            FPM_BIN_DIR="$BIN_DIR" "$BIN_DIR/fpm" setup --from-installer --yes $KNOWN $SETUP_ARGS \
                || warn "fpm setup did not complete; run 'fpm setup' later"
        fi
    elif [ -n "${SETUP_ARGS# }" ]; then
        warn "This fpm version has no setup wizard; ignored options:${SETUP_ARGS}"
    fi

    printf '\n  %bfpm is ready.%b  %s\n\n' "$GREEN$BOLD" "$NC" "$("$BIN_DIR/fpm" version 2>/dev/null || true)"
    printf '  Try:  fpm init myproject && cd myproject && fpm install requests\n'
    if [ -n "$NEED_SOURCE" ]; then
        printf '  %bOpen a new shell or run:  . %s%b\n' "$DIM" "$NEED_SOURCE" "$NC"
    fi
    printf '\n'
}

main
