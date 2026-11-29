package cli

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	fpmErrors "github.com/Kartikey2011yadav/fpm/pkg/errors"
)

// fakePyPI serves a PEP 691 simple index with synthetic pure-Python wheels.
type fakePyPI struct {
	srv    *httptest.Server
	wheels map[string][]byte           // filename -> bytes
	index  map[string][]map[string]any // project -> files
}

func newFakePyPI(t *testing.T) *fakePyPI {
	t.Helper()
	f := &fakePyPI{wheels: map[string][]byte{}, index: map[string][]map[string]any{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/simple/", func(w http.ResponseWriter, r *http.Request) {
		name := strings.Trim(strings.TrimPrefix(r.URL.Path, "/simple/"), "/")
		files, ok := f.index[name]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.pypi.simple.v1+json")
		json.NewEncoder(w).Encode(map[string]any{"meta": map[string]string{"api-version": "1.0"}, "name": name, "files": files})
	})
	mux.HandleFunc("/files/", func(w http.ResponseWriter, r *http.Request) {
		data, ok := f.wheels[strings.TrimPrefix(r.URL.Path, "/files/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(data)
	})
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

// add publishes name==version as a py3-none-any wheel with the given Requires-Dist.
func (f *fakePyPI) add(t *testing.T, name, version string, requires ...string) {
	t.Helper()
	norm := strings.ReplaceAll(name, "-", "_")
	distInfo := fmt.Sprintf("%s-%s.dist-info", norm, version)
	meta := fmt.Sprintf("Metadata-Version: 2.1\nName: %s\nVersion: %s\n", name, version)
	for _, r := range requires {
		meta += "Requires-Dist: " + r + "\n"
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for fname, body := range map[string]string{
		norm + "/__init__.py":       fmt.Sprintf("VERSION = %q\n", version),
		distInfo + "/METADATA":      meta,
		distInfo + "/WHEEL":         "Wheel-Version: 1.0\nGenerator: fpm-test\nRoot-Is-Purelib: true\nTag: py3-none-any\n",
		distInfo + "/RECORD":        "",
		distInfo + "/top_level.txt": norm + "\n",
	} {
		w, _ := zw.Create(fname)
		w.Write([]byte(body))
	}
	zw.Close()

	filename := fmt.Sprintf("%s-%s-py3-none-any.whl", norm, version)
	f.wheels[filename] = buf.Bytes()
	sum := sha256.Sum256(buf.Bytes())
	proj := strings.ToLower(strings.ReplaceAll(name, "_", "-"))
	f.index[proj] = append(f.index[proj], map[string]any{
		"filename": filename,
		"url":      f.srv.URL + "/files/" + filename,
		"hashes":   map[string]string{"sha256": hex.EncodeToString(sum[:])},
	})
}

// project sets up an isolated fpm home and a fake venv, then chdirs into the project.
func project(t *testing.T, idx *fakePyPI) (sitePackages string) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("FPM_CACHE_DIR", filepath.Join(root, "cache"))
	t.Setenv("FPM_DATA_DIR", filepath.Join(root, "data"))
	t.Setenv("FPM_CONFIG_DIR", filepath.Join(root, "config"))
	t.Setenv("FPM_INDEX_URL", idx.srv.URL+"/simple")
	t.Setenv("FPM_MODE", "single-user")

	proj := filepath.Join(root, "proj")
	venvDir := filepath.Join(proj, ".venv")
	binDir := filepath.Join(venvDir, "bin")
	sitePackages = filepath.Join(venvDir, "lib", "python3.11", "site-packages")
	if runtimeIsWindows() {
		binDir = filepath.Join(venvDir, "Scripts")
		sitePackages = filepath.Join(venvDir, "Lib", "site-packages")
	}
	for _, d := range []string{binDir, sitePackages} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(venvDir, "pyvenv.cfg"), []byte("home = /usr/bin\nversion = 3.11.4\n"), 0o644)
	pyName := "python3"
	if runtimeIsWindows() {
		pyName = "python.exe"
	}
	os.WriteFile(filepath.Join(binDir, pyName), []byte("#!/bin/sh\n"), 0o755)
	t.Chdir(proj)
	return sitePackages
}

func installPkgs(args ...string) error { return runInstall(installCmd, args) }

func installedVersion(t *testing.T, sitePackages, name string) string {
	t.Helper()
	matches, _ := filepath.Glob(filepath.Join(sitePackages, name+"-*.dist-info"))
	if len(matches) == 0 {
		return ""
	}
	base := filepath.Base(matches[0])
	return strings.TrimSuffix(strings.TrimPrefix(base, name+"-"), ".dist-info")
}

func TestInstallEndToEnd(t *testing.T) {
	if runtimeIsWindows() {
		t.Skip("fake-venv layout and link semantics are only validated on Unix; resolver logic is covered cross-platform in internal/resolver")
	}
	idx := newFakePyPI(t)
	idx.add(t, "x", "1.0", "y==1.0")
	idx.add(t, "y", "1.0")
	idx.add(t, "y", "2.0")
	idx.add(t, "p", "1.0", "y>=2")
	idx.add(t, "z", "1.0", "y>=1")
	sp := project(t, idx)

	if err := installPkgs("x"); err != nil {
		t.Fatalf("install x: %v", err)
	}
	if installedVersion(t, sp, "x") != "1.0" || installedVersion(t, sp, "y") != "1.0" {
		t.Fatalf("x/y not installed correctly: x=%q y=%q", installedVersion(t, sp, "x"), installedVersion(t, sp, "y"))
	}

	t.Run("a new package that needs a different y is refused and nothing changes", func(t *testing.T) {
		err := installPkgs("p")
		if err == nil {
			t.Fatal("expected a dependency conflict, install silently succeeded")
		}
		var fe *fpmErrors.FpmError
		if !errors.As(err, &fe) || fe.Message != "Dependency conflict" {
			t.Fatalf("want Dependency conflict error, got %T: %v", err, err)
		}
		if !strings.Contains(fe.Hint, "x 1.0") {
			t.Errorf("hint should name the installed dependent x 1.0, got: %s", fe.Hint)
		}
		if got := installedVersion(t, sp, "y"); got != "1.0" {
			t.Errorf("y was changed to %q despite the conflict", got)
		}
		if installedVersion(t, sp, "p") != "" {
			t.Error("p must not be installed after a conflict")
		}
	})

	t.Run("explicitly upgrading y is refused while x pins it", func(t *testing.T) {
		if err := installPkgs("y>=2"); err == nil {
			t.Fatal("expected conflict")
		}
		if got := installedVersion(t, sp, "y"); got != "1.0" {
			t.Errorf("y = %q, want 1.0", got)
		}
	})

	t.Run("a compatible package installs and reuses the installed y", func(t *testing.T) {
		if err := installPkgs("z"); err != nil {
			t.Fatalf("install z: %v", err)
		}
		if installedVersion(t, sp, "z") != "1.0" || installedVersion(t, sp, "y") != "1.0" {
			t.Errorf("z=%q y=%q", installedVersion(t, sp, "z"), installedVersion(t, sp, "y"))
		}
	})

	t.Run("fpm.lock keeps earlier packages after a later install (regression: lock was overwritten)", func(t *testing.T) {
		data, err := os.ReadFile("fpm.lock")
		if err != nil {
			t.Fatalf("no lockfile: %v", err)
		}
		for _, name := range []string{`name = "x"`, `name = "y"`, `name = "z"`} {
			if !strings.Contains(string(data), name) {
				t.Errorf("fpm.lock lost %s:\n%s", name, data)
			}
		}
	})

	t.Run("re-installing something already satisfied is a no-op", func(t *testing.T) {
		if err := installPkgs("y>=1"); err != nil {
			t.Fatalf("already-satisfied install failed: %v", err)
		}
	})
}
