package installer

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// ScriptMarker is written into every launcher fpm generates so uninstall only
// ever removes files it created.
const ScriptMarker = "fpm-console-script"

// InstallScripts creates launchers for the [console_scripts] of a dist-info
// directory in binDir, running them with pythonPath. It returns the launcher
// names created. A missing entry_points.txt is not an error.
func InstallScripts(distInfoDir, binDir, pythonPath string) ([]string, error) {
	scripts, err := parseEntryPoints(filepath.Join(distInfoDir, "entry_points.txt"))
	if err != nil || len(scripts) == 0 {
		return nil, nil
	}
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return nil, err
	}

	var created []string
	var firstErr error
	for _, s := range scripts {
		if err := writeLauncher(binDir, s, pythonPath); err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("script %s: %w", s.Name, err)
			}
			continue
		}
		created = append(created, s.Name)
	}
	return created, firstErr
}

// RemoveScripts deletes launchers previously generated for a dist-info
// directory. Files without the fpm marker (e.g. written by pip) are left alone.
func RemoveScripts(distInfoDir, binDir string) int {
	scripts, err := parseEntryPoints(filepath.Join(distInfoDir, "entry_points.txt"))
	if err != nil {
		return 0
	}
	removed := 0
	for _, s := range scripts {
		for _, p := range launcherFiles(binDir, s.Name) {
			data, err := os.ReadFile(p)
			if err != nil || !strings.Contains(string(data), ScriptMarker) {
				continue
			}
			if os.Remove(p) == nil {
				removed++
			}
		}
	}
	return removed
}

func launcherFiles(binDir, name string) []string {
	if runtime.GOOS == "windows" {
		return []string{filepath.Join(binDir, name+".cmd"), filepath.Join(binDir, name+"-script.py")}
	}
	return []string{filepath.Join(binDir, name)}
}

func writeLauncher(binDir string, s ConsoleScript, pythonPath string) error {
	if runtime.GOOS == "windows" {
		py := filepath.Join(binDir, s.Name+"-script.py")
		if err := os.WriteFile(py, []byte(pythonBody(s)), 0o644); err != nil {
			return err
		}
		cmd := fmt.Sprintf("@echo off\r\nREM %s\r\n\"%s\" \"%%~dp0%s-script.py\" %%*\r\n", ScriptMarker, pythonPath, s.Name)
		return os.WriteFile(filepath.Join(binDir, s.Name+".cmd"), []byte(cmd), 0o755)
	}
	dst := filepath.Join(binDir, s.Name)
	_ = os.Remove(dst) // never write through a link into the cache
	return os.WriteFile(dst, []byte(generateUnixScript(s, pythonPath)), 0o755)
}

// pythonBody is the Python program that runs the entry point.
func pythonBody(s ConsoleScript) string {
	if s.Func == "" {
		return fmt.Sprintf("# %s\nimport runpy\nrunpy.run_module(%q, run_name=\"__main__\", alter_sys=True)\n", ScriptMarker, s.Module)
	}
	first := strings.SplitN(s.Func, ".", 2)[0]
	return fmt.Sprintf("# %s\nimport sys\nfrom %s import %s\nsys.exit(%s())\n", ScriptMarker, s.Module, first, s.Func)
}

func generateUnixScript(s ConsoleScript, pythonPath string) string {
	return fmt.Sprintf("#!/bin/sh\n'''exec' \"%s\" \"$0\" \"$@\"\n' '''\n%s", pythonPath, pythonBody(s))
}

func parseEntryPoints(path string) ([]ConsoleScript, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var scripts []ConsoleScript
	inConsoleScripts := false

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "[console_scripts]" {
			inConsoleScripts = true
			continue
		}
		if strings.HasPrefix(line, "[") {
			inConsoleScripts = false
			continue
		}
		if !inConsoleScripts || line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, target, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		name = strings.TrimSpace(name)
		target = strings.TrimSpace(target)
		if i := strings.Index(target, "["); i >= 0 { // "mod:func [extra]"
			target = strings.TrimSpace(target[:i])
		}
		module, fn, _ := strings.Cut(target, ":")
		if name == "" || strings.ContainsAny(name, `/\`) || module == "" {
			continue // never let an entry point name escape binDir
		}
		scripts = append(scripts, ConsoleScript{Name: name, Module: strings.TrimSpace(module), Func: strings.TrimSpace(fn)})
	}
	return scripts, sc.Err()
}
