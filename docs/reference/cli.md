# CLI Reference

## Global Flags

All commands support these flags:

| Flag                           | Short | Description                                |
| ------------------------------ | ----- | ------------------------------------------ |
| `--version`                    | `-v`  | Print version and exit                     |
| `--system`                     | `-s`  | Install into system Python instead of venv |
| `--verbose`                    |       | Enable verbose output                      |
| `--quiet`                      | `-q`  | Suppress output except errors              |
| `--json`                       |       | Output in JSON format                      |
| `--no-progress`                |       | Disable progress bars                      |
| `--color <mode>`               |       | Color output: auto, always, never          |
| `--allow-insecure-host <host>` |       | Skip TLS verification for specific hosts   |
| `--log-level <level>`          |       | Log level: debug, info, warn, error, off   |

## Package Commands

### `fpm install <packages...>`

Install packages. Aliases: `fpm add`.

- `--system` / `-s` — install into system Python (required when no venv)
- Without a venv and without `--system`, errors (like uv)

### `fpm remove <packages...>`

Remove packages from the environment. Aliases: `fpm uninstall`, `fpm rm`.

- `-f`, `--force` — remove even if installed by another manager (pip, uv, conda)
- `-p`, `--purge` — also remove unused dependencies
- Combine flags: `fpm remove -sfp numpy` (system + force + purge)

### `fpm autoremove`

Find and remove orphaned packages not required by anything else.

### `fpm list`

List installed packages with manager attribution. Alias: `fpm ls`.

Must be run from a project directory (with `.venv`) or with `--system`.

- `--all`, `-a` — include packages from all managers (pip, uv, conda, etc.)
- `--system`, `-s` — list system Python packages (required when outside a
  project)
- `--mutable`, `-m` — show pinned/mutable status column (reads from fpm.toml)
- `--manager <name>` — filter by manager (fpm, pip, uv, conda, poetry, pdm,
  system)
- `--json` — output as JSON array

### `fpm sync`

Sync environment to match lockfile exactly.

### `fpm lock`

Generate or update fpm.lock from pyproject.toml.

### `fpm check`

Verify that every installed package's requirements are met by what is installed. Reports requirements
that are **missing** or at an **incompatible version** (markers are evaluated for the target Python and
platform; extras-only requirements are ignored). Exits non-zero when problems are found; `--json` prints
them as a list. Use `--system` for the system Python.

```
$ fpm check
Found 1 problem(s):
  - x 1.0 requires y==1.0, but y 2.0 is installed
```

`fpm install` runs the same consistency logic up front: an install that would break an installed
package is refused with a `Dependency conflict` naming the installed dependent.

### `fpm tree`

Display dependency tree.

- `--depth <n>` — limit depth
- `--invert` — show reverse dependencies

### `fpm audit`

Scan installed packages for known vulnerabilities (OSV database).

## Project Commands

### `fpm init [path]`

Create a new Python project with pyproject.toml, .python-version, and .venv.

### `fpm run <command> [args...]`

Run command in the managed environment. Supports PEP 723 scripts.

### `fpm build [path]`

Build wheel and/or source distribution.

- `--wheel` — only wheel
- `--sdist` — only source distribution
- `-o <dir>` — output directory (default: dist/)

### `fpm publish [files...]`

Upload distributions to PyPI.

- `--repository <name>` — target (pypi, testpypi, or URL)
- `--token <token>` — authentication token

## Environment Commands

### `fpm venv [path]`

Create a virtual environment.

- `--python <version>` — use specific Python (downloads if needed)
- `--system-packages` — allow system site-packages
- `--prompt <string>` — custom activation prompt

### `fpm python list`

Show installed Python versions (managed and system).

### `fpm python install <versions...>`

Download and install Python versions.

### `fpm python use <version>`

Switch active Python. Local by default, `--system` for system-wide.

### `fpm python pin <version>`

Pin Python version for current project (.python-version).

### `fpm python uninstall <versions...>`

Remove managed Python installations.

### `fpm snapshot create [message]`

Capture current environment state. Alias: `fpm snapshot save`.

### `fpm snapshot list`

Show snapshot history. Alias: `fpm snapshot log`.

### `fpm snapshot restore <id>`

Restore environment to a previous snapshot.

### `fpm snapshot diff <id1> [id2]`

Compare two snapshots or snapshot vs current.

### `fpm snapshot delete <id>`

Remove a snapshot.

## Advanced Commands

### `fpm tool install <package>`

Install a CLI tool in an isolated environment.

### `fpm tool run <tool> [args...]`

Run a tool (installed or ephemeral).

### `fpm tool list`

List installed tools.

### `fpm tool uninstall <tool>`

Remove an installed tool.

### `fpm cache size`

Show cache disk usage breakdown.

### `fpm cache gc`

Remove unreferenced packages.

- `--older-than <duration>` — only GC entries older than duration (e.g., `30d`)

### `fpm cache list-unused`

Show cached packages not referenced by any environment.

### `fpm cache prune`

Remove corrupted cache entries.

### `fpm cache clean`

Remove all cached data.

### `fpm pip list`

List packages with manager attribution (same as `fpm list`).

- `--all` — include system packages
- `--manager <name>` — filter by manager

### `fpm pip freeze`

Output installed packages in requirements.txt format.

### `fpm pip show <packages...>`

Show detailed package information.

### `fpm self update`

Update fpm to the latest release (or `--version X.Y.Z`). Downloads the release archive,
verifies its SHA256 against `checksums.txt`, extracts the binary and replaces the running
one atomically. On any failure the existing binary is left untouched. `FPM_RELEASE_BASE_URL`
and `FPM_API_URL` select a mirror.

### `fpm setup`

Configure fpm interactively. **Express** applies recommended settings; **Advanced** asks for
the binary, cache, data, Python, config and tool-bin directories, multi-user mode, system
certificate trust and the feature checklist. Choices are saved to the user `config.toml`
(`[paths]`, `[features]`, `[network]`, `[tool]`) and an `install-receipt.json`. Re-run any time.

| Flag | Meaning |
|------|---------|
| `-y, --yes` | No questions: recommended settings plus the flags below |
| `--express` / `--advanced` | Skip the mode question |
| `--bin-dir`, `--cache-dir`, `--data-dir`, `--config-dir`, `--tool-bin-dir`, `--python-dir` | Set a directory (its question is skipped in Advanced) |
| `--features a,b` / `--no-features a,b` | Choose features (`core` is always on) |
| `--ca-bundle FILE` | Extra PEM CA bundle (TLS-inspecting proxy) added to the system roots |
| `--multi-user` | Use a shared cache |
| `--from-installer`, `--no-modify-path` | Used by `install.sh` / `install.ps1` |

Without a terminal, setup behaves as `--yes`.

### `fpm features`

`fpm features list [--json]` shows every feature group and whether it is on.
`fpm features enable <id>...`, `fpm features disable <id>...`, `fpm features reset`.

| Id | Commands |
|----|----------|
| `core` (always on) | install, remove, list, lock, sync, venv, run, init, cache, config, python, self, setup, features, completion, docs, repair, tree, mark, autoremove, version |
| `vcs` | snapshot, branch, tag, stash, revert, cherry-pick, bisect, blame, log, status, operation journal |
| `tools` | tool |
| `audit` | audit |
| `build` | build, publish |
| `pip-compat` | pip |

A disabled command is hidden from `--help` and prints how to re-enable it. No data is deleted.

### `fpm version`

Show fpm version. Also available as `fpm --version` or `fpm -v`.

### `fpm repair`

Diagnose and fix common installation issues. Checks:

- Missing directories (auto-creates)
- Cache integrity
- Python availability
- Bin directory in PATH
- Broken symlinks (auto-removes)
- Configuration file validity

### `fpm config show`

Display all current settings: directories, concurrency, link mode, logging,
indexes, and which config files are active.

### `fpm config set <key> <value>`

Set a user-level configuration value. Saved to `~/.config/fpm/config.toml`.

```bash
fpm config set log.level debug
fpm config set tool.concurrency 100
fpm config set cache.dir /tmp/fpm-cache
```

### `fpm config init`

Create a default user configuration file with documented options. Will not
overwrite an existing file.
