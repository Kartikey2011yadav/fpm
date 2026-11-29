package config

import (
	"os"
	"path/filepath"
	"runtime"
)

// Resolution order for every directory: environment variable > user/system
// config ([paths]) > platform default. The config directory itself cannot be
// stored in config.toml, so it uses env > "config-dir" pointer file > default.

func DefaultCacheDir() string {
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(homeDir(), "Library", "Caches", "fpm")
	case "windows":
		if v := os.Getenv("LOCALAPPDATA"); v != "" {
			return filepath.Join(v, "fpm", "cache")
		}
		return filepath.Join(homeDir(), "AppData", "Local", "fpm", "cache")
	default:
		if v := os.Getenv("XDG_CACHE_HOME"); v != "" {
			return filepath.Join(v, "fpm")
		}
		return filepath.Join(homeDir(), ".cache", "fpm")
	}
}

func CacheDir() string {
	if v := os.Getenv("FPM_CACHE_DIR"); v != "" {
		return v
	}
	if IsMultiUserMode() {
		return SharedCacheDir()
	}
	b := loadBootstrap()
	if b.Paths.Cache != "" {
		return b.Paths.Cache
	}
	if b.Cache.Dir != "" {
		return b.Cache.Dir
	}
	return DefaultCacheDir()
}

func SharedCacheDir() string {
	if v := os.Getenv("FPM_SHARED_CACHE_DIR"); v != "" {
		return v
	}
	switch runtime.GOOS {
	case "darwin":
		return "/Library/Caches/fpm"
	case "windows":
		if v := os.Getenv("PROGRAMDATA"); v != "" {
			return filepath.Join(v, "fpm", "cache")
		}
		return `C:\ProgramData\fpm\cache`
	default:
		return "/var/cache/fpm"
	}
}

func IsMultiUserMode() bool {
	if v := os.Getenv("FPM_MODE"); v != "" {
		return v == "multi-user"
	}
	if loadBootstrap().Tool.Mode == "multi-user" {
		return true
	}
	modeFile := filepath.Join(SystemConfigDir(), "mode")
	if data, err := os.ReadFile(modeFile); err == nil {
		return string(data) == "multi-user"
	}
	return false
}

func DefaultDataDir() string {
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(homeDir(), "Library", "Application Support", "fpm")
	case "windows":
		if v := os.Getenv("LOCALAPPDATA"); v != "" {
			return filepath.Join(v, "fpm", "data")
		}
		return filepath.Join(homeDir(), "AppData", "Local", "fpm", "data")
	default:
		if v := os.Getenv("XDG_DATA_HOME"); v != "" {
			return filepath.Join(v, "fpm")
		}
		return filepath.Join(homeDir(), ".local", "share", "fpm")
	}
}

func DataDir() string {
	if v := os.Getenv("FPM_DATA_DIR"); v != "" {
		return v
	}
	if v := loadBootstrap().Paths.Data; v != "" {
		return v
	}
	return DefaultDataDir()
}

// DefaultConfigDir is the platform default, ignoring env and the pointer file.
func DefaultConfigDir() string {
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(homeDir(), "Library", "Application Support", "fpm")
	case "windows":
		if v := os.Getenv("APPDATA"); v != "" {
			return filepath.Join(v, "fpm")
		}
		return filepath.Join(homeDir(), "AppData", "Roaming", "fpm")
	default:
		if v := os.Getenv("XDG_CONFIG_HOME"); v != "" {
			return filepath.Join(v, "fpm")
		}
		return filepath.Join(homeDir(), ".config", "fpm")
	}
}

const configDirPointer = "config-dir"

func ConfigDir() string {
	if v := os.Getenv("FPM_CONFIG_DIR"); v != "" {
		return v
	}
	if data, err := os.ReadFile(filepath.Join(DefaultConfigDir(), configDirPointer)); err == nil {
		if p := trimLine(string(data)); p != "" {
			return p
		}
	}
	return DefaultConfigDir()
}

// SetConfigDirPointer records a custom config directory at the default
// location. Passing the default (or "") removes the pointer.
func SetConfigDirPointer(dir string) error {
	def := DefaultConfigDir()
	ptr := filepath.Join(def, configDirPointer)
	if dir == "" || filepath.Clean(dir) == filepath.Clean(def) {
		if err := os.Remove(ptr); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(def, 0o755); err != nil {
		return err
	}
	return os.WriteFile(ptr, []byte(dir+"\n"), 0o644)
}

func SystemConfigDir() string {
	switch runtime.GOOS {
	case "darwin":
		return "/Library/Application Support/fpm"
	case "windows":
		if v := os.Getenv("PROGRAMDATA"); v != "" {
			return filepath.Join(v, "fpm")
		}
		return `C:\ProgramData\fpm`
	default:
		// Check XDG_CONFIG_DIRS first (like uv), fallback to /etc/fpm
		if v := os.Getenv("XDG_CONFIG_DIRS"); v != "" {
			for _, dir := range filepath.SplitList(v) {
				candidate := filepath.Join(dir, "fpm")
				if _, err := os.Stat(filepath.Join(candidate, "config.toml")); err == nil {
					return candidate
				}
			}
		}
		return "/etc/fpm"
	}
}

func PythonInstallDir() string {
	if v := os.Getenv("FPM_PYTHON_INSTALL_DIR"); v != "" {
		return v
	}
	if v := loadBootstrap().Paths.Python; v != "" {
		return v
	}
	return filepath.Join(DataDir(), "python")
}

func ToolsDir() string {
	if v := os.Getenv("FPM_TOOL_DIR"); v != "" {
		return v
	}
	if v := loadBootstrap().Paths.Tools; v != "" {
		return v
	}
	return filepath.Join(DataDir(), "tools")
}

func DefaultBinDir() string {
	switch runtime.GOOS {
	case "windows":
		return filepath.Join(DataDir(), "bin")
	default:
		return filepath.Join(homeDir(), ".local", "bin")
	}
}

func BinDir() string {
	if v := os.Getenv("FPM_TOOL_BIN_DIR"); v != "" {
		return v
	}
	if v := loadBootstrap().Paths.ToolBin; v != "" {
		return v
	}
	return DefaultBinDir()
}

func CredentialsDir() string {
	if v := os.Getenv("FPM_CREDENTIALS_DIR"); v != "" {
		return v
	}
	return filepath.Join(DataDir(), "credentials")
}

func homeDir() string {
	h, err := os.UserHomeDir()
	if err != nil {
		return "."
	}
	return h
}

func trimLine(s string) string {
	for len(s) > 0 && (s[len(s)-1] == '\n' || s[len(s)-1] == '\r' || s[len(s)-1] == ' ') {
		s = s[:len(s)-1]
	}
	return s
}
