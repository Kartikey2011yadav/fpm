package resolver

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/Kartikey2011yadav/fpm/internal/pep440"
	"github.com/Kartikey2011yadav/fpm/internal/pep508"
	"github.com/Kartikey2011yadav/fpm/pkg/types"
)

// ErrTooComplex is returned when backtracking exceeds the step budget.
var ErrTooComplex = errors.New("dependency resolution is too complex (search budget exhausted)")

const maxSteps = 200_000

// Installed describes a package already present in the target environment.
// Installed packages stay as they are unless a requested package forces a
// change, and their own requirements constrain everything that is resolved.
type Installed struct {
	Name     types.PackageName
	Version  pep440.Version
	Requires []pep508.Requirement
}

type constraint struct {
	req       pep508.Requirement
	from      string // "requested", or "name version"
	installed bool   // contributed by an installed package
}

type pin struct {
	cand   Candidate
	extras map[string]bool
	fixed  bool // an installed package kept as is
}

type state struct {
	pinned map[string]*pin
	cons   map[string][]constraint
	order  []string
}

func newState() *state {
	return &state{pinned: map[string]*pin{}, cons: map[string][]constraint{}}
}

func (s *state) clone() *state {
	n := &state{
		pinned: make(map[string]*pin, len(s.pinned)),
		cons:   make(map[string][]constraint, len(s.cons)),
		order:  append([]string(nil), s.order...),
	}
	for k, p := range s.pinned {
		cp := *p
		cp.extras = make(map[string]bool, len(p.extras))
		for e := range p.extras {
			cp.extras[e] = true
		}
		n.pinned[k] = &cp
	}
	for k, c := range s.cons {
		n.cons[k] = append([]constraint(nil), c...)
	}
	return n
}

type solver struct {
	ctx        context.Context
	provider   Provider
	marker     pep508.MarkerEnvironment
	strategy   ResolutionStrategy
	immutables map[string]pep440.Version
	steps      int

	cands map[string][]Candidate
	deps  map[string][]pep508.Requirement
}

func (sv *solver) candidates(name types.PackageName) ([]Candidate, error) {
	key := name.Normalized()
	if c, ok := sv.cands[key]; ok {
		return c, nil
	}
	if v, ok := sv.immutables[key]; ok {
		c := []Candidate{{Version: v}}
		sv.cands[key] = c
		return c, nil
	}
	c, err := sv.provider.Candidates(sv.ctx, name)
	if err != nil {
		return nil, err
	}
	sv.cands[key] = c
	return c, nil
}

func (sv *solver) rawDeps(name types.PackageName, c Candidate) ([]pep508.Requirement, error) {
	if _, ok := sv.immutables[name.Normalized()]; ok {
		return nil, nil
	}
	key := name.Normalized() + "==" + c.Version.String()
	if d, ok := sv.deps[key]; ok {
		return d, nil
	}
	d, err := sv.provider.Dependencies(sv.ctx, name, c)
	if err != nil {
		return nil, err
	}
	sv.deps[key] = d
	return d, nil
}

// activeDeps returns the dependencies that apply for the given extras.
func (sv *solver) activeDeps(name types.PackageName, c Candidate, extras map[string]bool) ([]pep508.Requirement, error) {
	raw, err := sv.rawDeps(name, c)
	if err != nil {
		return nil, err
	}
	var out []pep508.Requirement
	seen := map[string]bool{}
	add := func(env pep508.MarkerEnvironment) {
		for _, r := range raw {
			if !r.EvaluateMarkers(env) {
				continue
			}
			if k := r.String(); !seen[k] {
				seen[k] = true
				out = append(out, r)
			}
		}
	}
	base := sv.marker
	base.Extra = ""
	add(base)
	names := make([]string, 0, len(extras))
	for e := range extras {
		names = append(names, e)
	}
	sort.Strings(names)
	for _, e := range names {
		env := sv.marker
		env.Extra = e
		add(env)
	}
	return out, nil
}

func extraNames(req pep508.Requirement) []string {
	out := make([]string, 0, len(req.Extras))
	for _, e := range req.Extras {
		out = append(out, e.Normalized())
	}
	return out
}

// addConstraint records req on st. If the target is already pinned the pin must
// satisfy it, and newly requested extras pull in their dependencies.
func (sv *solver) addConstraint(st *state, req pep508.Requirement, from string, fromInstalled bool) error {
	key := req.Name.Normalized()
	st.cons[key] = append(st.cons[key], constraint{req, from, fromInstalled})
	if !fromInstalled {
		known := false
		for _, n := range st.order {
			if n == key {
				known = true
				break
			}
		}
		if !known {
			st.order = append(st.order, key)
		}
	}
	p, ok := st.pinned[key]
	if !ok {
		return nil
	}
	if !req.Specifiers.Contains(p.cand.Version) {
		return sv.conflict(st, req.Name, fmt.Sprintf("%s is already selected but %s requires %s%s", p.cand.Version, from, req.Name.Raw(), req.Specifiers), nil)
	}
	var newExtras []string
	for _, e := range extraNames(req) {
		if !p.extras[e] {
			p.extras[e] = true
			newExtras = append(newExtras, e)
		}
	}
	if len(newExtras) == 0 || p.fixed {
		return nil
	}
	deps, err := sv.activeDeps(req.Name, p.cand, p.extras)
	if err != nil {
		return err
	}
	label := fmt.Sprintf("%s %s", req.Name.Raw(), p.cand.Version)
	for _, d := range deps {
		if !hasConstraint(st, d, label) {
			if err := sv.addConstraint(st, d, label, false); err != nil {
				return err
			}
		}
	}
	return nil
}

func hasConstraint(st *state, d pep508.Requirement, from string) bool {
	for _, c := range st.cons[d.Name.Normalized()] {
		if c.from == from && c.req.String() == d.String() {
			return true
		}
	}
	return false
}

func (sv *solver) satisfying(st *state, name types.PackageName) ([]Candidate, []Candidate, error) {
	all, err := sv.candidates(name)
	if err != nil {
		return nil, nil, err
	}
	cons := st.cons[name.Normalized()]
	allowPre := false
	for _, c := range cons {
		for _, sp := range c.req.Specifiers {
			if sp.Version.IsPreRelease() {
				allowPre = true
			}
		}
	}
	var ok []Candidate
	for _, c := range all {
		good := true
		for _, k := range cons {
			if !k.req.Specifiers.Contains(c.Version) {
				good = false
				break
			}
		}
		if good {
			ok = append(ok, c)
		}
	}
	if !allowPre {
		var stable []Candidate
		for _, c := range ok {
			if !c.Version.IsPreRelease() {
				stable = append(stable, c)
			}
		}
		if len(stable) > 0 {
			ok = stable
		}
	}
	sort.Slice(ok, func(i, j int) bool {
		cmp := pep440.Compare(ok[i].Version, ok[j].Version)
		if sv.strategy == StrategyLowest {
			return cmp < 0
		}
		return cmp > 0
	})
	return ok, all, nil
}

func (sv *solver) solve(st *state) (*state, error) {
	sv.steps++
	if sv.steps > maxSteps {
		return nil, ErrTooComplex
	}
	if err := sv.ctx.Err(); err != nil {
		return nil, err
	}
	var next string
	for _, n := range st.order {
		if _, done := st.pinned[n]; !done {
			next = n
			break
		}
	}
	if next == "" {
		return st, nil
	}
	cons := st.cons[next]
	name := cons[0].req.Name
	cands, all, err := sv.satisfying(st, name)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve %s: %w", name.Raw(), err)
	}
	if len(cands) == 0 {
		if v, ok := sv.immutables[next]; ok {
			return nil, &ImmutableConflictError{Package: name, Requested: joinSpecs(cons), Pinned: v}
		}
		if len(all) == 0 {
			return nil, &ResolutionError{Package: name, Message: "no compatible version found for this platform"}
		}
		return nil, sv.conflict(st, name, "no version satisfies all requirements", all)
	}

	var firstErr error
	for _, cand := range cands {
		next2 := st.clone()
		extras := map[string]bool{}
		for _, c := range cons {
			for _, e := range extraNames(c.req) {
				extras[e] = true
			}
		}
		next2.pinned[next] = &pin{cand: cand, extras: extras}
		deps, derr := sv.activeDeps(name, cand, extras)
		if derr != nil {
			return nil, fmt.Errorf("failed to resolve %s %s: %w", name.Raw(), cand.Version, derr)
		}
		label := fmt.Sprintf("%s %s", name.Raw(), cand.Version)
		var cerr error
		for _, d := range deps {
			if cerr = sv.addConstraint(next2, d, label, false); cerr != nil {
				break
			}
		}
		if cerr == nil {
			res, serr := sv.solve(next2)
			if serr == nil {
				return res, nil
			}
			if errors.Is(serr, ErrTooComplex) || sv.ctx.Err() != nil {
				return nil, serr
			}
			cerr = serr
		}
		if !isSoftFailure(cerr) {
			return nil, cerr // provider/network errors do not backtrack
		}
		if firstErr == nil {
			firstErr = cerr
		}
	}
	return nil, firstErr
}

// isSoftFailure reports errors that mean "this candidate does not work", so the
// next candidate should be tried, as opposed to infrastructure failures.
func isSoftFailure(err error) bool {
	var ce *ConflictError
	var ie *ImmutableConflictError
	var re *ResolutionError
	return errors.As(err, &ce) || errors.As(err, &ie) || errors.As(err, &re)
}

func joinSpecs(cons []constraint) string {
	var parts []string
	for _, c := range cons {
		if len(c.req.Specifiers) > 0 {
			parts = append(parts, c.req.Specifiers.String())
		}
	}
	return strings.Join(parts, ",")
}

// Requirer is one requirement contributing to a conflict.
type Requirer struct {
	From      string // "requested" or "name version"
	Spec      string // e.g. ">=2"
	Installed bool
}

// ConflictError reports that no version of Package satisfies every requirement.
type ConflictError struct {
	Package    types.PackageName
	Requirers  []Requirer
	Available  []pep440.Version
	Detail     string
	Resolved   pep440.Version // set when a version was already selected
	Constraint []pep508.Requirement
}

func (sv *solver) conflict(st *state, name types.PackageName, detail string, all []Candidate) *ConflictError {
	e := &ConflictError{Package: name, Detail: detail}
	for _, c := range st.cons[name.Normalized()] {
		e.Requirers = append(e.Requirers, Requirer{From: c.from, Spec: specOrAny(c.req), Installed: c.installed})
		e.Constraint = append(e.Constraint, c.req)
	}
	if p, ok := st.pinned[name.Normalized()]; ok {
		e.Resolved = p.cand.Version
	}
	for _, c := range all {
		e.Available = append(e.Available, c.Version)
	}
	sort.Slice(e.Available, func(i, j int) bool { return pep440.Compare(e.Available[i], e.Available[j]) > 0 })
	return e
}

func specOrAny(r pep508.Requirement) string {
	if len(r.Specifiers) == 0 {
		return "any version"
	}
	return r.Specifiers.String()
}

func (e *ConflictError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "version conflict for %s: %s", e.Package.Raw(), e.Detail)
	for _, r := range e.Requirers {
		who := r.From
		if r.Installed {
			who += " (installed)"
		}
		fmt.Fprintf(&b, "\n  - %s requires %s %s", who, e.Package.Raw(), r.Spec)
	}
	if len(e.Available) > 0 {
		vs := make([]string, 0, 6)
		for i, v := range e.Available {
			if i == 5 {
				vs = append(vs, "...")
				break
			}
			vs = append(vs, v.String())
		}
		fmt.Fprintf(&b, "\n  available versions: %s", strings.Join(vs, ", "))
	}
	return b.String()
}

// InstalledDependents lists installed packages whose requirements are part of the conflict.
func (e *ConflictError) InstalledDependents() []string {
	var out []string
	for _, r := range e.Requirers {
		if r.Installed {
			out = append(out, r.From)
		}
	}
	return out
}

// DefaultMarkerEnvironment describes the target interpreter for marker evaluation.
func DefaultMarkerEnvironment(pythonVersion string) pep508.MarkerEnvironment {
	return markerEnvFor(pythonVersion, runtimeGOOS(), runtimeGOARCH())
}
