package env

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestReadRequires(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "x-1.0.dist-info")
	os.MkdirAll(dir, 0o755)
	meta := "Metadata-Version: 2.1\nName: x\nVersion: 1.0\nRequires-Dist: y (==1.0)\nRequires-Dist: z>=2; extra == \"fast\"\n\nRequires-Dist: not-a-header\n"
	os.WriteFile(filepath.Join(dir, "METADATA"), []byte(meta), 0o644)

	got := ReadRequires(dir)
	want := []string{"y (==1.0)", `z>=2; extra == "fast"`}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if ReadRequires(filepath.Join(t.TempDir(), "missing")) != nil || ReadRequires("") != nil {
		t.Error("missing metadata should yield nil")
	}
}
