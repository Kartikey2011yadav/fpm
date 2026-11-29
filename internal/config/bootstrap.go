package config

import (
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/BurntSushi/toml"
)

// PathsConfig holds user-chosen directories ([paths] in config.toml). Empty
// means "use the platform default".
type PathsConfig struct {
	Cache   string `toml:"cache"`
	Data    string `toml:"data"`
	Tools   string `toml:"tools"`
	Python  string `toml:"python"`
	ToolBin string `toml:"tool-bin"`
}

// FeaturesConfig selects optional fpm features ([features] in config.toml).
// A nil Enabled list means "recommended defaults".
type FeaturesConfig struct {
	Enabled []string `toml:"enabled"`
}

// bootstrapConfig is the subset of config needed to resolve directories before
// the full config is loaded.
type bootstrapConfig struct {
	Paths    PathsConfig    `toml:"paths"`
	Cache    CacheConfig    `toml:"cache"`
	Tool     ToolConfig     `toml:"tool"`
	Features FeaturesConfig `toml:"features"`
	Network  NetworkConfig  `toml:"network"`
}

type bootstrapKey struct {
	sysPath, userPath string
	sysMod, userMod   time.Time
	sysSize, userSize int64
}

var (
	bootMu    sync.Mutex
	bootKey   bootstrapKey
	bootValue bootstrapConfig
	bootValid bool
)

// stamp identifies a file version. mtime alone is not enough: filesystems with
// coarse timestamps give two writes in quick succession the same mtime.
func stamp(p string) (time.Time, int64) {
	if st, err := os.Stat(p); err == nil {
		return st.ModTime(), st.Size()
	}
	return time.Time{}, -1
}

func invalidateBootstrap() {
	bootMu.Lock()
	bootValid = false
	bootMu.Unlock()
}

// loadBootstrap reads [paths], [cache], [tool] and [features] from the system
// then user config. Cached until a config file's path or mtime changes.
func loadBootstrap() bootstrapConfig {
	sys := filepath.Join(SystemConfigDir(), "config.toml")
	usr := filepath.Join(ConfigDir(), "config.toml")
	sm, ss := stamp(sys)
	um, us := stamp(usr)
	key := bootstrapKey{sys, usr, sm, um, ss, us}

	bootMu.Lock()
	defer bootMu.Unlock()
	if bootValid && bootKey == key {
		return bootValue
	}
	var b bootstrapConfig
	for _, p := range []string{sys, usr} { // user overrides system
		if data, err := os.ReadFile(p); err == nil {
			_ = toml.Unmarshal(data, &b)
		}
	}
	bootKey, bootValue, bootValid = key, b, true
	return b
}

// UserConfigPath is the user-level config file.
func UserConfigPath() string { return filepath.Join(ConfigDir(), "config.toml") }

// UpdateUserConfig reads the user config as a generic map, lets fn modify it
// and writes it back. Comments in the file are not preserved.
func UpdateUserConfig(fn func(m map[string]any)) error {
	p := UserConfigPath()
	m := map[string]any{}
	if data, err := os.ReadFile(p); err == nil {
		if err := toml.Unmarshal(data, &m); err != nil {
			return err
		}
	}
	fn(m)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".config-*.toml")
	if err != nil {
		return err
	}
	if err := toml.NewEncoder(tmp).Encode(m); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	err = os.Rename(tmp.Name(), p)
	invalidateBootstrap()
	return err
}

// CABundle returns the extra CA bundle path: FPM_CA_BUNDLE > [network] ca-bundle.
func CABundle() string {
	if v := os.Getenv("FPM_CA_BUNDLE"); v != "" {
		return v
	}
	return loadBootstrap().Network.CABundle
}

// ConfiguredFeatures returns the user's enabled-feature list, or nil if unset.
func ConfiguredFeatures() []string { return loadBootstrap().Features.Enabled }
