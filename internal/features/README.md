# features

Catalogue of optional feature groups and the logic that decides which are enabled.

| Feature | Commands |
|---------|----------|
| `core` (locked) | everything not listed below |
| `vcs` | snapshot, branch, tag, stash, revert, cherry-pick, bisect, blame, log, status + operation journal |
| `tools` | tool |
| `audit` | audit |
| `build` | build, publish |
| `pip-compat` | pip |

Enabled set = `[features] enabled` from config (unset = recommended defaults), plus locked features.
Unknown ids are ignored. `internal/cli/features.go` uses the catalogue to hide and stub disabled
commands; `internal/journal` skips recording when `vcs` is off.

Adding a feature: add a `Feature` to `Catalogue` with its top-level command names. A test fails
if a listed command does not exist or belongs to two features.
