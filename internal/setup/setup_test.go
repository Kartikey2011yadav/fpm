package setup

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Kartikey2011yadav/fpm/internal/config"
	"github.com/Kartikey2011yadav/fpm/internal/features"
)

// env isolates all fpm locations under a temp HOME and returns it.
func env(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("XDG_CONFIG_DIRS", "")
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	for _, k := range []string{"FPM_CACHE_DIR", "FPM_DATA_DIR", "FPM_CONFIG_DIR", "FPM_TOOL_BIN_DIR",
		"FPM_PYTHON_INSTALL_DIR", "FPM_TOOL_DIR", "FPM_MODE", "FPM_SHARED_CACHE_DIR"} {
		t.Setenv(k, "")
	}
	return home
}

func run(t *testing.T, opts Options, input string) (*Plan, string, error) {
	t.Helper()
	var out bytes.Buffer
	plan, err := Run(opts, strings.NewReader(input), &out)
	return plan, out.String(), err
}

func readConfig(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(config.UserConfigPath())
	if err != nil {
		return ""
	}
	return string(data)
}

func TestExpressYesWritesNothingCustom(t *testing.T) {
	env(t)
	plan, _, err := run(t, Options{Yes: true, BinDir: "/opt/fpm/bin"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(plan.Features, features.Defaults()) {
		t.Errorf("express should use recommended features, got %v", plan.Features)
	}
	cfg := readConfig(t)
	if strings.Contains(cfg, "[paths]") || strings.Contains(cfg, "[features]") {
		t.Errorf("express with defaults must not pin anything:\n%s", cfg)
	}
	if _, err := os.Stat(filepath.Join(plan.ConfigDir, "install-receipt.json")); err != nil {
		t.Errorf("receipt missing: %v", err)
	}
}

func TestExpressInteractiveConfirm(t *testing.T) {
	env(t)
	// "1" = Express, "" = accept default Yes to confirm
	if _, _, err := run(t, Options{}, "1\n\n"); err != nil {
		t.Fatal(err)
	}
	// decline
	_, _, err := run(t, Options{}, "1\nn\n")
	if err == nil || !strings.Contains(err.Error(), "cancelled") {
		t.Errorf("decline should cancel, got %v", err)
	}
}

func TestAdvancedInteractive(t *testing.T) {
	home := env(t)
	cache := filepath.Join(home, "big", "cache")
	data := filepath.Join(home, "big", "data")
	bundle := writeTestCA(t, home)
	input := strings.Join([]string{
		"2",       // Advanced
		cache,     // cache
		data,      // data
		"",        // python dir: follows data
		"",        // config dir default
		"",        // tool bin default
		"n",       // multi-user
		"BUNDLE",  // ca bundle
		"2,3", "", // toggle vcs and tools off, accept
		"y", // apply
	}, "\n") + "\n"
	input = strings.Replace(input, "BUNDLE", bundle, 1)
	plan, out, err := run(t, Options{BinDir: "/opt/fpm/bin"}, input)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if plan.CacheDir != cache || plan.DataDir != data {
		t.Errorf("paths not taken: %+v", plan)
	}
	if plan.PythonDir != filepath.Join(data, "python") {
		t.Errorf("python dir should follow data dir, got %s", plan.PythonDir)
	}
	if plan.CABundle != bundle {
		t.Errorf("ca bundle = %q, want %q", plan.CABundle, bundle)
	}
	if reflect.DeepEqual(plan.Features, features.Defaults()) {
		t.Fatal("features should differ from defaults")
	}
	// Persisted and visible through the same resolution the CLI uses.
	if config.CacheDir() != cache || config.DataDir() != data || config.PythonInstallDir() != filepath.Join(data, "python") {
		t.Errorf("config.* did not pick up saved paths: %s %s %s", config.CacheDir(), config.DataDir(), config.PythonInstallDir())
	}
	if features.Enabled("vcs") || features.Enabled("tools") {
		t.Error("vcs/tools should be disabled")
	}
	if !features.Enabled("audit") || !features.Enabled("core") {
		t.Error("audit/core should stay enabled")
	}
	for _, d := range []string{cache, data} {
		if st, err := os.Stat(d); err != nil || !st.IsDir() {
			t.Errorf("%s not created", d)
		}
	}
	if !strings.Contains(readConfig(t), "ca-bundle") || config.CABundle() != bundle {
		t.Errorf("ca-bundle not saved:\n%s", readConfig(t))
	}
}

func TestFlagsSkipQuestionsInAdvanced(t *testing.T) {
	home := env(t)
	cache := filepath.Join(home, "c")
	plan, out, err := run(t, Options{Mode: ModeAdvanced, CacheDir: cache, Features: "vcs"},
		strings.Join([]string{"", "", "", "", "", "n", "", "y"}, "\n")+"\n")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if strings.Contains(out, "Cache directory") {
		t.Error("cache question should be skipped when --cache-dir is given")
	}
	if strings.Contains(out, "Features to include") {
		t.Error("features question should be skipped when --features is given")
	}
	if plan.CacheDir != cache || !reflect.DeepEqual(plan.Features, []string{"core", "vcs"}) {
		t.Errorf("plan = %+v", plan)
	}
}

func TestNonInteractiveFlags(t *testing.T) {
	home := env(t)
	cache := filepath.Join(home, "fast", "cache")
	plan, _, err := run(t, Options{Yes: true, CacheDir: cache, NoFeatures: "vcs,audit", MultiUser: true}, "")
	if err != nil {
		t.Fatal(err)
	}
	if plan.CacheDir != cache {
		t.Errorf("cache = %s", plan.CacheDir)
	}
	want := []string{"core", "tools", "build", "pip-compat"}
	if !reflect.DeepEqual(plan.Features, want) {
		t.Errorf("features = %v, want %v", plan.Features, want)
	}
	if !strings.Contains(readConfig(t), `mode = "multi-user"`) {
		t.Errorf("multi-user not saved:\n%s", readConfig(t))
	}
}

func TestUnknownFeatureRejected(t *testing.T) {
	env(t)
	_, _, err := run(t, Options{Yes: true, Features: "bogus"}, "")
	if err == nil || !strings.Contains(err.Error(), "unknown feature") {
		t.Errorf("err = %v", err)
	}
}

func TestInputClosedMidAdvanced(t *testing.T) {
	env(t)
	_, _, err := run(t, Options{Mode: ModeAdvanced}, "/x\n")
	if err != ErrInputClosed {
		t.Errorf("err = %v, want ErrInputClosed", err)
	}
}

func TestRerunRestoresDefaultsAndPreservesOtherConfig(t *testing.T) {
	home := env(t)
	if err := config.UpdateUserConfig(func(m map[string]any) { m["log"] = map[string]any{"level": "debug"} }); err != nil {
		t.Fatal(err)
	}
	if _, _, err := run(t, Options{Yes: true, CacheDir: filepath.Join(home, "x"), NoFeatures: "vcs"}, ""); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(readConfig(t), "[paths]") {
		t.Fatal("expected custom paths")
	}
	// Re-run with the platform default cache and all features again.
	if _, _, err := run(t, Options{Yes: true, CacheDir: config.DefaultCacheDir(), Features: strings.Join(features.IDs(), ",")}, ""); err != nil {
		t.Fatal(err)
	}
	cfg := readConfig(t)
	if strings.Contains(cfg, "[paths]") || strings.Contains(cfg, "[features]") {
		t.Errorf("defaults should clear overrides:\n%s", cfg)
	}
	if !strings.Contains(cfg, `level = "debug"`) {
		t.Errorf("unrelated config lost:\n%s", cfg)
	}
}

func TestCustomConfigDirUsesPointer(t *testing.T) {
	home := env(t)
	custom := filepath.Join(home, "cfg-elsewhere")
	if _, _, err := run(t, Options{Yes: true, ConfigDir: custom, NoFeatures: "audit"}, ""); err != nil {
		t.Fatal(err)
	}
	if config.ConfigDir() != custom {
		t.Errorf("ConfigDir = %s, want %s", config.ConfigDir(), custom)
	}
	if _, err := os.Stat(filepath.Join(custom, "config.toml")); err != nil {
		t.Errorf("config not written to custom dir: %v", err)
	}
	if features.Enabled("audit") {
		t.Error("audit should be disabled via the relocated config")
	}
}

func TestReceiptContents(t *testing.T) {
	env(t)
	plan, _, err := run(t, Options{Yes: true, Version: "1.2.3", BinDir: "/opt/b"}, "")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(plan.ConfigDir, "install-receipt.json"))
	if err != nil {
		t.Fatal(err)
	}
	var r Receipt
	if err := json.Unmarshal(data, &r); err != nil {
		t.Fatal(err)
	}
	if r.Version != "1.2.3" || r.BinDir == "" || r.InstalledAt.IsZero() || len(r.Features) == 0 {
		t.Errorf("receipt = %+v", r)
	}
}

func TestEmptyPathRejected(t *testing.T) {
	p := Plan{BinDir: "/b", CacheDir: " ", DataDir: "/d", ConfigDir: "/c", ToolBinDir: "/t", PythonDir: "/p", Features: []string{"core"}}
	if err := normalizePlan(&p); err == nil {
		t.Error("expected error for empty cache dir")
	}
}

func TestPrompterMultiSelect(t *testing.T) {
	items := []Item{{Label: "core", Locked: true}, {Label: "a", On: true}, {Label: "b"}}
	tests := []struct {
		name, in string
		want     []bool
	}{
		{"accept", "\n", []bool{true, true, false}},
		{"toggle", "2,3\n\n", []bool{true, false, true}},
		{"space separated", "3 2\n\n", []bool{true, false, true}},
		{"all", "a\n\n", []bool{true, true, true}},
		{"none keeps locked", "n\n\n", []bool{true, false, false}},
		{"locked can't toggle", "1\n\n", []bool{true, true, false}},
		{"invalid ignored", "9,x,3\n\n", []bool{true, true, true}},
		{"eof accepts current", "", []bool{true, true, false}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			got := NewPrompter(strings.NewReader(tt.in), &out).MultiSelect("q", items)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestPrompterSelectAndConfirm(t *testing.T) {
	opts := []Option{{Label: "one"}, {Label: "two"}}
	var out bytes.Buffer
	if got := NewPrompter(strings.NewReader("x\n3\n2\n"), &out).Select("q", opts, 0); got != 1 {
		t.Errorf("select = %d", got)
	}
	if got := NewPrompter(strings.NewReader("\n"), &out).Select("q", opts, 1); got != 1 {
		t.Errorf("default select = %d", got)
	}
	c := NewPrompter(strings.NewReader("maybe\nY\n"), &out)
	if !c.Confirm("ok?", false) {
		t.Error("confirm should re-ask then accept Y")
	}
	if NewPrompter(strings.NewReader("n\n"), &out).Confirm("ok?", true) {
		t.Error("n should be false")
	}
}

func TestExpandTilde(t *testing.T) {
	home := env(t)
	if got := expand("~/fpm"); got != filepath.Join(home, "fpm") {
		t.Errorf("expand = %s", got)
	}
}

func writeTestCA(t *testing.T, dir string) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test ca"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "corp-ca.pem")
	if err := os.WriteFile(p, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCABundleValidation(t *testing.T) {
	home := env(t)
	bad := filepath.Join(home, "bad.pem")
	os.WriteFile(bad, []byte("junk"), 0o644)
	for name, path := range map[string]string{"missing": filepath.Join(home, "nope.pem"), "invalid": bad} {
		if _, _, err := run(t, Options{Yes: true, CABundle: path}, ""); err == nil {
			t.Errorf("%s bundle should be rejected", name)
		}
	}
	good := writeTestCA(t, home)
	if _, _, err := run(t, Options{Yes: true, CABundle: good}, ""); err != nil {
		t.Fatal(err)
	}
	// re-running without a bundle in interactive Advanced keeps it unless blanked
	if config.CABundle() != good {
		t.Fatalf("bundle not persisted: %q", config.CABundle())
	}
}
