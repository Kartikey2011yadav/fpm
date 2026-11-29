package resolver

import (
	"runtime"
	"strings"

	"github.com/Kartikey2011yadav/fpm/internal/pep508"
)

func runtimeGOOS() string   { return runtime.GOOS }
func runtimeGOARCH() string { return runtime.GOARCH }

// markerEnvFor builds a PEP 508 environment. pythonVersion may be "3.11",
// "3.11.4" or a wheel-tag style "311".
func markerEnvFor(pythonVersion, goos, goarch string) pep508.MarkerEnvironment {
	short, full := normalizePython(pythonVersion)
	env := pep508.MarkerEnvironment{
		PythonVersion:      short,
		PythonFullVersion:  full,
		ImplementationName: "cpython",
	}
	env.ImplementationVersion = full
	switch goos {
	case "windows":
		env.OSName, env.SysPlatform, env.PlatformSystem = "nt", "win32", "Windows"
	case "darwin":
		env.OSName, env.SysPlatform, env.PlatformSystem = "posix", "darwin", "Darwin"
	default:
		env.OSName, env.SysPlatform, env.PlatformSystem = "posix", "linux", "Linux"
	}
	switch goarch {
	case "amd64":
		env.PlatformMachine = "x86_64"
		if goos == "windows" {
			env.PlatformMachine = "AMD64"
		}
	case "arm64":
		env.PlatformMachine = "arm64"
		if goos == "linux" {
			env.PlatformMachine = "aarch64"
		}
	default:
		env.PlatformMachine = goarch
	}
	return env
}

func normalizePython(v string) (short, full string) {
	if v == "" {
		v = "3.11"
	}
	if !strings.Contains(v, ".") && len(v) >= 2 { // "311" -> "3.11"
		v = v[:1] + "." + v[1:]
	}
	parts := strings.Split(v, ".")
	short = parts[0]
	if len(parts) > 1 {
		short += "." + parts[1]
	}
	full = v
	if len(parts) < 3 {
		full = short + ".0"
	}
	return short, full
}
