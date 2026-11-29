package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// isolate points every config location at temp dirs and clears fpm env overrides.
func isolate(t *testing.T) (cfgDir string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "xdg-config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "xdg-data"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "xdg-cache"))
	t.Setenv("XDG_CONFIG_DIRS", "")
	t.Setenv("APPDATA", filepath.Join(home, "appdata"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "localappdata"))
	for _, k := range []string{"FPM_CACHE_DIR", "FPM_DATA_DIR", "FPM_CONFIG_DIR", "FPM_TOOL_BIN_DIR",
		"FPM_PYTHON_INSTALL_DIR", "FPM_TOOL_DIR", "FPM_MODE", "FPM_SHARED_CACHE_DIR"} {
		t.Setenv(k, "")
	}
	return DefaultConfigDir()
}

func writeUserConfig(t *testing.T, dir, body string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPathsFromConfig(t *testing.T) {
	cfgDir := isolate(t)
	writeUserConfig(t, cfgDir, `
[paths]
cache = "/custom/cache"
data = "/custom/data"
tool-bin = "/custom/bin"
python = "/custom/py"
tools = "/custom/tools"
`)
	tests := []struct {
		name string
		got  func() string
		want string
	}{
		{"cache", CacheDir, "/custom/cache"},
		{"data", DataDir, "/custom/data"},
		{"bin", BinDir, "/custom/bin"},
		{"python", PythonInstallDir, "/custom/py"},
		{"tools", ToolsDir, "/custom/tools"},
	}
	for _, tt := range tests {
		if got := tt.got(); got != tt.want {
			t.Errorf("%s = %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestEnvOverridesConfigPaths(t *testing.T) {
	cfgDir := isolate(t)
	writeUserConfig(t, cfgDir, "[paths]\ncache = \"/from/config\"\ndata = \"/from/config\"\n")
	t.Setenv("FPM_CACHE_DIR", "/from/env")
	t.Setenv("FPM_DATA_DIR", "/from/env")
	if CacheDir() != "/from/env" || DataDir() != "/from/env" {
		t.Errorf("env should win: cache=%q data=%q", CacheDir(), DataDir())
	}
}

func TestLegacyCacheDirKey(t *testing.T) {
	cfgDir := isolate(t)
	writeUserConfig(t, cfgDir, "[cache]\ndir = \"/legacy/cache\"\n")
	if got := CacheDir(); got != "/legacy/cache" {
		t.Errorf("CacheDir = %q, want legacy [cache] dir", got)
	}
	writeUserConfig(t, cfgDir, "[cache]\ndir = \"/legacy/cache\"\n[paths]\ncache = \"/new/cache\"\n")
	if got := CacheDir(); got != "/new/cache" {
		t.Errorf("[paths] should beat [cache]: %q", got)
	}
}

func TestDefaultsWhenNoConfig(t *testing.T) {
	isolate(t)
	if CacheDir() != DefaultCacheDir() || DataDir() != DefaultDataDir() || BinDir() != DefaultBinDir() {
		t.Error("expected platform defaults with no config")
	}
	if PythonInstallDir() != filepath.Join(DefaultDataDir(), "python") {
		t.Errorf("python dir = %q", PythonInstallDir())
	}
}

func TestConfigReloadedOnChange(t *testing.T) {
	cfgDir := isolate(t)
	writeUserConfig(t, cfgDir, "[paths]\ndata = \"/one\"\n")
	if DataDir() != "/one" {
		t.Fatalf("DataDir = %q", DataDir())
	}
	writeUserConfig(t, cfgDir, "[paths]\ndata = \"/two-longer\"\n")
	future := mustFuture(t, filepath.Join(cfgDir, "config.toml"))
	_ = future
	if DataDir() != "/two-longer" {
		t.Errorf("config change not picked up: %q", DataDir())
	}
}

func mustFuture(t *testing.T, p string) bool {
	t.Helper()
	// guarantee a distinct mtime on coarse-grained filesystems
	st, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	later := st.ModTime().Add(2e9)
	if err := os.Chtimes(p, later, later); err != nil {
		t.Fatal(err)
	}
	return true
}

func TestConfigDirPointer(t *testing.T) {
	isolate(t)
	custom := filepath.Join(t.TempDir(), "my-config")
	if err := SetConfigDirPointer(custom); err != nil {
		t.Fatal(err)
	}
	if got := ConfigDir(); got != custom {
		t.Errorf("ConfigDir = %q, want %q", got, custom)
	}
	t.Setenv("FPM_CONFIG_DIR", "/env/config")
	if ConfigDir() != "/env/config" {
		t.Error("env should beat pointer")
	}
	t.Setenv("FPM_CONFIG_DIR", "")
	if err := SetConfigDirPointer(DefaultConfigDir()); err != nil {
		t.Fatal(err)
	}
	if ConfigDir() != DefaultConfigDir() {
		t.Error("pointer should be removed when set to default")
	}
}

func TestMultiUserModeFromConfig(t *testing.T) {
	cfgDir := isolate(t)
	if IsMultiUserMode() {
		t.Skip("system mode file present on this machine")
	}
	writeUserConfig(t, cfgDir, "[tool]\nmode = \"multi-user\"\n")
	if !IsMultiUserMode() {
		t.Error("tool.mode=multi-user should enable multi-user mode")
	}
	t.Setenv("FPM_MODE", "single-user")
	if IsMultiUserMode() {
		t.Error("FPM_MODE env should win")
	}
}

func TestUpdateUserConfigPreservesOtherKeys(t *testing.T) {
	cfgDir := isolate(t)
	writeUserConfig(t, cfgDir, "[log]\nlevel = \"debug\"\n")
	err := UpdateUserConfig(func(m map[string]any) {
		m["features"] = map[string]any{"enabled": []string{"core", "vcs"}}
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg, _ := Load("")
	if cfg.Log.Level != "debug" {
		t.Error("existing key lost")
	}
	if got := ConfiguredFeatures(); len(got) != 2 || got[1] != "vcs" {
		t.Errorf("features = %v", got)
	}
	if cfg.Features.Enabled == nil {
		t.Error("Load should expose [features]")
	}
}

// Regression: on filesystems with coarse mtimes (Linux CI), two quick writes
// share an mtime; a programmatic update must still be visible immediately.
func TestUpdateUserConfigVisibleDespiteSameMtime(t *testing.T) {
	cfgDir := isolate(t)
	path := filepath.Join(cfgDir, "config.toml")
	set := func(feats ...string) {
		if err := UpdateUserConfig(func(m map[string]any) {
			if feats == nil {
				delete(m, "features")
			} else {
				m["features"] = map[string]any{"enabled": feats}
			}
		}); err != nil {
			t.Fatal(err)
		}
		// force an identical mtime after every write
		fixed := time.Unix(1_700_000_000, 0)
		os.Chtimes(path, fixed, fixed)
	}
	set("core", "vcs")
	if got := ConfiguredFeatures(); len(got) != 2 {
		t.Fatalf("features = %v", got)
	}
	set() // reset -> unset
	if got := ConfiguredFeatures(); got != nil {
		t.Errorf("stale cache after reset: %v", got)
	}
	set("core", "vcs")
	set("core", "tools") // same size, same mtime
	if got := ConfiguredFeatures(); len(got) != 2 || got[1] != "tools" {
		t.Errorf("stale cache after same-size rewrite: %v", got)
	}
}
