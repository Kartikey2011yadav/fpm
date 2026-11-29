# 002 — Isolated Dependency Layers

## Problem

Package `x` needs `numpy==2.5`; the user wants `numpy==2.5.4` for notebooks. Today fpm resolves
globally, ignores what is installed (E1), and installing `p` that needs a different `y` silently
swaps `y` under `x` (E2). Users must compromise or debug for hours.

## Goal

A **layer** is a private, version-pinned closure for one or more root packages (e.g. `x` + numpy 2.5 +
everything x needs). The main environment never sees the layer's dependencies, so the user can install
any `numpy` in the main env without conflict, and installing into the main env can never break `x`.

Disk cost is near zero: layer packages are linked from the content-addressable store
(reflink/hardlink), so a second numpy version costs one more CAS entry, not a copy per environment.

## Honest constraint: one process, one version of a native module

Python keeps one `sys.modules['numpy']` per process, and C extensions (numpy, torch, …) hold
process-global state. Two numpy versions in one process is unsafe (objects crossing the boundary fail
`isinstance`, C-API tables clash). Therefore isolation comes in tiers:

| Tier | Isolation | How `x` is used | Safe for native deps? | Ships |
|------|-----------|-----------------|-----------------------|-------|
| **1 Process** | Separate `sys.path` per entry point | CLI scripts of x, `fpm run --layer x …`, `fpm layer exec x -- python script.py`, `fpm layer shell x`, **Jupyter kernel for the layer** | Yes | v1 |
| **2 Scoped import** | Import hook gives modules *inside layer packages* their own copies; main env's `import numpy` is untouched | `import x` from the main interpreter / notebook | Pure-Python closure only; fpm refuses (or warns with `--force`) if a conflicting package contains `.so/.pyd` | v2 |
| **3 Worker proxy** | x runs in a layer subprocess, notebook gets a proxy | `x = fpm.layers.load("x")` from main notebook, with native deps | Yes, but data crosses a process boundary (pickle/Arrow) | v3 (optional) |

Exact meaning of "user can access only package x": in Tier 1 the layer's *dependencies* are never
importable from the main env; `x` is reachable through its entry points / layer kernel. Tier 2/3 let
`import x` work in the main env without exposing x's dependencies.

## UX

```
$ fpm install p
✗ p needs y>=2, but installed x needs y==1.
  How do you want to resolve this?
   1) Install p in its own isolated layer          (x and main env untouched)
   2) Move x into an isolated layer, install p in main
   3) Install p anyway and upgrade y (x may break)
   4) Cancel
$ fpm install x --layer            # explicit; layer name defaults to x
$ fpm install --layer x "numpy==2.5" x==1.4   # extra pins inside the layer
$ fpm layer list | show x | remove x | upgrade x | promote x   # promote = move back into main
$ fpm layer exec x -- python script.py
$ fpm layer shell x
$ fpm layer kernel x               # registers Jupyter kernelspec "fpm-layer-x"
$ fpm run --layer x -- cmd
```
Non-interactive (`--yes`, CI): conflict policy from `[layers] on-conflict = "ask|isolate|upgrade|fail"`
(default `ask`; non-TTY falls back to `fail` with the same explanation + hint).
`fpm list` shows main packages plus a `LAYER` section; `fpm tree --layer x`.

## Design

### On-disk layout
```
<venv>/.fpm/layers/<name>/
    layer.json        # name, roots, python tag, created, tier, bin names, resolution digest
    site-packages/    # linked from CAS
    bin/              # entry-point wrappers (also exposed in <venv>/bin)
    depgraph.json     # per-layer graph (reuses internal/depgraph unchanged)
    .fpm.lock         # per-layer install lock
```
Keeping a per-layer *directory* means depgraph, scanner, installer, uninstall and the venv lock all work
**unchanged** when pointed at the layer's `site-packages` — the least invasive path (E7).

### Resolution
- The layer solve uses only the layer roots + their pins; the main env is not an input.
- Prerequisite (Phase 1): make the resolver correct — backtracking solver (true PubGrub or
  backjumping), extras, markers against the real target environment, real Python version, `Requires-Python`,
  and a **check-installed** pass producing structured conflict errors (`x` requires `y==1`, found `y 2.0`).
  This pass is what powers the "How do you want to resolve?" prompt, and is useful on its own as `fpm check`.

### Entry points & isolation (Tier 1)
- Implement real console-script generation for `fpm install` (E4) — fix Windows launchers.
- Layer wrapper = tiny launcher using the venv's Python with `-S -s` plus explicit
  `site.addsitedir(<layer>/site-packages)` so `.pth` files work, and **excludes the main site-packages**
  by default (`[layers] see-main = false`; opt-in `true` appends it *after* the layer).
- `fpm run --layer`, `exec`, `shell` set the same environment.
- Jupyter kernelspec `argv` = layer launcher `-m ipykernel_launcher`; layer auto-includes `ipykernel`.

### Cross-cutting changes
| Subsystem | Change |
|-----------|--------|
| lockfile | New `[[layer]]` tables (`name`, `roots`, packages with hashes); lockfile format version bump; reader accepts old files |
| pyproject | `[tool.fpm.layers.<name>] dependencies = [...]` |
| RefTracker/GC | Key `envPath#layer:<name>`; layer dirs are real paths so existing "env exists" check passes |
| Snapshot | `SnapshotPackage.Layer` (empty = main); restore/diff/drift per layer; old snapshots load as main |
| Journal | `Entry.Layer` field; `revert` is layer-aware |
| Depgraph | One graph file per layer (no schema change) |
| Scanner/cross-manager | Scan layer dirs separately; main-env scan unchanged |
| Uninstall | Exact-name dist-info matching (fixes `foo` vs `foo_bar`) |
| `fpm tool` | Re-implement on top of layers (CAS, no pip dependency, fixes E5): a tool = layer + exposed bin |
| `env/pth.go` | Delete dead code to avoid vocabulary clash (E8) |
| Windows | Hardlink/copy fallback; `.cmd`/`.exe` launcher shim; path-length checks |

### Edge cases to cover
Same package in two layers at different versions; layer root removed while dependents exist; Python
upgrade in venv (layers carry python tag → require `fpm layer rebuild`); partial install failure
(staged swap, no half layer); concurrent installs into the same layer (lock); layer name collisions;
console-script name collisions between layers/main (error with `--as`); wheels with `.data/scripts`;
editable installs; `--system` mode (layers unsupported → clear error); multi-user shared cache permissions.

## Test plan
- **Offline fixture index**: Go `httptest` PyPI simple-API server serving tiny synthetic wheels
  built in-test (`x` needs `y==1`, `p` needs `y==2`, native-flagged package). Removes network dependence and
  gives the resolver its first tests.
- Unit: resolver backtracking/conflicts (table-driven), check-installed, layer create/remove/promote,
  lockfile round-trip with layers + old-format read, snapshot/restore per layer, ref-tracker/GC with layer keys.
- Integration (Go, real venv + real python): install x in layer, assert `python -c 'import y'` fails in main
  and succeeds via layer exec with the pinned version; install p in main afterwards; both work.
- E2E script (`scripts/test-layers-e2e.sh`, network): numpy 2.x pin in layer vs newer numpy in main.
- Race tests for per-layer locking.

## Open questions

1. **Primary use case**: CLI/app packages and process-level use (Tier 1), or must `import x` work inside the
   same notebook kernel (Tier 2/3)? This decides priority; Tier 1 is solid and fast to ship.
2. Default conflict behavior on `fpm install p`: ask (proposed) or auto-isolate?
3. Should layers be allowed to use a *different Python version* than the venv (v2+)?
