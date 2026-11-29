# selfupdate

Downloads, verifies and installs fpm release archives. Used by `fpm self update`; the
shell/PowerShell installers and the pip wrapper implement the same protocol.

## Protocol

Release assets live at `<base>/v<version>/`:

- `fpm-<version>-<os>-<arch>.tar.gz` (`.zip` on Windows) containing the `fpm` / `fpm.exe` binary
- `checksums.txt` — `sha256  filename` lines

The archive is verified against `checksums.txt` before anything is extracted or replaced.

## Key functions

| Function | Purpose |
|----------|---------|
| `LatestVersion` | Reads `tag_name` from the release API |
| `Fetch` | Downloads the archive and verifies SHA256 |
| `ExtractBinary` | Extracts the binary from `.tar.gz`/`.zip` (matched by base name; path traversal impossible) |
| `Replace` | Atomic swap; on Windows renames the running exe aside first |
| `Update` | Fetch + extract + replace, cleaning up temp files |

## Configuration

`FPM_RELEASE_BASE_URL` (asset mirror) and `FPM_API_URL` (latest-version lookup) override GitHub.
Tests use `httptest` servers through these options.
