package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Kartikey2011yadav/fpm/pkg/types"
)

func TestDistInfoName(t *testing.T) {
	tests := []struct {
		in   string
		want string
		ok   bool
	}{
		{"foo-1.0.dist-info", "foo", true},
		{"foo_bar-1.0.dist-info", "foo-bar", true},
		{"Foo_Bar-2.0.post1+local.dist-info", "foo-bar", true},
		{"foo-1.0.egg-info", "", false},
		{"foo.dist-info", "", false},
		{"-1.0.dist-info", "", false},
	}
	for _, tt := range tests {
		got, ok := distInfoName(tt.in)
		if got != tt.want || ok != tt.ok {
			t.Errorf("distInfoName(%q) = %q,%v want %q,%v", tt.in, got, ok, tt.want, tt.ok)
		}
	}
}

func TestFindDistInfoIsExact(t *testing.T) {
	sp := t.TempDir()
	for _, d := range []string{"foo_bar-2.0.dist-info", "foo-1.0.dist-info", "foobar-3.0.dist-info", "other-1.dist-info"} {
		os.MkdirAll(filepath.Join(sp, d), 0o755)
	}
	tests := []struct{ name, want string }{
		{"foo", "foo-1.0.dist-info"},
		{"foo-bar", "foo_bar-2.0.dist-info"},
		{"Foo_Bar", "foo_bar-2.0.dist-info"},
		{"foobar", "foobar-3.0.dist-info"},
		{"fo", ""},
		{"missing", ""},
	}
	for _, tt := range tests {
		got := findDistInfo(sp, types.NewPackageName(tt.name))
		want := ""
		if tt.want != "" {
			want = filepath.Join(sp, tt.want)
		}
		if got != want {
			t.Errorf("findDistInfo(%q) = %q, want %q", tt.name, got, want)
		}
	}
}
