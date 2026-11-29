// Package features defines fpm's optional feature groups and which are enabled.
package features

import (
	"fmt"

	"github.com/Kartikey2011yadav/fpm/internal/config"
)

const Core = "core"

// Feature is a user-selectable group of commands/behaviour.
type Feature struct {
	ID          string
	Name        string
	Description string
	// Commands are top-level command names owned by the feature.
	Commands []string
	// Default is whether the feature is on in the recommended set.
	Default bool
	// Locked features cannot be disabled.
	Locked bool
}

// Catalogue lists every feature in display order.
var Catalogue = []Feature{
	{ID: Core, Name: "Core", Locked: true, Default: true,
		Description: "install, remove, list, check, lock, sync, venv, run, init, cache, config, python, self, completion, docs, repair, tree, setup, features",
		Commands:    nil},
	{ID: "vcs", Name: "Environment version control", Default: true,
		Description: "git-like workflow: snapshot, branch, tag, stash, revert, cherry-pick, bisect, blame, log, status, and the operation journal",
		Commands:    []string{"snapshot", "branch", "tag", "stash", "revert", "cherry-pick", "bisect", "blame", "log", "status"}},
	{ID: "tools", Name: "Tool manager", Default: true,
		Description: "install and run Python CLI tools in isolated environments (fpm tool)",
		Commands:    []string{"tool"}},
	{ID: "audit", Name: "Vulnerability audit", Default: true,
		Description: "scan dependencies for known vulnerabilities (fpm audit)",
		Commands:    []string{"audit"}},
	{ID: "build", Name: "Build & publish", Default: true,
		Description: "build wheels/sdists and upload to a package index (fpm build, fpm publish)",
		Commands:    []string{"build", "publish"}},
	{ID: "pip-compat", Name: "pip compatibility", Default: true,
		Description: "pip-compatible interface (fpm pip ...)",
		Commands:    []string{"pip"}},
}

// Lookup returns the feature with the given id.
func Lookup(id string) (Feature, bool) {
	for _, f := range Catalogue {
		if f.ID == id {
			return f, true
		}
	}
	return Feature{}, false
}

// IDs returns all feature ids in catalogue order.
func IDs() []string {
	ids := make([]string, len(Catalogue))
	for i, f := range Catalogue {
		ids[i] = f.ID
	}
	return ids
}

// Defaults returns the recommended feature ids.
func Defaults() []string {
	var ids []string
	for _, f := range Catalogue {
		if f.Default {
			ids = append(ids, f.ID)
		}
	}
	return ids
}

// Normalize validates ids, adds locked features, removes duplicates and
// returns them in catalogue order.
func Normalize(ids []string) ([]string, error) {
	set := map[string]bool{}
	for _, id := range ids {
		if _, ok := Lookup(id); !ok {
			return nil, fmt.Errorf("unknown feature %q (known: %v)", id, IDs())
		}
		set[id] = true
	}
	var out []string
	for _, f := range Catalogue {
		if f.Locked || set[f.ID] {
			out = append(out, f.ID)
		}
	}
	return out, nil
}

// Set is the resolved set of enabled features.
type Set map[string]bool

// FromIDs builds a Set; unknown ids are ignored (a config written by a newer
// fpm must not break an older one) and locked features are always on.
func FromIDs(ids []string) Set {
	s := Set{}
	for _, f := range Catalogue {
		if f.Locked {
			s[f.ID] = true
		}
	}
	for _, id := range ids {
		if _, ok := Lookup(id); ok {
			s[id] = true
		}
	}
	return s
}

// Current resolves the enabled set from the user's config (defaults when unset).
func Current() Set {
	if ids := config.ConfiguredFeatures(); ids != nil {
		return FromIDs(ids)
	}
	return FromIDs(Defaults())
}

// Enabled reports whether a feature is on in the current configuration.
func Enabled(id string) bool { return Current()[id] }

// IDs returns the enabled ids of a set in catalogue order.
func (s Set) IDs() []string {
	var out []string
	for _, f := range Catalogue {
		if s[f.ID] {
			out = append(out, f.ID)
		}
	}
	return out
}

// FeatureOfCommand returns the feature owning a top-level command name.
func FeatureOfCommand(name string) (Feature, bool) {
	for _, f := range Catalogue {
		for _, c := range f.Commands {
			if c == name {
				return f, true
			}
		}
	}
	return Feature{}, false
}

// Save persists the enabled set to the user config.
func Save(ids []string) error {
	norm, err := Normalize(ids)
	if err != nil {
		return err
	}
	return config.UpdateUserConfig(func(m map[string]any) {
		m["features"] = map[string]any{"enabled": norm}
	})
}

// Reset removes the explicit feature list so the recommended defaults apply.
func Reset() error {
	return config.UpdateUserConfig(func(m map[string]any) { delete(m, "features") })
}
