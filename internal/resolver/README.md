# resolver

Backtracking dependency resolver.

## How it works

`Resolver.Resolve(requirements)` runs a depth-first search over package versions:

1. Each requested/transitive package is pinned to the best candidate (highest by default,
   `StrategyLowest` for lowest) that satisfies **all** constraints seen so far.
2. The pinned version's dependencies are added as constraints. If one contradicts an existing pin, or
   no version satisfies the combined constraints, that candidate is rejected and the next is tried
   (backtracking). Network/provider errors are not retried.
3. Pre-releases are skipped unless nothing else matches or a specifier asks for one.
4. Environment markers are evaluated against the target interpreter/platform (`PythonVersion`,
   runtime OS/arch); extras (`pkg[extra]`) add their extra-only dependencies, including when requested
   after the package was already selected.
5. A step budget (`ErrTooComplex`) stops pathological searches.

## Installed packages

`ResolverOptions.Installed` describes the target environment. Installed packages are kept as they are
unless a request contradicts their version, and **their own requirements constrain the result**. So
installing `p` (needs `y>=2`) when installed `x` requires `y==1` fails with a `ConflictError` that names
`x 1.0 (installed)`, instead of silently replacing `y`. Packages already satisfied are not returned.
Pre-existing breakage in the environment is ignored rather than blocking unrelated installs.

## Errors

| Error | Meaning |
|-------|---------|
| `ConflictError` | No version satisfies all requirements; lists each requirer, available versions, `InstalledDependents()` |
| `ImmutableConflictError` | A request contradicts a version pinned in `fpm.toml` |
| `ResolutionError` | No compatible release for this platform |
| `ErrTooComplex` | Search budget exhausted |

## Testing

`Provider` abstracts the package source. `resolver_test.go` uses an in-memory index (no network);
`internal/cli/install_e2e_test.go` drives the real `fpm install` against a fake PyPI over HTTP.
