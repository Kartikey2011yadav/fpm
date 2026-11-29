package features

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func isolate(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "cfg"))
	t.Setenv("APPDATA", filepath.Join(home, "appdata"))
	t.Setenv("FPM_CONFIG_DIR", filepath.Join(home, "fpmcfg"))
}

func TestNormalize(t *testing.T) {
	tests := []struct {
		name    string
		in      []string
		want    []string
		wantErr bool
	}{
		{"empty keeps core", nil, []string{"core"}, false},
		{"adds core, catalogue order", []string{"tools", "vcs"}, []string{"core", "vcs", "tools"}, false},
		{"dedupe", []string{"vcs", "vcs"}, []string{"core", "vcs"}, false},
		{"unknown", []string{"bogus"}, nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Normalize(tt.in)
			if (err != nil) != tt.wantErr || !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Normalize(%v) = %v, %v", tt.in, got, err)
			}
		})
	}
}

func TestDefaultsEnableEverything(t *testing.T) {
	isolate(t)
	for _, f := range Catalogue {
		if !Enabled(f.ID) {
			t.Errorf("%s should be on by default", f.ID)
		}
	}
}

func TestSaveAndCurrent(t *testing.T) {
	isolate(t)
	if err := Save([]string{"tools"}); err != nil {
		t.Fatal(err)
	}
	if Enabled("vcs") || Enabled("audit") {
		t.Error("vcs/audit should be off")
	}
	if !Enabled("tools") || !Enabled(Core) {
		t.Error("tools and core should be on")
	}
	if err := Reset(); err != nil {
		t.Fatal(err)
	}
	if !Enabled("vcs") {
		t.Error("reset should restore defaults")
	}
}

func TestCoreCannotBeDisabledViaConfig(t *testing.T) {
	isolate(t)
	cfg := filepath.Join(os.Getenv("FPM_CONFIG_DIR"), "config.toml")
	os.MkdirAll(filepath.Dir(cfg), 0o755)
	os.WriteFile(cfg, []byte("[features]\nenabled = []\n"), 0o644)
	if !Enabled(Core) {
		t.Error("core must stay on even with an empty list")
	}
	if Enabled("vcs") {
		t.Error("explicit empty list means optional features are off")
	}
}

func TestUnknownIDsInConfigIgnored(t *testing.T) {
	s := FromIDs([]string{"vcs", "from-the-future"})
	if !s["vcs"] || s["from-the-future"] {
		t.Errorf("set = %v", s)
	}
}

func TestFeatureOfCommand(t *testing.T) {
	if f, ok := FeatureOfCommand("snapshot"); !ok || f.ID != "vcs" {
		t.Errorf("snapshot -> %v %v", f.ID, ok)
	}
	if _, ok := FeatureOfCommand("install"); ok {
		t.Error("install is core, not optional")
	}
}

func TestCatalogueCommandsUnique(t *testing.T) {
	seen := map[string]string{}
	for _, f := range Catalogue {
		for _, c := range f.Commands {
			if prev, dup := seen[c]; dup {
				t.Errorf("command %s in both %s and %s", c, prev, f.ID)
			}
			seen[c] = f.ID
		}
	}
}
