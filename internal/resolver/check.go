package resolver

import (
	"fmt"
	"sort"

	"github.com/Kartikey2011yadav/fpm/internal/pep508"
)

// ProblemKind classifies an inconsistency in an installed environment.
type ProblemKind string

const (
	ProblemMissing  ProblemKind = "missing"
	ProblemConflict ProblemKind = "conflict"
)

// Problem is one unmet requirement of an installed package.
type Problem struct {
	Package     string      `json:"package"`     // "x 1.0"
	Requirement string      `json:"requirement"` // "y==1.0"
	Kind        ProblemKind `json:"kind"`
	Found       string      `json:"found,omitempty"` // installed version for conflicts
}

func (p Problem) String() string {
	if p.Kind == ProblemMissing {
		return fmt.Sprintf("%s requires %s, which is not installed", p.Package, p.Requirement)
	}
	return fmt.Sprintf("%s requires %s, but %s is installed", p.Package, p.Requirement, p.Found)
}

// CheckInstalled verifies that every installed package's (marker-applicable,
// extras-free) requirements are met by the installed set.
func CheckInstalled(installed []Installed, marker pep508.MarkerEnvironment) []Problem {
	have := map[string]Installed{}
	for _, in := range installed {
		have[in.Name.Normalized()] = in
	}
	marker.Extra = ""
	var out []Problem
	for _, in := range installed {
		label := fmt.Sprintf("%s %s", in.Name.Raw(), in.Version)
		for _, req := range in.Requires {
			if !req.EvaluateMarkers(marker) {
				continue
			}
			spec := req.Name.Raw()
			if len(req.Specifiers) > 0 {
				spec += req.Specifiers.String()
			}
			dep, ok := have[req.Name.Normalized()]
			switch {
			case !ok:
				out = append(out, Problem{Package: label, Requirement: spec, Kind: ProblemMissing})
			case !req.Specifiers.Contains(dep.Version):
				out = append(out, Problem{Package: label, Requirement: spec, Kind: ProblemConflict, Found: fmt.Sprintf("%s %s", dep.Name.Raw(), dep.Version)})
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Package != out[j].Package {
			return out[i].Package < out[j].Package
		}
		return out[i].Requirement < out[j].Requirement
	})
	return out
}
