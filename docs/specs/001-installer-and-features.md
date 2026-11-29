# 001 — Installer, Setup Wizard & Feature Selection

## Goals

1. Every install channel works (install.sh, install.ps1, pip, brew, go install, Docker, `self update`).
2. Two modes, same on every OS:
   - **Express** — recommended defaults, one confirmation.
   - **Advanced** — choose binary dir, cache dir, data dir, config dir, tool-bin dir, Python install dir,
     single/multi-user mode, TLS/proxy options, **and which features to include**.
3. Unselected features are absent from the system: not in `--help`, not registered, and `fpm features list`
   shows the complete catalogue with on/off state.
4. Everything the installer asks is also available as flags/env for CI (`--yes`, `--advanced` equivalents).

## Design

### 1. Thin bootstrap + `fpm setup` wizard (recommended)

`install.sh` / `install.ps1` only: detect platform → download the **archive** → verify SHA256 →
extract → place binary → run `fpm setup` (re-attaching `/dev/tty` when piped). All prompts and
config writing live in Go (`internal/setup`), so they are identical on macOS/Linux/Windows,
unit-testable with scripted stdin, and re-runnable any time (`fpm setup`) by brew/pip/go-install users.

Bootstrap flags (forwarded to `fpm setup`): `--yes`, `--express`, `--advanced`, `--prefix DIR`,
`--cache-dir`, `--data-dir`, `--config-dir`, `--tool-bin-dir`, `--features a,b,c`,
`--no-features x`, `--no-modify-path`, `--version vX.Y.Z`, `--system-certs`.
Env: `FPM_RELEASE_BASE_URL` (mirror / air-gapped / tests), `FPM_INSTALL_DIR`, `FPM_NO_TTY`.

### 2. Wizard flow

```
Welcome → Mode: [Express (recommended)] [Advanced]
Express  : show resolved defaults → confirm → install
Advanced : 1 binary dir  2 cache dir  3 data dir  4 config dir  5 tool-bin dir
           6 mode (single-user | multi-user shared cache)
           7 network (system certs / proxy / index URL)
           8 FEATURES checklist  (space/number toggle, a=all, n=none, enter=done)
           9 PATH + shell completion
           → summary → confirm
```
Prompts: stdlib line-based (number select, `y/N`, comma list) — no new vendored deps.
Optional follow-up: arrow-key mode via `golang.org/x/term` when TTY is raw-capable.

### 3. Persisting choices (fixes I8/I9)

New `[paths]` and `[features]` tables in user `config.toml` (+ `install-receipt.json`):

```toml
[paths]
cache = "/data/fpm/cache"
data  = "/data/fpm/data"
tool-bin = "/home/u/.local/bin"
python = "/data/fpm/python"

[features]
enabled = ["core", "vcs", "tools", "audit", "layers"]   # absent => recommended set
```
Resolution order (unchanged): CLI > env (`FPM_*`) > project > user config > system > defaults.
`config.CacheDir()/DataDir()/BinDir()/ToolsDir()/PythonInstallDir()` become the **single** source
of truth and consult the loaded user config (lazy, cached); all `cfg.Cache.Dir` call sites and direct
`config.CacheDir()` call sites then agree. Config dir itself stays at the platform default (bootstrap
problem); a custom config dir is supported by a one-line pointer file `config-dir` at the default
location.

### 4. Feature catalogue

| Feature id | Commands | Default | Notes |
|-----------|----------|---------|-------|
| `core` (locked on) | install, remove, list, lock, sync, venv, run, cache, config, python, self, setup, features, version, completion, docs, repair, tree, init | on | cannot be disabled |
| `vcs` | snapshot, branch, tag, stash, revert, cherry-pick, bisect, blame, log, status, journal/auto-snapshot recording | on | "git-like versioning" |
| `tools` | tool install/run/list/uninstall | on | |
| `audit` | audit | on | |
| `build` | build, publish | on | |
| `pip-compat` | pip | on | |
| `layers` | layer, `--layer` flags (spec 002) | on once shipped | |
| `multiuser` | shared cache, permission repair paths | off | enabled by Advanced mode 6 |

Mechanism: each optional command registers via `registerFeature("vcs", cmd)`; `Execute()` loads config,
then `rootCmd.RemoveCommand` for disabled features (and `--layer`-style flags are only added when enabled).
Invoking a disabled command (e.g. through a stale alias) prints:
`'fpm snapshot' is part of feature 'vcs', which is disabled. Enable with: fpm features enable vcs`.
Behavioural hooks are gated too: with `vcs` off, installs do not write journal/auto-snapshot entries.
Disabling never deletes data; re-enabling restores access.

New commands: `fpm features list|enable <id>|disable <id>|reset`, `fpm setup [--advanced|--express]`,
`fpm self uninstall` (reads install-receipt; removes binary/PATH line, asks before deleting data).

Binary size reduction via Go build tags (`-tags lite`) is **out of scope** for v1; revisit if requested.

### 5. Fixes bundled with this spec

- Release-asset handling in install.sh / install.ps1 / pip wrapper / `self update` (extract from archive; verify against `checksums.txt`; Windows self-replace via rename-then-write).
- pip wrapper: store the binary in `fpm_pkg/bin/` (never `<venv>/bin/fpm`), guard against re-entry (`FPM_WRAPPER_ACTIVE`).
- Module path → `github.com/Kartikey2011yadav/fpm` (imports, ldflags in Makefile/.goreleaser/Dockerfile, docs, brew hint).
- Fix docker-compose Go version; make `Dockerfile.test*` fail loudly (or document) when uv/conda are missing.

## Test plan

| Layer | What |
|-------|------|
| Go unit | `internal/setup`: table-driven scripted-stdin tests for express, advanced, invalid input, EOF, `--yes`; `internal/features`: registry, enable/disable, locked core; `config`: `[paths]` precedence + env override; archive extraction (tar.gz/zip, path-traversal rejection); `self update` against `httptest` release server |
| Installer scripts | Mock release server (python `http.server`, real archives + checksums) selected via `FPM_RELEASE_BASE_URL`; run install.sh under `script`/pty in Docker for debian, alpine (busybox sh!), fedora; assert interactive path works under `curl \| bash`; tamper checksum → must abort |
| PowerShell | `install.ps1` in `windows-latest` CI job against the same mock server; pwsh-on-Linux smoke in Docker |
| Release gate | New CI job after a tag: download real release via install.sh on ubuntu+macos, run `fpm version`, `fpm venv`, `fpm install -s six` |
| Packaging | pip wrapper test in venv with mock URL (assert no recursion, process count ≤ 2); brew formula `brew audit`/`test` in tap CI |

## Open questions

1. Confirm: **Go-based wizard (`fpm setup`) + thin scripts** vs. keeping all logic in bash/PowerShell.
2. Which commands belong to `vcs`? (Proposal above puts `status` and `log` in `vcs`; `status` is also useful for drift without versioning.)
3. Should "Express" turn everything on, or leave `multiuser` off and `layers` on? (Proposal: everything except `multiuser`.)
