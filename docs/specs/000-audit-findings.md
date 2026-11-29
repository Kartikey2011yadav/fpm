# 000 — Audit Findings (2026-11-27)

Method: built and ran everything locally (macOS arm64, Go 1.26.4) and in Docker 29.9.3,
hit the live GitHub/PyPI/ghcr/Homebrew endpoints, and ran each install channel in a sandbox
(`HOME=/tmp/...`). Code-level findings come from a read-through of resolver/installer/venv/
lock/snapshot/depgraph/tool packages.

## 1. What works

| Check | Result |
|-------|--------|
| `go build ./...`, `go vet ./...` | OK |
| `go test ./... -short -count=1` | All 21 test packages pass (~15 s) |
| `Dockerfile` (scratch image, multi-arch) | Builds |
| `Dockerfile.test.offline` | Builds; `fpm version`, `fpm venv` work inside |
| Homebrew tap (`Kartikey2011yadav/homebrew-tap`) | Formula at v0.3.0 with real sha256 |
| ghcr image | Tags 0.2.0, 0.2.1, 0.3.0, latest exist |
| PyPI `fpm-cli` 0.3.0 | Published |

## 2. Installation channels — broken

Real release assets (v0.3.0): `fpm-0.3.0-<os>-<arch>.tar.gz` (`.zip` on Windows) + `checksums.txt`.
Every installer except Homebrew assumes a **raw binary** asset.

| # | Channel | Defect | Severity |
|---|---------|--------|----------|
| I1 | `install.sh` | Requests `fpm-0.3.0-darwin-arm64` and `releases/latest/download/fpm-darwin-arm64` → both **404**. Verified: script exits "Download failed". Also fails checksum step (checksums are for archives). | Blocker |
| I2 | `install.ps1` | Requests `fpm-v0.3.0-windows-amd64.exe` / `.exe` fallback → 404 (assets are `.zip`). | Blocker |
| I3 | PyPI `fpm-cli` | Same raw-binary URL → 404. Worse: `find_binary()` treats its own console script (`<venv>/bin/fpm`) as "the binary" and `subprocess.run`s itself forever → **fork bomb** (1,763 processes spawned in my test; killed). | Blocker / safety |
| I4 | `fpm self update` | Finds `.tar.gz` asset but writes the archive itself over the executable (no extraction) → would corrupt the install. | Blocker |
| I5 | `go install github.com/kartikeyyadav/fpm/cmd/fpm@latest` (documented) | Module path `kartikeyyadav` ≠ GitHub owner `Kartikey2011yadav` → proxy 404. | High |
| I6 | Docs/Homebrew hint `brew install kartikeyyadav/tap/fpm` | Wrong owner; real tap is `kartikey2011yadav/tap`. | Medium |
| I7 | `curl … \| bash` interactivity | Script sets `NONINTERACTIVE=true` when stdin is not a TTY. Under `curl \| bash` stdin is the pipe, so the interactive menu **can never appear** via the documented command. | High |
| I8 | Custom Data dir | Installer lets user choose a data dir but only writes `[cache] dir` to config.toml. `config.DataDir()` reads only `FPM_DATA_DIR` env → choice is silently ignored. Same for tool-bin and config dirs. | High |
| I9 | `[cache] dir` in config.toml | Only honored where code uses `cfg.Cache.Dir`; `snapshot`, `repair`, `python/discovery`, `cache.New(config.CacheDir())` ignore it. | Medium |
| I10 | `docker-compose.yml` | `golang:1.22-alpine` but `go.mod` requires 1.25 → dev/test services fail. | Low |
| I11 | `Dockerfile.test*` | `uv`/`conda` installs end in `\|\| true`; in the built image neither exists, so coexistence tests can't run. | Low |
| I12 | Installer UX gaps | No feature selection; no proxy/cert (Zscaler) option; no shell-completion step; no uninstall; no mirror/air-gapped override of the release URL; arrow-key menu uses a fragile single-char `read`. | Feature gap |

## 3. Product/engine findings relevant to layering

| # | Finding | Where |
|---|---------|-------|
| E1 | Resolver is a **greedy FIFO**, not PubGrub (docs/memory say PubGrub): picks highest version, no backtracking. `ResolverOptions.Scanner` is stored but never read, so **installed packages never constrain a new install**. | `internal/resolver/resolver.go:74-154` |
| E2 | The motivating bug is silent: installing `p` (needs `y==2`) over `x` (needs `y==1`) replaces `y/` with v2, leaves stale `y-1.dist-info`, and x breaks at import time. No warning. | `internal/cli/install_impl.go:312-328` |
| E3 | `fpm install` rewrites `fpm.lock` from **only the packages staged in this run** → lockfile loses previously locked packages. (Reproduce with a test before fixing.) | `install_impl.go:383-391` |
| E4 | `fpm install` never creates console-script entry points (`InstallScripts` has no callers). Windows variant writes `.bat` text into a `.exe`. | `internal/installer/scripts.go` |
| E5 | `fpm tool` shells out to `python -m pip` inside a venv created without pip → fails; doesn't use CAS/resolver. | `internal/tool/tool.go` |
| E6 | Resolver ignores extras, evaluates markers with an empty environment, hard-codes Python "311", downloads whole wheels for metadata, and has **no tests**. | resolver |
| E7 | Everything assumes a flat, name-keyed site-packages: lockfile, depgraph, snapshot, journal, ref tracker, scanner, uninstall (prefix match `foo` vs `foo_bar`). | multiple |
| E8 | `internal/env/pth.go` ("layers" via `.pth`) is dead code and will collide with the new vocabulary. | `internal/env/pth.go` |

## 4. Test-coverage gaps

No tests: resolver, client, cache GC end-to-end, installer scripts, `install_impl` swap logic,
`uninstallPackage`, snapshot restore, `self update`, install.sh/ps1, Docker images.
E2E scripts (`scripts/test-*.sh`) need live PyPI and are not run in CI.
CI only runs `go test` — it never exercises the installers or a built image.
