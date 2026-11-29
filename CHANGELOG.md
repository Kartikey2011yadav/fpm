# Changelog

All notable changes to fpm will be documented in this file.

## [Unreleased]

### Fixed
- **Installers:** `install.sh`, `install.ps1` and the `fpm-cli` pip wrapper requested raw binaries that
  releases never contained (404); they now download the release archive and verify it against `checksums.txt`
- **pip wrapper fork bomb:** `fpm-cli` treated its own console script as the native binary and re-executed itself
  endlessly; the binary now lives in a separate cache dir and a re-entry guard aborts recursion
- **`fpm self update`** wrote the downloaded archive over the executable; it now extracts the binary, verifies
  the checksum, and replaces atomically (Windows: rename-aside)
- `fpm version` printed to stderr; it now prints to stdout
- Go module path is now `github.com/Kartikey2011yadav/fpm` so `go install` resolves

### Changed
- **Resolver rewritten** as a backtracking solver (it was a greedy single pass that never backtracked and ignored
  what was installed). Evaluates environment markers and extras against the real target, skips pre-releases by default.
- **`fpm install` no longer silently breaks installed packages:** if a new install would change a package another
  installed package requires, it stops with `Dependency conflict` and names the dependent (e.g. `x 1.0 (installed)`).
- `fpm install` says "Requirements already satisfied" instead of reinstalling.

### Fixed
- **Console scripts were never created** by `fpm install`; entry points (`black`, `pytest`, ...) now get launchers in the
  venv `bin`/`Scripts`, removed again by `fpm remove` (only launchers fpm itself wrote). Windows launchers are real
  `.cmd` + script files instead of batch text in a `.exe`.
- **`foo` could match `foo_bar`** when removing a package or marking it as installed by fpm; dist-info names are now matched exactly.
- **`fpm.lock` was overwritten** with only the packages installed in that run, dropping everything else; it is now merged.

### Added
- `fpm check`: report missing or incompatible requirements across the installed environment (`--json` supported)
- The resolver fetches package metadata via PEP 658 (`<wheel>.metadata`, a few KB) instead of downloading whole wheels,
  and honours each file's `Requires-Python`
- `[network] ca-bundle` / `FPM_CA_BUNDLE` / `fpm setup --ca-bundle`: extra CA certificates (corporate TLS inspection) added to the system roots; replaces the never-implemented `system-certs`
- **`fpm setup`** wizard with Express and Advanced modes (directories, multi-user, system certs, features);
  `install.sh`/`install.ps1` hand over to it and it works under `curl | sh` via `/dev/tty`
- **Feature selection:** `fpm features list|enable|disable|reset`; disabled groups (`vcs`, `tools`, `audit`,
  `build`, `pip-compat`) disappear from `--help` and explain how to re-enable
- `[paths]` and `[features]` in `config.toml`; custom data/python/tool-bin directories chosen at install
  time now actually take effect (previously silently ignored); `config-dir` pointer for a custom config dir
- `install.sh` is POSIX `sh` (works on Alpine), supports `--yes/--version/--bin-dir/--no-modify-path`,
  `FPM_RELEASE_BASE_URL` / `FPM_API_URL` mirrors, and is idempotent
- `fpm self update --version X.Y.Z`
- Docker-based installer test matrix (`scripts/test-installers.sh`): Debian, Ubuntu, Alpine, Fedora, PowerShell, pip
- Specs and plans in `docs/specs/`

## [0.3.0] - 2026-07-14

### Added
- **Git-like workflow commands:** `fpm status`, `fpm log`, `fpm tag`, `fpm stash`,
  `fpm revert`, `fpm blame`, `fpm cherry-pick`, `fpm bisect`, `fpm branch`
- **Shell completion:** `fpm completion bash/zsh/fish/powershell`
- **Documentation command:** `fpm docs [topic]` with 8 inline topics
- **Operation journal:** all install/remove operations recorded for history/revert
- **Pre-flight permission checks** with user-friendly error hints
- **Streaming SHA256 verification** during wheel downloads
- **Windows PowerShell installer** (`install.ps1`)
- **Comprehensive test suite:** 34 depgraph tests, 10 snapshot tests, 10 E2E scenarios
- **Git-inspired feature roadmap** (`docs/roadmap-git-features.md`)

### Fixed
- **TLS on corporate networks:** removed `breml/rootcerts` that broke Zscaler/enterprise proxies
- **`fpm python install` 404s:** now queries GitHub API dynamically for python-build-standalone
- **`remove -p` purging all dependencies:** fallback orphan detection no longer runs when graph has data
- **Windows `UnlockFileEx` crash:** fixed API argument order (access violation)
- **Depgraph race condition:** lock held during entire Load (read+parse) and Save (write lock)
- **Dangling references blocking GC:** validates environment paths exist before considering "in use"
- **Branch switch race:** acquires venv lock during switch
- **Snapshot restore race:** acquires venv lock during CleanSitePackages

### Changed
- HTTP timeout increased from 30s to 5min (large wheels like numpy/torch)
- CI uses `go-version-file: "go.mod"` instead of `"stable"`
- golangci-lint action upgraded to v7 (supports golangci-lint v2)
- Docker image tags forced lowercase
- GoReleaser action upgraded to v6
- All gofmt issues resolved across codebase
- PyPI package renamed from `fpm-pkg` to `fpm-cli`

## [0.2.1] - 2026-07-13

### Fixed
- CI pipeline fixes (golangci-lint version, Go version)
- Homebrew workflow trigger (tag push instead of release event)
- Docker lowercase tags

## [0.2.0] - 2026-07-13

### Added
- Pre-commit hooks (`.githooks/pre-commit`)
- `.golangci.yml` configuration
- Security hardening (crypto/rand, response limits, atomic cache write)
- Self-update SHA256 verification
- Install script SHA256 verification

## [0.1.0] - 2026-06-07

### Added
- Initial release
- Package install/remove/sync/lock
- PubGrub dependency resolver
- Content-addressable storage with reflink/hardlink
- Environment snapshots (create/restore/diff)
- Cross-manager awareness (pip, uv, conda, poetry, pdm)
- Immutable version pinning
- Smart dependency tracking (requested vs transitive)
- Autoremove orphaned dependencies
- Vulnerability scanning (OSV)
- Multi-platform support (macOS, Linux, Windows)
