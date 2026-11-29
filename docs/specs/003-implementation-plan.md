# 003 — Implementation Plan

Order is chosen so each phase ships value and unblocks the next. Every task: tests first/with the
change, docs (module README + root README + CLI table) updated, `go vet ./...` clean, short commits.

## Phase 0 — Make existing channels work (unblocks everything, ~1–2 days)

| # | Task | Verify |
|---|------|--------|
| 0.1 | Rename Go module to `github.com/Kartikey2011yadav/fpm` (imports, ldflags, Dockerfile, goreleaser, docs, brew hint) | `make build test`; `go install …@main` from clean GOPATH |
| 0.2 | Shared archive helper `internal/selfupdate` (download, checksum, extract tar.gz/zip, zip-slip guard, atomic replace; Windows rename trick); rewrite `fpm self update` on it | httptest release server unit tests |
| 0.3 | Rewrite install.sh asset handling (archive + checksums) + `FPM_RELEASE_BASE_URL`; read prompts from `/dev/tty` | Docker matrix against mock server |
| 0.4 | Rewrite install.ps1 (zip) | windows-latest CI job |
| 0.5 | pip wrapper: no self-recursion, binary in `fpm_pkg/bin`, archive download, re-entry guard | venv test asserts ≤2 procs |
| 0.6 | docker-compose Go version; Dockerfile.test fail-loud for uv/conda | `docker compose build` |
| 0.7 | Post-release smoke CI job (install.sh on ubuntu/macos, pip, brew) | runs on tag |

## Phase 1 — Setup wizard & features (~3–4 days)

1. `internal/config`: `[paths]` + `[features]`; single source of truth for dirs; precedence tests.
2. `internal/features`: catalogue, registry, enable/disable, locked core; wire `Execute()`; disabled-command message; gate journal/auto-snapshot on `vcs`.
3. `internal/setup`: prompt engine (scripted-stdin testable), express/advanced flows, receipt writer, PATH/completion step.
4. `fpm setup`, `fpm features …`, `fpm self uninstall`.
5. Slim install.sh/ps1 → bootstrap → `fpm setup`; flags passthrough.
6. Docker installer test matrix (debian/alpine/fedora) incl. pty-driven interactive run.
7. Docs: `docs/guides/installation.md`, `docs/reference/{cli,configuration}.md`, `internal/{setup,features}/README.md`, root README.

## Phase 2 — Correct resolver foundations (~4–5 days, prerequisite for layers)

**Status: complete.** Backtracking resolver + installed-aware conflicts, PEP 658 metadata + Requires-Python, lockfile merge, console scripts (+ Windows launcher), exact-name dist-info matching, `fpm check`. Tests: `internal/resolver`, `internal/installer`, `internal/cli/install_e2e_test.go` (fake PyPI end to end).

1. Fake PyPI index test harness (`internal/testutil/pypi`).
2. Resolver: backtracking, extras, real marker env, Requires-Python, metadata via PEP 658 / range requests (avoid full wheel download), tests.
3. `check-installed` (structured conflicts; `fpm check`); fix E2 silent-swap by refusing/prompting.
4. Fix E3 (lockfile merge instead of overwrite) with regression test; exact-name uninstall; console-script generation + Windows launcher fix.

## Phase 3 — Layers Tier 1 (~5–7 days)

1. `internal/layer`: model, on-disk layout, create/remove/list, per-layer lock + depgraph.
2. Installer/resolver plumbed with target dir + layer-only solve.
3. Wrappers (`-S -s` + addsitedir), `fpm run --layer`, `layer exec|shell`, bin exposure, collision handling.
4. Conflict prompt in `fpm install` (+ `[layers] on-conflict`), `--layer` flag, `layer promote`.
5. Lockfile `[[layer]]`, pyproject `[tool.fpm.layers]`, snapshot/journal/ref-tracker/GC layer awareness.
6. `fpm layer kernel` (Jupyter), `fpm tool` re-based on layers.
7. Tests: unit + real-python integration + race; E2E script; docs (`docs/concepts/isolated-layers.md`, guides, README).

## Phase 4 — Layers Tier 2 (scoped import) — only if Q1 says notebooks need `import x`

Import hook + pure-Python-only guard, then evaluate Tier 3 worker proxy.

## Definition of done (every phase)
`make test` + `go test -race ./internal/{depgraph,layer,cache}` + `go vet ./...` + golangci-lint clean;
Docker image builds and passes smoke script; docs synced per CLAUDE.md; CHANGELOG entry.

## Risks
- Greedy resolver replacement is the largest unknown; scope it behind the fake-index tests.
- Windows behaviour (launchers, self-replace, links) can only be fully validated in CI.
- Module rename invalidates cached `go install` paths; announce in CHANGELOG.
