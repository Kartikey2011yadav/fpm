# Installation Guide

## Quick Install (Recommended)

macOS / Linux (any POSIX `sh`, including Alpine/busybox):

```bash
curl -fsSL https://raw.githubusercontent.com/Kartikey2011yadav/fpm/main/install.sh | sh
```

Windows (PowerShell 5.1+):

```powershell
irm https://raw.githubusercontent.com/Kartikey2011yadav/fpm/main/install.ps1 | iex
```

The installer detects your platform, downloads the release archive, **verifies its SHA256**
against the release's `checksums.txt` (it refuses to install if verification fails), installs
the binary and adds it to your `PATH`. It never edits anything outside the install directory
and your shell profile.

Options (`install.sh`):

| Option | Meaning |
|--------|---------|
| `-y`, `--yes` | Non-interactive, recommended defaults |
| `--version X.Y.Z` | Install a specific version |
| `--bin-dir DIR` | Install the binary into `DIR` |
| `--no-modify-path` | Do not edit shell profile files |

```bash
curl -fsSL .../install.sh | sh -s -- --yes --version 0.3.0 --bin-dir ~/bin
```

Environment variables (both installers): `FPM_INSTALL_DIR`, `FPM_VERSION`,
`FPM_RELEASE_BASE_URL` (mirror laid out as `<base>/v<version>/<asset>`, for air-gapped or
proxied networks), `FPM_API_URL` (latest-version lookup), `FPM_INSECURE_SKIP_VERIFY=1`
(skips checksum verification; not recommended). PowerShell also honours `FPM_NO_MODIFY_PATH=1`.

### Express or Advanced

After the binary is installed, the setup wizard (`fpm setup`) runs when a terminal is available
(it re-attaches to `/dev/tty`, so it works under `curl | sh`):

- **Express** — recommended settings, one confirmation.
- **Advanced** — choose the binary, cache, data, Python, config and tool-bin directories,
  single- vs multi-user mode, whether to trust the OS certificate store (corporate TLS inspection),
  and **which features to include**. Unselected feature groups (e.g. the git-like environment
  version control) are not available in your fpm; `fpm features enable <id>` brings them back.

Non-interactive installs (`--yes`, no terminal, CI) get Express plus any flags, e.g.:

```bash
curl -fsSL .../install.sh | sh -s -- --yes --cache-dir /data/fpm/cache --no-features vcs,audit
```

Run `fpm setup` again whenever you want to change your choices.

Update later with `fpm self update` (or `fpm self update --version X.Y.Z`); it verifies the
checksum and leaves the existing binary untouched if anything fails.

## All Installation Methods

| Method | Command | Best for |
|--------|---------|----------|
| Install script | `curl ... \| sh` / `irm ... \| iex` | Most users |
| pip | `pip install fpm-cli` | Python developers |
| Go | `go install .../cmd/fpm@latest` | Go developers |
| Homebrew | `brew install kartikey2011yadav/tap/fpm` | macOS users |
| Docker | `docker run ghcr.io/kartikey2011yadav/fpm` | Containers/CI |
| From source | `git clone && make build` | Contributors |

---

## pip

```bash
pip install fpm-cli
```

This installs a thin Python wrapper. On first run it downloads the native binary that
matches the package version, verifies its SHA256, caches it, and then replaces itself with
the binary (`FPM_RELEASE_BASE_URL` selects a mirror).

Works on: macOS, Linux, Windows (Intel and ARM).

---

## Go

```bash
go install github.com/Kartikey2011yadav/fpm/cmd/fpm@latest
```

Requires Go 1.25+. The binary is placed in `$GOPATH/bin/`.

---

## Homebrew (macOS/Linux)

```bash
brew install kartikey2011yadav/tap/fpm
```

Updates:
```bash
brew upgrade fpm
```

---

## Docker

```bash
# Run directly
docker run --rm -v $(pwd):/io ghcr.io/kartikey2011yadav/fpm install -s requests

# Use in Dockerfile
COPY --from=ghcr.io/kartikey2011yadav/fpm:latest /fpm /usr/local/bin/fpm
```

Multi-arch: supports `linux/amd64` and `linux/arm64`.

---

## From Source

```bash
git clone https://github.com/Kartikey2011yadav/fpm.git
cd fpm
make build
./bin/fpm --version
```

Cross-compile for all platforms:
```bash
make build-all
# Outputs: bin/fpm-linux-amd64, bin/fpm-darwin-arm64, etc.
```

---

## Custom Installation Paths

### Via Interactive Installer

Run `curl ... | bash` and select "Custom" mode. You'll be prompted for:
- Binary path (`/usr/local/bin` vs `~/.local/bin` vs custom)
- Cache directory (package downloads, metadata)
- Data directory (Python versions, tools)
- Tool bin directory (tool executables)

### Via Environment Variables

```bash
# Set before running installer
FPM_INSTALL_DIR=/custom/bin curl ... | bash --yes

# Or configure after install
fpm config set cache.dir /data/fpm-cache
```

| Variable | Purpose | Default |
|----------|---------|---------|
| `FPM_INSTALL_DIR` | Binary location | `~/.local/bin` |
| `FPM_CACHE_DIR` | Cache directory | `~/.cache/fpm` |
| `FPM_DATA_DIR` | Data directory | `~/.local/share/fpm` |
| `FPM_CONFIG_DIR` | Config directory | `~/.config/fpm` |
| `FPM_TOOL_BIN_DIR` | Tool executables | `~/.local/bin` |

---

## Platform Compatibility

| Platform | Architecture | Status |
|----------|-------------|--------|
| macOS | Apple Silicon (M1/M2/M3/M4) | Supported |
| macOS | Intel | Supported |
| Linux | x86_64 | Supported |
| Linux | ARM64 (Raspberry Pi, AWS Graviton) | Supported |
| Windows | x86_64 | Supported |
| Docker | linux/amd64, linux/arm64 | Supported |
| JupyterHub | Per-user install | Supported |
| Multi-user systems | Per-user or system-wide | Supported |

---

## Special Environments

### JupyterHub / JupyterLab

The installer auto-detects JupyterHub (`$JUPYTERHUB_USER`) and installs per-user:

```bash
# In a Jupyter terminal
curl -fsSL https://raw.githubusercontent.com/Kartikey2011yadav/fpm/main/install.sh | bash --yes
```

Binary goes to `~/.local/bin/fpm`, no sudo needed.

### Multi-user Systems

For shared systems (university clusters, shared servers):

**Per-user install (no sudo):**
```bash
FPM_INSTALL_DIR=~/.local/bin curl ... | bash --yes
```

**System-wide install (admin):**
```bash
sudo FPM_INSTALL_DIR=/usr/local/bin curl ... | bash --yes
```

### Docker / CI

```bash
# Minimal one-liner for Dockerfiles
RUN curl -fsSL https://raw.githubusercontent.com/Kartikey2011yadav/fpm/main/install-simple.sh | sh

# Or copy from the official image (faster, no network)
COPY --from=ghcr.io/kartikey2011yadav/fpm:latest /fpm /usr/local/bin/fpm
```

### VPN / Corporate Proxy

If TLS verification fails during install (VPN intercepting HTTPS):

```bash
# After install, configure fpm for VPN:
export FPM_ALLOW_INSECURE_HOST=pypi.org,files.pythonhosted.org
```

---

## Verifying Installation

```bash
fpm -v                # Print version
fpm repair            # Check all directories and configuration
fpm config show       # Display all paths and settings
```

---

## Uninstallation

```bash
# Remove binary
rm $(which fpm)

# Remove all data (cache, config, tools, managed Pythons)
rm -rf ~/.cache/fpm
rm -rf ~/.local/share/fpm
rm -rf ~/.config/fpm

# Remove PATH entry from shell profile (if added)
# Edit ~/.bashrc or ~/.zshrc and remove the fpm line
```

---

## Updating

```bash
# Self-update (downloads latest release)
fpm self update

# Or re-run installer
curl -fsSL https://raw.githubusercontent.com/Kartikey2011yadav/fpm/main/install.sh | bash --yes

# Or via package manager
brew upgrade fpm               # Homebrew
pip install --upgrade fpm-cli  # pip
go install .../cmd/fpm@latest  # Go
```

---

For maintainer release workflows, see [docs/releasing.md](../releasing.md).

---

## Troubleshooting

### "Permission denied" during install

```bash
# Use per-user install (no sudo needed)
FPM_INSTALL_DIR=~/.local/bin curl ... | bash --yes
```

### "command not found" after install

Your shell doesn't see `~/.local/bin`. Add to PATH:

```bash
# bash
echo 'export PATH="$HOME/.local/bin:$PATH"' >> ~/.bashrc && source ~/.bashrc

# zsh
echo 'export PATH="$HOME/.local/bin:$PATH"' >> ~/.zshrc && source ~/.zshrc

# fish
echo 'set -gx PATH "$HOME/.local/bin" $PATH' >> ~/.config/fish/config.fish
```

### pip install fails with "not found"

The package `fpm-cli` needs to be published to PyPI first (happens on first release).
Until then, use the install script or `go install`.

### Docker image not found

Published on first release. Until then, build locally:
```bash
docker build -t fpm:local .
docker run --rm fpm:local --version
```
