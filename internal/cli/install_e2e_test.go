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

	metadata  map[string]string // filename -> METADATA, served as <file>.metadata (PEP 658)
	entry     map[string]string // project -> entry_points.txt
	wheelHits int               // wheel downloads served
}

func newFakePyPI(t *testing.T) *fakePyPI {
	t.Helper()
	f := &fakePyPI{wheels: map[string][]byte{}, index: map[string][]map[string]any{}, metadata: map[string]string{}, entry: map[string]string{}}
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
		file := strings.TrimPrefix(r.URL.Path, "/files/")
		if fn, isMeta := strings.CutSuffix(file, ".metadata"); isMeta {
			if m, ok := f.metadata[fn]; ok {
				w.Write([]byte(m))
				return
			}
			http.NotFound(w, r)
			return
		}
		data, ok := f.wheels[file]
		if ok {
			f.wheelHits++
		}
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
	if ep := f.entry[name]; ep != "" {
		w, _ := zw.Create(distInfo + "/entry_points.txt")
		w.Write([]byte(ep))
	}
	zw.Close()

	filename := fmt.Sprintf("%s-%s-py3-none-any.whl", norm, version)
	f.wheels[filename] = buf.Bytes()
	f.metadata[filename] = meta
	sum := sha256.Sum256(buf.Bytes())
	proj := strings.ToLower(strings.ReplaceAll(name, "_", "-"))
	f.index[proj] = append(f.index[proj], map[string]any{
		"filename":      filename,
		"url":           f.srv.URL + "/files/" + filename,
		"hashes":        map[string]string{"sha256": hex.EncodeToString(sum[:])},
		"core-metadata": true,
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

func TestInstallCreatesLaunchersAndRemoveDeletesThem(t *testing.T) {
	if runtimeIsWindows() {
		t.Skip("Unix launcher layout")
	}
	idx := newFakePyPI(t)
	idx.entry["tool"] = "[console_scripts]\ntoolcmd = tool:main\n"
	idx.add(t, "tool", "1.0")
	sp := project(t, idx)
	bin := filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(sp))), "bin")

	if err := installPkgs("tool"); err != nil {
		t.Fatal(err)
	}
	launcher := filepath.Join(bin, "toolcmd")
	data, err := os.ReadFile(launcher)
	if err != nil {
		t.Fatalf("console script not created: %v", err)
	}
	if !strings.Contains(string(data), "from tool import main") {
		t.Errorf("launcher content:\n%s", data)
	}
	if st, _ := os.Stat(launcher); st.Mode()&0o111 == 0 {
		t.Error("launcher not executable")
	}

	if err := runRemove(removeCmd, []string{"tool"}); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if _, err := os.Stat(launcher); err == nil {
		t.Error("launcher should be removed with the package")
	}
	if installedVersion(t, sp, "tool") != "" {
		t.Error("tool still installed")
	}
}

func TestRemoveDoesNotTouchSimilarlyNamedPackage(t *testing.T) {
	if runtimeIsWindows() {
		t.Skip("Unix layout")
	}
	idx := newFakePyPI(t)
	idx.add(t, "foo", "1.0")
	idx.add(t, "foo-bar", "2.0")
	sp := project(t, idx)
	if err := installPkgs("foo", "foo-bar"); err != nil {
		t.Fatal(err)
	}
	if err := runRemove(removeCmd, []string{"foo"}); err != nil {
		t.Fatal(err)
	}
	if installedVersion(t, sp, "foo") != "" {
		t.Error("foo should be gone")
	}
	if got := installedVersion(t, sp, "foo_bar"); got != "2.0" {
		t.Errorf("foo_bar was damaged by removing foo: %q", got)
	}
}

func TestInstallUsesStandaloneMetadata(t *testing.T) {
	if runtimeIsWindows() {
		t.Skip("Unix layout")
	}
	idx := newFakePyPI(t)
	idx.add(t, "a", "1.0", "b>=1")
	idx.add(t, "b", "1.0")
	project(t, idx)
	if err := installPkgs("a"); err != nil {
		t.Fatal(err)
	}
	// Each wheel is downloaded once to install; resolving must not add extra downloads for metadata.
	if idx.wheelHits != 2 {
		t.Errorf("wheel downloads = %d, want 2 (metadata should come from .metadata files)", idx.wheelHits)
	}
}

func TestCheckCommandReportsBrokenEnvironment(t *testing.T) {
	if runtimeIsWindows() {
		t.Skip("Unix layout")
	}
	idx := newFakePyPI(t)
	idx.add(t, "x", "1.0", "y==1.0")
	idx.add(t, "y", "1.0")
	sp := project(t, idx)
	if err := installPkgs("x"); err != nil {
		t.Fatal(err)
	}
	if err := runCheck(checkCmd, nil); err != nil {
		t.Fatalf("healthy environment reported problems: %v", err)
	}

	// Simulate something else (pip, a manual copy) changing y underneath x.
	if err := os.Rename(filepath.Join(sp, "y-1.0.dist-info"), filepath.Join(sp, "y-2.0.dist-info")); err != nil {
		t.Fatal(err)
	}
	meta := filepath.Join(sp, "y-2.0.dist-info", "METADATA")
	os.Remove(meta) // replace, don't write through a link into the cache
	if err := os.WriteFile(meta, []byte("Metadata-Version: 2.1\nName: y\nVersion: 2.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := runCheck(checkCmd, nil)
	var fe *fpmErrors.FpmError
	if !errors.As(err, &fe) || !strings.Contains(fe.Message, "1 broken requirement") {
		t.Fatalf("want broken-requirement error, got %v", err)
	}
}
