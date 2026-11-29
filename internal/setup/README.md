# setup

The `fpm setup` wizard. Express applies recommended settings; Advanced asks for each
directory, multi-user mode, system-certificate trust and the feature checklist.

## Key types

| Type | Role |
|------|------|
| `Options` | Flags/inputs of `fpm setup` |
| `Plan` | The decisions made (directories, mode, certs, features) |
| `Prompter` | Line-based `Select` / `Input` / `Confirm` / `MultiSelect` over any `io.Reader`/`io.Writer` |
| `Receipt` | `install-receipt.json` written to the config dir |

## Flow

`Run` builds `DefaultPlan` (current effective values), applies explicit flags (those questions are
skipped), asks questions in Advanced, prints the plan, confirms, then `Apply`:

1. create directories
2. set/clear the `config-dir` pointer
3. write only non-default values to the user `config.toml` (`[paths]`, `[features]`, `[network]`, `[tool]`)
4. write the receipt

Choosing the platform default for a path *removes* the override, and the recommended feature set
is stored as "unset" so future features default on.

## Testing

Everything is driven through `Run(opts, in, out)` with scripted stdin; see `setup_test.go`.
`scripts/test-installers.sh` additionally drives the real wizard through a pseudo-terminal in Docker.
