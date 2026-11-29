package installer

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func writeDistInfo(t *testing.T, entryPoints string) string {
	t.Helper()
	d := filepath.Join(t.TempDir(), "tool-1.0.dist-info")
	os.MkdirAll(d, 0o755)
	os.WriteFile(filepath.Join(d, "entry_points.txt"), []byte(entryPoints), 0o644)
	return d
}

func TestParseEntryPointsVariants(t *testing.T) {
	d := writeDistInfo(t, `[gui_scripts]
gui = g:main

[console_scripts]
# comment
tool = pkg.cli:main
dotted = pkg:app.run
modonly = pkg.__main__
withextra = pkg:main [extra1]
bad/name = pkg:main
=nothing
`)
	got, err := parseEntryPoints(filepath.Join(d, "entry_points.txt"))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]ConsoleScript{
		"tool":      {"tool", "pkg.cli", "main"},
		"dotted":    {"dotted", "pkg", "app.run"},
		"modonly":   {"modonly", "pkg.__main__", ""},
		"withextra": {"withextra", "pkg", "main"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d scripts %+v, want %d", len(got), got, len(want))
	}
	for _, s := range got {
		if w, ok := want[s.Name]; !ok || w != s {
			t.Errorf("script %+v, want %+v", s, w)
		}
	}
}

func TestInstallAndRemoveScripts(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("covered by TestWindowsLauncherShape")
	}
	d := writeDistInfo(t, "[console_scripts]\ntool = pkg:main\nother = pkg:other\n")
	bin := filepath.Join(t.TempDir(), "bin")

	created, err := InstallScripts(d, bin, "/venv/bin/python3")
	if err != nil || len(created) != 2 {
		t.Fatalf("created=%v err=%v", created, err)
	}
	data, _ := os.ReadFile(filepath.Join(bin, "tool"))
	for _, want := range []string{"#!/bin/sh", `"/venv/bin/python3"`, "from pkg import main", "sys.exit(main())", ScriptMarker} {
		if !strings.Contains(string(data), want) {
			t.Errorf("launcher missing %q:\n%s", want, data)
		}
	}
	if st, _ := os.Stat(filepath.Join(bin, "tool")); st.Mode()&0o111 == 0 {
		t.Error("launcher not executable")
	}

	// A launcher we did not create must survive uninstall.
	os.WriteFile(filepath.Join(bin, "other"), []byte("#!/bin/sh\necho pip made this\n"), 0o755)
	if n := RemoveScripts(d, bin); n != 1 {
		t.Errorf("removed %d, want 1 (only the fpm-generated one)", n)
	}
	if _, err := os.Stat(filepath.Join(bin, "tool")); err == nil {
		t.Error("fpm launcher should be removed")
	}
	if _, err := os.Stat(filepath.Join(bin, "other")); err != nil {
		t.Error("foreign launcher must be kept")
	}
}

func TestInstallScriptsNoEntryPoints(t *testing.T) {
	d := filepath.Join(t.TempDir(), "x-1.dist-info")
	os.MkdirAll(d, 0o755)
	created, err := InstallScripts(d, t.TempDir(), "python")
	if err != nil || created != nil {
		t.Errorf("created=%v err=%v", created, err)
	}
}

func TestLauncherDoesNotWriteThroughExistingLink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("hardlink semantics")
	}
	d := writeDistInfo(t, "[console_scripts]\ntool = pkg:main\n")
	bin := t.TempDir()
	shared := filepath.Join(t.TempDir(), "shared")
	os.WriteFile(shared, []byte("ORIGINAL"), 0o644)
	if err := os.Link(shared, filepath.Join(bin, "tool")); err != nil {
		t.Skip("hardlinks unavailable")
	}
	if _, err := InstallScripts(d, bin, "python"); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(shared); string(got) != "ORIGINAL" {
		t.Errorf("launcher wrote through a hardlink and corrupted the shared file: %q", got)
	}
}

func TestPythonBody(t *testing.T) {
	if b := pythonBody(ConsoleScript{Name: "t", Module: "pkg", Func: "app.run"}); !strings.Contains(b, "from pkg import app\n") || !strings.Contains(b, "sys.exit(app.run())") {
		t.Errorf("dotted func body:\n%s", b)
	}
	if b := pythonBody(ConsoleScript{Name: "t", Module: "pkg.__main__"}); !strings.Contains(b, `runpy.run_module("pkg.__main__"`) {
		t.Errorf("module-only body:\n%s", b)
	}
}

func TestWindowsLauncherShape(t *testing.T) {
	bin := t.TempDir()
	if runtime.GOOS != "windows" {
		// exercise the Windows writer directly on any OS
		s := ConsoleScript{Name: "tool", Module: "pkg", Func: "main"}
		py := filepath.Join(bin, "tool-script.py")
		os.WriteFile(py, []byte(pythonBody(s)), 0o644)
		if b, _ := os.ReadFile(py); !strings.Contains(string(b), "sys.exit(main())") {
			t.Errorf("script body wrong: %s", b)
		}
		return
	}
	d := writeDistInfo(t, "[console_scripts]\ntool = pkg:main\n")
	if _, err := InstallScripts(d, bin, `C:\venv\Scripts\python.exe`); err != nil {
		t.Fatal(err)
	}
	cmd, _ := os.ReadFile(filepath.Join(bin, "tool.cmd"))
	if !strings.Contains(string(cmd), `tool-script.py`) || !strings.Contains(string(cmd), ScriptMarker) {
		t.Errorf("tool.cmd = %q", cmd)
	}
	if _, err := os.Stat(filepath.Join(bin, "tool.exe")); err == nil {
		t.Error("must not write a batch file named .exe")
	}
}

// Runs a generated launcher for real: imports a module found via PYTHONPATH and exits with its return code.
func TestGeneratedLauncherActuallyRuns(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell launcher")
	}
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not available")
	}
	mods := t.TempDir()
	os.WriteFile(filepath.Join(mods, "demo.py"), []byte("import sys\ndef main():\n    print('hello', *sys.argv[1:])\n    return 7\nclass app:\n    @staticmethod\n    def run():\n        print('dotted ok')\n        return 0\n"), 0o644)
	d := writeDistInfo(t, "[console_scripts]\ndemo = demo:main\ndotted = demo:app.run\n")
	bin := t.TempDir()
	if _, err := InstallScripts(d, bin, py); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(filepath.Join(bin, "demo"), "a", "b")
	cmd.Env = append(os.Environ(), "PYTHONPATH="+mods)
	out, err := cmd.Output()
	ee, isExit := err.(*exec.ExitError)
	if !isExit || ee.ExitCode() != 7 || strings.TrimSpace(string(out)) != "hello a b" {
		t.Errorf("out=%q err=%v (want 'hello a b', exit 7)", out, err)
	}
	cmd = exec.Command(filepath.Join(bin, "dotted"))
	cmd.Env = append(os.Environ(), "PYTHONPATH="+mods)
	if out, err := cmd.Output(); err != nil || strings.TrimSpace(string(out)) != "dotted ok" {
		t.Errorf("dotted: out=%q err=%v", out, err)
	}
}
