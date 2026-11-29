package resolver

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/Kartikey2011yadav/fpm/internal/client"
	"github.com/Kartikey2011yadav/fpm/internal/config"
	"github.com/Kartikey2011yadav/fpm/internal/env"
	"github.com/Kartikey2011yadav/fpm/internal/pep440"
	"github.com/Kartikey2011yadav/fpm/internal/pep508"
	"github.com/Kartikey2011yadav/fpm/internal/platform"
	"github.com/Kartikey2011yadav/fpm/pkg/types"
)

type Resolver struct {
	provider   Provider
	installed  []Installed
	immutables []config.ImmutablePackage
	strategy   ResolutionStrategy
	marker     pep508.MarkerEnvironment
	ctx        context.Context
}

type ResolutionStrategy int

const (
	StrategyHighest ResolutionStrategy = iota
	StrategyLowest
	StrategyInstalled
)

type ResolvedPackage struct {
	Name    types.PackageName
	Version pep440.Version
	URL     string
	Hash    string
	Deps    []pep508.Requirement
}

type Resolution struct {
	Packages []ResolvedPackage
}

type ResolverOptions struct {
	// Client resolves against a PyPI-style index. Ignored when Provider is set.
	Client *client.RegistryClient
	// Provider overrides the package source (used by tests).
	Provider Provider
	// Scanner is accepted for compatibility; use Installed to constrain resolution.
	Scanner *env.ScanResult
	// Installed packages in the target environment. They are kept unless a
	// requested package forces a change, and their requirements constrain the
	// solution, so conflicts are reported instead of silently breaking them.
	Installed     []Installed
	Immutables    []config.ImmutablePackage
	Strategy      ResolutionStrategy
	PythonVersion string // "3.12", "3.12.1" or "312"; default 3.11
	Context       context.Context
}

func New(opts ResolverOptions) *Resolver {
	pyVer := opts.PythonVersion
	if pyVer == "" {
		pyVer = "311"
	}
	provider := opts.Provider
	if provider == nil && opts.Client != nil {
		short, full := normalizePython(pyVer)
		provider = newRegistryProvider(opts.Client, platform.GenerateTags(strings.ReplaceAll(short, ".", ""), platform.Current()), full)
	}
	ctx := opts.Context
	if ctx == nil {
		ctx = context.Background()
	}
	return &Resolver{
		provider:   provider,
		installed:  opts.Installed,
		immutables: opts.Immutables,
		strategy:   opts.Strategy,
		marker:     DefaultMarkerEnvironment(pyVer),
		ctx:        ctx,
	}
}

// Resolve picks a consistent set of versions for the requirements. Packages
// already installed and unaffected are not part of the result.
func (r *Resolver) Resolve(requirements []pep508.Requirement) (*Resolution, error) {
	if r.provider == nil {
		return nil, fmt.Errorf("resolver has no package source")
	}
	sv := &solver{
		ctx: r.ctx, provider: r.provider, marker: r.marker, strategy: r.strategy,
		immutables: map[string]pep440.Version{},
		cands:      map[string][]Candidate{}, deps: map[string][]pep508.Requirement{},
	}
	for _, im := range r.immutables {
		if v, err := pep440.Parse(im.Version); err == nil {
			sv.immutables[types.NewPackageName(im.Name).Normalized()] = v
		}
	}

	st := newState()
	var top []pep508.Requirement
	for _, req := range requirements {
		if req.EvaluateMarkers(r.marker) {
			top = append(top, req)
		}
	}
	requested := map[string][]pep508.Requirement{}
	for _, req := range top {
		requested[req.Name.Normalized()] = append(requested[req.Name.Normalized()], req)
	}

	// Seed installed packages: keep each unless a request contradicts its version.
	changing := map[string]bool{}
	for _, in := range r.installed {
		key := in.Name.Normalized()
		for _, req := range requested[key] {
			if !req.Specifiers.Contains(in.Version) {
				changing[key] = true
			}
		}
		if _, ok := sv.immutables[key]; ok {
			changing[key] = false // immutables never change
		}
	}
	for _, in := range r.installed {
		key := in.Name.Normalized()
		if changing[key] {
			continue
		}
		st.pinned[key] = &pin{cand: Candidate{Version: in.Version}, extras: map[string]bool{}, fixed: true}
	}
	for _, in := range r.installed {
		key := in.Name.Normalized()
		if changing[key] {
			continue // its old requirements disappear with the old version
		}
		label := fmt.Sprintf("%s %s", in.Name.Raw(), in.Version)
		for _, dep := range in.Requires {
			if !dep.EvaluateMarkers(r.marker) {
				continue
			}
			// A pre-existing violation in the environment is not this install's problem.
			if p, ok := st.pinned[dep.Name.Normalized()]; ok && !dep.Specifiers.Contains(p.cand.Version) {
				continue
			}
			_ = sv.addConstraint(st, dep, label, true)
		}
	}

	for _, req := range top {
		if err := sv.addConstraint(st, req, "requested", false); err != nil {
			return nil, err
		}
	}
	// Requests that an installed, unchanged package already satisfies are no-ops.

	final, err := sv.solve(st)
	if err != nil {
		return nil, err
	}

	result := &Resolution{}
	for key, p := range final.pinned {
		if p.fixed {
			continue
		}
		name := nameOf(final, key)
		deps, derr := sv.activeDeps(name, p.cand, p.extras)
		if derr != nil {
			return nil, derr
		}
		result.Packages = append(result.Packages, ResolvedPackage{
			Name: name, Version: p.cand.Version, URL: p.cand.URL, Hash: p.cand.Hash, Deps: deps,
		})
	}
	sort.Slice(result.Packages, func(i, j int) bool {
		return result.Packages[i].Name.Normalized() < result.Packages[j].Name.Normalized()
	})
	return result, nil
}

func nameOf(st *state, key string) types.PackageName {
	if cs := st.cons[key]; len(cs) > 0 {
		return cs[0].req.Name
	}
	return types.NewPackageName(key)
}

// Errors

type ImmutableConflictError struct {
	Package   types.PackageName
	Requested string
	Pinned    pep440.Version
}

func (e *ImmutableConflictError) Error() string {
	return fmt.Sprintf(
		"cannot install %s %s: pinned as immutable at version %s in fpm.toml",
		e.Package.Raw(), e.Requested, e.Pinned.String(),
	)
}

type ResolutionError struct {
	Package types.PackageName
	Message string
}

func (e *ResolutionError) Error() string {
	return fmt.Sprintf("resolution failed for %s: %s", e.Package.Raw(), e.Message)
}
