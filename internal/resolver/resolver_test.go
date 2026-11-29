package resolver

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/Kartikey2011yadav/fpm/internal/config"
	"github.com/Kartikey2011yadav/fpm/internal/pep440"
	"github.com/Kartikey2011yadav/fpm/internal/pep508"
	"github.com/Kartikey2011yadav/fpm/internal/platform"
	"github.com/Kartikey2011yadav/fpm/pkg/types"
)

// fakeIndex is an in-memory package index.
type fakeIndex struct {
	pkgs  map[string]map[string][]string // name -> version -> Requires-Dist
	calls int
	err   error
}

func newIndex() *fakeIndex { return &fakeIndex{pkgs: map[string]map[string][]string{}} }

func (f *fakeIndex) add(name, version string, requires ...string) *fakeIndex {
	n := types.NewPackageName(name).Normalized()
	if f.pkgs[n] == nil {
		f.pkgs[n] = map[string][]string{}
	}
	f.pkgs[n][version] = requires
	return f
}

func (f *fakeIndex) Candidates(_ context.Context, name types.PackageName) ([]Candidate, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	var out []Candidate
	for v := range f.pkgs[name.Normalized()] {
		out = append(out, Candidate{Version: mustVer(v), URL: "https://example/" + name.Normalized() + "-" + v + ".whl"})
	}
	return out, nil
}

func (f *fakeIndex) Dependencies(_ context.Context, name types.PackageName, c Candidate) ([]pep508.Requirement, error) {
	var out []pep508.Requirement
	for _, s := range f.pkgs[name.Normalized()][c.Version.String()] {
		r, err := pep508.ParseRequirement(s)
		if err != nil {
			return nil, fmt.Errorf("bad fixture requirement %q: %w", s, err)
		}
		out = append(out, r)
	}
	return out, nil
}

func reqs(t *testing.T, specs ...string) []pep508.Requirement {
	t.Helper()
	var out []pep508.Requirement
	for _, s := range specs {
		r, err := pep508.ParseRequirement(s)
		if err != nil {
			t.Fatalf("parse %q: %v", s, err)
		}
		out = append(out, r)
	}
	return out
}

func inst(t *testing.T, name, version string, requires ...string) Installed {
	return Installed{Name: types.NewPackageName(name), Version: mustVer(version), Requires: reqs(t, requires...)}
}

func resolve(t *testing.T, idx *fakeIndex, opts ResolverOptions, specs ...string) (map[string]string, error) {
	t.Helper()
	opts.Provider = idx
	if opts.PythonVersion == "" {
		opts.PythonVersion = "3.11"
	}
	res, err := New(opts).Resolve(reqs(t, specs...))
	if err != nil {
		return nil, err
	}
	got := map[string]string{}
	for _, p := range res.Packages {
		got[p.Name.Normalized()] = p.Version.String()
	}
	return got, nil
}

func TestResolveSuccess(t *testing.T) {
	tests := []struct {
		name  string
		index func() *fakeIndex
		opts  ResolverOptions
		req   []string
		want  map[string]string
	}{
		{
			name: "picks highest and walks transitive deps",
			index: func() *fakeIndex {
				return newIndex().add("a", "1.0").add("a", "2.0", "b>=1").add("b", "1.0").add("b", "1.5")
			},
			req:  []string{"a"},
			want: map[string]string{"a": "2.0", "b": "1.5"},
		},
		{
			name:  "lowest strategy",
			index: func() *fakeIndex { return newIndex().add("a", "1.0").add("a", "2.0") },
			opts:  ResolverOptions{Strategy: StrategyLowest},
			req:   []string{"a"},
			want:  map[string]string{"a": "1.0"},
		},
		{
			name: "backtracks to an older version when the newest conflicts",
			index: func() *fakeIndex {
				return newIndex().add("a", "1.0", "b>=1").add("a", "2.0", "b>=2").add("b", "1.0").add("b", "2.0")
			},
			req:  []string{"a", "b==1.0"},
			want: map[string]string{"a": "1.0", "b": "1.0"},
		},
		{
			name: "deep backtracking across three packages",
			index: func() *fakeIndex {
				return newIndex().
					add("app", "1.0", "lib>=1", "util").
					add("lib", "2.0", "core>=2").add("lib", "1.0", "core>=1").
					add("util", "1.0", "core<2").
					add("core", "1.0").add("core", "2.0")
			},
			req:  []string{"app"},
			want: map[string]string{"app": "1.0", "lib": "1.0", "util": "1.0", "core": "1.0"},
		},
		{
			name:  "dependency cycle terminates",
			index: func() *fakeIndex { return newIndex().add("a", "1.0", "b").add("b", "1.0", "a") },
			req:   []string{"a"},
			want:  map[string]string{"a": "1.0", "b": "1.0"},
		},
		{
			name: "diamond merges constraints",
			index: func() *fakeIndex {
				return newIndex().add("top", "1", "l", "r").add("l", "1", "base>=1").add("r", "1", "base<3").add("base", "1").add("base", "2").add("base", "3")
			},
			req:  []string{"top"},
			want: map[string]string{"top": "1", "l": "1", "r": "1", "base": "2"},
		},
		{
			name: "extras pull in extra-only dependencies",
			index: func() *fakeIndex {
				return newIndex().add("requests", "2.0", "urllib3", `pyopenssl; extra == "security"`).add("urllib3", "1.0").add("pyopenssl", "1.0")
			},
			req:  []string{"requests[security]"},
			want: map[string]string{"requests": "2.0", "urllib3": "1.0", "pyopenssl": "1.0"},
		},
		{
			name: "extras are not installed unless requested",
			index: func() *fakeIndex {
				return newIndex().add("requests", "2.0", "urllib3", `pyopenssl; extra == "security"`).add("urllib3", "1.0").add("pyopenssl", "1.0")
			},
			req:  []string{"requests"},
			want: map[string]string{"requests": "2.0", "urllib3": "1.0"},
		},
		{
			name: "extra requested later adds deps of an already selected package",
			index: func() *fakeIndex {
				return newIndex().add("app", "1", "lib", "other").add("other", "1", "lib[fast]").add("lib", "1", `speedups; extra == "fast"`).add("speedups", "1")
			},
			req:  []string{"app"},
			want: map[string]string{"app": "1", "lib": "1", "other": "1", "speedups": "1"},
		},
		{
			name: "markers are evaluated against the target environment",
			index: func() *fakeIndex {
				// plan9 never matches a CI runner, so the result is the same on every OS.
				return newIndex().add("a", "1", `never; sys_platform == "plan9"`, `always; sys_platform != "plan9"`, `old; python_version < "3.8"`, `new; python_version >= "3.8"`).
					add("never", "1").add("always", "1").add("old", "1").add("new", "1")
			},
			opts: ResolverOptions{PythonVersion: "3.11"},
			req:  []string{"a"},
			want: map[string]string{"a": "1", "always": "1", "new": "1"},
		},
		{
			name:  "pre-releases are skipped when a stable version exists",
			index: func() *fakeIndex { return newIndex().add("a", "1.0").add("a", "2.0rc1") },
			req:   []string{"a"},
			want:  map[string]string{"a": "1.0"},
		},
		{
			name:  "pre-release used when it is the only match",
			index: func() *fakeIndex { return newIndex().add("a", "2.0rc1") },
			req:   []string{"a"},
			want:  map[string]string{"a": "2.0rc1"},
		},
		{
			name:  "pre-release allowed when the specifier asks for one",
			index: func() *fakeIndex { return newIndex().add("a", "1.0").add("a", "2.0rc1") },
			req:   []string{"a>=2.0rc1"},
			want:  map[string]string{"a": "2.0rc1"},
		},
		{
			name:  "immutable pin satisfied",
			index: func() *fakeIndex { return newIndex().add("a", "1.0", "n>=1") },
			opts:  ResolverOptions{Immutables: []config.ImmutablePackage{{Name: "n", Version: "1.24.0"}}},
			req:   []string{"a"},
			want:  map[string]string{"a": "1.0", "n": "1.24.0"},
		},
		{
			name:  "installed package that satisfies the request is left alone",
			index: func() *fakeIndex { return newIndex().add("y", "1.0").add("y", "2.0") },
			opts:  ResolverOptions{Installed: []Installed{inst(t, "y", "1.0")}},
			req:   []string{"y>=1"},
			want:  map[string]string{},
		},
		{
			name:  "installed package is upgraded when explicitly requested and nothing depends on it",
			index: func() *fakeIndex { return newIndex().add("y", "1.0").add("y", "2.0") },
			opts:  ResolverOptions{Installed: []Installed{inst(t, "y", "1.0")}},
			req:   []string{"y>=2"},
			want:  map[string]string{"y": "2.0"},
		},
		{
			name:  "new package reuses an installed dependency",
			index: func() *fakeIndex { return newIndex().add("p", "1.0", "y>=1").add("y", "1.0").add("y", "2.0") },
			opts:  ResolverOptions{Installed: []Installed{inst(t, "y", "1.0")}},
			req:   []string{"p"},
			want:  map[string]string{"p": "1.0"},
		},
		{
			name: "new package picks an older release compatible with the installed environment",
			index: func() *fakeIndex {
				return newIndex().add("p", "2.0", "y>=2").add("p", "1.0", "y>=1").add("y", "1.0").add("y", "2.0")
			},
			opts: ResolverOptions{Installed: []Installed{inst(t, "x", "1.0", "y==1.0"), inst(t, "y", "1.0")}},
			req:  []string{"p"},
			want: map[string]string{"p": "1.0"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := resolve(t, tt.index(), tt.opts, tt.req...)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestResolveConflicts(t *testing.T) {
	t.Run("two requirements with disjoint ranges", func(t *testing.T) {
		idx := newIndex().add("x", "1.0", "y==1.0").add("p", "1.0", "y==2.0").add("y", "1.0").add("y", "2.0")
		_, err := resolve(t, idx, ResolverOptions{}, "x", "p")
		var ce *ConflictError
		if !errors.As(err, &ce) {
			t.Fatalf("want ConflictError, got %T %v", err, err)
		}
		if ce.Package.Normalized() != "y" {
			t.Errorf("package = %s", ce.Package.Raw())
		}
		msg := err.Error()
		for _, want := range []string{"x 1.0 requires y ==1.0", "p 1.0 requires y ==2.0", "available versions: 2.0, 1.0"} {
			if !strings.Contains(msg, want) {
				t.Errorf("message missing %q:\n%s", want, msg)
			}
		}
	})

	t.Run("installed dependent blocks a new package (the layering scenario)", func(t *testing.T) {
		idx := newIndex().add("p", "1.0", "y>=2").add("y", "1.0").add("y", "2.0")
		_, err := resolve(t, idx, ResolverOptions{Installed: []Installed{inst(t, "x", "1.0", "y==1.0"), inst(t, "y", "1.0")}}, "p")
		var ce *ConflictError
		if !errors.As(err, &ce) {
			t.Fatalf("want ConflictError, got %T %v", err, err)
		}
		if got := ce.InstalledDependents(); !reflect.DeepEqual(got, []string{"x 1.0"}) {
			t.Errorf("installed dependents = %v", got)
		}
		if !strings.Contains(err.Error(), "x 1.0 (installed) requires y ==1.0") {
			t.Errorf("message should name the installed package:\n%s", err)
		}
	})

	t.Run("explicit upgrade blocked by installed dependent", func(t *testing.T) {
		idx := newIndex().add("y", "1.0").add("y", "2.0")
		_, err := resolve(t, idx, ResolverOptions{Installed: []Installed{inst(t, "x", "1.0", "y<2"), inst(t, "y", "1.0")}}, "y>=2")
		var ce *ConflictError
		if !errors.As(err, &ce) || len(ce.InstalledDependents()) != 1 {
			t.Fatalf("want conflict naming x, got %v", err)
		}
	})

	t.Run("pre-existing breakage in the environment does not block unrelated installs", func(t *testing.T) {
		idx := newIndex().add("p", "1.0")
		got, err := resolve(t, idx, ResolverOptions{Installed: []Installed{inst(t, "x", "1.0", "y==1.0"), inst(t, "y", "2.0")}}, "p")
		if err != nil || got["p"] != "1.0" {
			t.Fatalf("got %v, %v", got, err)
		}
	})

	t.Run("installed package's own old requirements disappear when it is upgraded", func(t *testing.T) {
		idx := newIndex().add("x", "1.0", "y==1.0").add("x", "2.0", "y>=2").add("y", "1.0").add("y", "2.0")
		got, err := resolve(t, idx, ResolverOptions{Installed: []Installed{inst(t, "x", "1.0", "y==1.0"), inst(t, "y", "1.0")}}, "x>=2")
		if err == nil {
			t.Fatalf("upgrading x needs y>=2 but y is installed at 1.0 and not requested; got %v", got)
		}
	})

	t.Run("immutable pin conflicts with request", func(t *testing.T) {
		idx := newIndex().add("n", "1.0").add("n", "2.0")
		_, err := resolve(t, idx, ResolverOptions{Immutables: []config.ImmutablePackage{{Name: "n", Version: "1.0"}}}, "n>=2")
		var ie *ImmutableConflictError
		if !errors.As(err, &ie) {
			t.Fatalf("want ImmutableConflictError, got %T %v", err, err)
		}
	})

	t.Run("unknown package", func(t *testing.T) {
		_, err := resolve(t, newIndex(), ResolverOptions{}, "ghost")
		var re *ResolutionError
		if !errors.As(err, &re) {
			t.Fatalf("want ResolutionError, got %T %v", err, err)
		}
	})

	t.Run("provider failure is reported, not retried as a conflict", func(t *testing.T) {
		idx := newIndex().add("a", "1.0")
		idx.err = errors.New("network down")
		_, err := resolve(t, idx, ResolverOptions{}, "a")
		if err == nil || !strings.Contains(err.Error(), "network down") {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestResolveCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	idx := newIndex().add("a", "1.0")
	_, err := New(ResolverOptions{Provider: idx, Context: ctx}).Resolve(reqs(t, "a"))
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
}

func TestResolveDeterministic(t *testing.T) {
	idx := func() *fakeIndex {
		return newIndex().add("a", "1", "b", "c", "d").add("b", "1").add("c", "1").add("d", "1")
	}
	var first string
	for i := 0; i < 10; i++ {
		res, err := New(ResolverOptions{Provider: idx()}).Resolve(reqs(t, "a"))
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, p := range res.Packages {
			names = append(names, p.Name.Normalized()+"=="+p.Version.String())
		}
		got := strings.Join(names, ",")
		if first == "" {
			first = got
		} else if got != first {
			t.Fatalf("non-deterministic: %s vs %s", got, first)
		}
	}
}

func TestResolvedDepsRecorded(t *testing.T) {
	idx := newIndex().add("a", "1", "b>=1", `skip; sys_platform == "plan9"`).add("b", "1")
	res, err := New(ResolverOptions{Provider: idx}).Resolve(reqs(t, "a"))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range res.Packages {
		if p.Name.Normalized() == "a" && (len(p.Deps) != 1 || p.Deps[0].Name.Normalized() != "b") {
			t.Errorf("deps of a = %v, want only b", p.Deps)
		}
	}
}

func TestMarkerEnvFor(t *testing.T) {
	tests := []struct {
		py, goos, arch    string
		short, plat, mach string
	}{
		{"311", "linux", "amd64", "3.11", "linux", "x86_64"},
		{"3.12.1", "darwin", "arm64", "3.12", "darwin", "arm64"},
		{"3.10", "windows", "amd64", "3.10", "win32", "AMD64"},
		{"3.9", "linux", "arm64", "3.9", "linux", "aarch64"},
	}
	for _, tt := range tests {
		e := markerEnvFor(tt.py, tt.goos, tt.arch)
		if e.PythonVersion != tt.short || e.SysPlatform != tt.plat || e.PlatformMachine != tt.mach {
			t.Errorf("%+v -> %+v", tt, e)
		}
	}
}

func mustVer(s string) pep440.Version {
	v, err := pep440.Parse(s)
	if err != nil {
		panic(err)
	}
	return v
}

func name(s string) types.PackageName { return types.NewPackageName(s) }

func platformTags() *platform.TagSet { return platform.GenerateTags("311", platform.Current()) }

func TestCheckInstalled(t *testing.T) {
	env := DefaultMarkerEnvironment("3.11")
	tests := []struct {
		name      string
		installed []Installed
		want      []string
	}{
		{"consistent", []Installed{inst(t, "x", "1.0", "y==1.0"), inst(t, "y", "1.0")}, nil},
		{"missing dependency", []Installed{inst(t, "x", "1.0", "y")}, []string{"x 1.0 requires y, which is not installed"}},
		{"version conflict", []Installed{inst(t, "x", "1.0", "y==1.0"), inst(t, "y", "2.0")}, []string{"x 1.0 requires y==1.0, but y 2.0 is installed"}},
		{"markers that do not apply are ignored", []Installed{inst(t, "x", "1.0", `win; sys_platform == "plan9"`, `old; python_version < "3.8"`)}, nil},
		{"extras-only requirements are ignored", []Installed{inst(t, "x", "1.0", `fast; extra == "speed"`)}, nil},
		{"name normalisation", []Installed{inst(t, "x", "1.0", "Foo_Bar>=1"), inst(t, "foo-bar", "1.2")}, nil},
		{"sorted output", []Installed{inst(t, "b", "1", "m"), inst(t, "a", "1", "n")}, []string{"a 1 requires n, which is not installed", "b 1 requires m, which is not installed"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			for _, p := range CheckInstalled(tt.installed, env) {
				got = append(got, p.String())
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}
