// Package setup implements the `fpm setup` wizard: Express and Advanced
// installation flows, and persisting the choices (directories, features,
// network and mode) to the user config.
package setup

import (
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/Kartikey2011yadav/fpm/internal/config"
	"github.com/Kartikey2011yadav/fpm/internal/features"
)

const (
	ModeExpress  = "express"
	ModeAdvanced = "advanced"
)

// Options are the command-line inputs of `fpm setup`.
type Options struct {
	Mode          string // "", ModeExpress or ModeAdvanced
	Yes           bool   // never prompt
	FromInstaller bool
	NoModifyPath  bool

	// Explicit overrides (empty = not given).
	BinDir, CacheDir, DataDir, ConfigDir, ToolBinDir, PythonDir string
	Features, NoFeatures                                        string // comma separated ids
	CABundle                                                    string
	MultiUser                                                   bool

	Version string // installed fpm version, for the receipt
}

// Plan is the full set of decisions the wizard produces.
type Plan struct {
	BinDir     string   `json:"bin_dir"`
	CacheDir   string   `json:"cache_dir"`
	DataDir    string   `json:"data_dir"`
	ConfigDir  string   `json:"config_dir"`
	ToolBinDir string   `json:"tool_bin_dir"`
	PythonDir  string   `json:"python_dir"`
	MultiUser  bool     `json:"multi_user"`
	CABundle   string   `json:"ca_bundle,omitempty"`
	Features   []string `json:"features"`
}

// Receipt is written to <config dir>/install-receipt.json.
type Receipt struct {
	Plan
	Version     string    `json:"version"`
	InstalledAt time.Time `json:"installed_at"`
	Platform    string    `json:"platform"`
}

// DefaultPlan returns the Express plan: current effective directories (so
// re-running setup shows what is configured today) and the recommended features.
func DefaultPlan(binDir string) Plan {
	if binDir == "" {
		if exe, err := os.Executable(); err == nil {
			binDir = filepath.Dir(exe)
		}
	}
	feats := features.Defaults()
	if cur := config.ConfiguredFeatures(); cur != nil {
		feats = features.FromIDs(cur).IDs()
	}
	return Plan{
		BinDir:     binDir,
		CacheDir:   config.CacheDir(),
		DataDir:    config.DataDir(),
		ConfigDir:  config.ConfigDir(),
		ToolBinDir: config.BinDir(),
		PythonDir:  config.PythonInstallDir(),
		MultiUser:  config.IsMultiUserMode(),
		CABundle:   config.CABundle(),
		Features:   feats,
	}
}

// Run executes the wizard (or applies flags non-interactively) and returns the
// plan that was applied.
func Run(opts Options, in io.Reader, out io.Writer) (*Plan, error) {
	plan := DefaultPlan(opts.BinDir)
	given, err := applyOverrides(&plan, opts)
	if err != nil {
		return nil, err
	}

	p := NewPrompter(in, out)
	mode := opts.Mode
	if opts.Yes && mode == "" {
		mode = ModeExpress
	}

	fmt.Fprintln(out, "\nfpm setup")
	if mode == "" {
		idx := p.Select("Installation type", []Option{
			{"Express", "recommended settings, nothing to decide (recommended)"},
			{"Advanced", "choose directories, features and options"},
		}, 0)
		mode = ModeExpress
		if idx == 1 {
			mode = ModeAdvanced
		}
	}

	if mode == ModeAdvanced && !opts.Yes {
		if err := advanced(p, out, &plan, given); err != nil {
			return nil, err
		}
	}

	if err := normalizePlan(&plan); err != nil {
		return nil, err
	}
	printPlan(out, plan)

	if !opts.Yes {
		if !p.Confirm("Apply these settings?", true) {
			if p.EOF() {
				return nil, ErrInputClosed
			}
			return nil, errors.New("setup cancelled; nothing was changed")
		}
		if p.EOF() {
			return nil, ErrInputClosed
		}
	}

	if err := Apply(plan, opts); err != nil {
		return nil, err
	}
	report(out, plan, opts)
	return &plan, nil
}

// applyOverrides copies explicit flags into plan and returns which fields were given.
func applyOverrides(plan *Plan, o Options) (map[string]bool, error) {
	given := map[string]bool{}
	set := func(key string, dst *string, v string) {
		if v != "" {
			*dst = expand(v)
			given[key] = true
		}
	}
	set("cache", &plan.CacheDir, o.CacheDir)
	set("data", &plan.DataDir, o.DataDir)
	set("config", &plan.ConfigDir, o.ConfigDir)
	set("toolbin", &plan.ToolBinDir, o.ToolBinDir)
	set("python", &plan.PythonDir, o.PythonDir)
	set("bin", &plan.BinDir, o.BinDir)
	if o.PythonDir == "" && given["data"] {
		plan.PythonDir = filepath.Join(plan.DataDir, "python")
	}
	if o.CABundle != "" {
		plan.CABundle = expand(o.CABundle)
		given["certs"] = true
	}
	if o.MultiUser {
		plan.MultiUser = true
		given["mode"] = true
	}
	if o.Features != "" || o.NoFeatures != "" {
		ids := plan.Features
		if o.Features != "" {
			ids = splitCSV(o.Features)
		}
		set := map[string]bool{}
		for _, id := range ids {
			set[id] = true
		}
		for _, id := range splitCSV(o.NoFeatures) {
			delete(set, id)
		}
		var list []string
		for id := range set {
			list = append(list, id)
		}
		norm, err := features.Normalize(list)
		if err != nil {
			return nil, err
		}
		plan.Features = norm
		given["features"] = true
	}
	return given, nil
}

func advanced(p *Prompter, out io.Writer, plan *Plan, given map[string]bool) error {
	fmt.Fprintln(out, "\nAdvanced setup - press Enter to keep the value in [brackets].")
	ask := func(key, question string, dst *string) {
		if !given[key] {
			*dst = expand(p.Input(question, *dst))
		}
	}
	ask("bin", "Binary directory (where the fpm executable lives)", &plan.BinDir)
	ask("cache", "Cache directory (downloaded wheels, content-addressable store)", &plan.CacheDir)
	oldData := plan.DataDir
	ask("data", "Data directory (managed Pythons, tools, journal)", &plan.DataDir)
	if !given["python"] && plan.PythonDir == filepath.Join(oldData, "python") {
		plan.PythonDir = filepath.Join(plan.DataDir, "python")
	}
	ask("python", "Python installs directory", &plan.PythonDir)
	ask("config", "Config directory (config.toml, install receipt)", &plan.ConfigDir)
	ask("toolbin", "Tool executables directory (should be on PATH)", &plan.ToolBinDir)

	if !given["mode"] {
		plan.MultiUser = p.Confirm("Multi-user system with a shared package cache?", plan.MultiUser)
	}
	if !given["certs"] {
		fmt.Fprintln(out, "\nThe operating system certificate store is trusted automatically. Only set a bundle if your")
		fmt.Fprintln(out, "network uses a TLS-inspecting proxy whose CA is not installed system-wide.")
		plan.CABundle = expand(p.Input("Extra CA certificate bundle, PEM file (blank = none)", plan.CABundle))
	}
	if !given["features"] {
		items := make([]Item, len(features.Catalogue))
		on := features.FromIDs(plan.Features)
		for i, f := range features.Catalogue {
			items[i] = Item{Label: f.Name, Hint: f.Description, On: on[f.ID], Locked: f.Locked}
		}
		state := p.MultiSelect("Features to include (unselected features are not available in fpm)", items)
		var ids []string
		for i, f := range features.Catalogue {
			if state[i] {
				ids = append(ids, f.ID)
			}
		}
		norm, err := features.Normalize(ids)
		if err != nil {
			return err
		}
		plan.Features = norm
	}
	if p.EOF() {
		return ErrInputClosed
	}
	return nil
}

func normalizePlan(plan *Plan) error {
	for name, v := range map[string]*string{
		"binary": &plan.BinDir, "cache": &plan.CacheDir, "data": &plan.DataDir,
		"config": &plan.ConfigDir, "tool bin": &plan.ToolBinDir, "python": &plan.PythonDir,
	} {
		if strings.TrimSpace(*v) == "" {
			return fmt.Errorf("%s directory must not be empty", name)
		}
		abs, err := filepath.Abs(expand(*v))
		if err != nil {
			return fmt.Errorf("%s directory %q: %w", name, *v, err)
		}
		*v = abs
	}
	if plan.CABundle != "" {
		abs, err := filepath.Abs(expand(plan.CABundle))
		if err != nil {
			return fmt.Errorf("CA bundle %q: %w", plan.CABundle, err)
		}
		pem, err := os.ReadFile(abs)
		if err != nil {
			return fmt.Errorf("CA bundle: %w", err)
		}
		if !x509.NewCertPool().AppendCertsFromPEM(pem) {
			return fmt.Errorf("CA bundle %s contains no valid PEM certificates", abs)
		}
		plan.CABundle = abs
	}
	norm, err := features.Normalize(plan.Features)
	if err != nil {
		return err
	}
	plan.Features = norm
	return nil
}

// Apply creates directories and persists the plan to the user config and receipt.
func Apply(plan Plan, opts Options) error {
	for _, d := range []string{plan.CacheDir, plan.DataDir, plan.PythonDir, plan.ToolBinDir, plan.ConfigDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return fmt.Errorf("cannot create %s: %w (choose another directory or fix permissions)", d, err)
		}
	}
	// The pointer must be in place before writing config so ConfigDir() resolves to the new location.
	if os.Getenv("FPM_CONFIG_DIR") == "" {
		if err := config.SetConfigDirPointer(plan.ConfigDir); err != nil {
			return fmt.Errorf("cannot record config directory: %w", err)
		}
	}

	defaults := map[string]string{
		"cache": config.DefaultCacheDir(), "data": config.DefaultDataDir(), "tool-bin": config.DefaultBinDir(),
	}
	err := config.UpdateUserConfig(func(m map[string]any) {
		paths, _ := m["paths"].(map[string]any)
		if paths == nil {
			paths = map[string]any{}
		}
		setOrClear := func(key, val, def string) {
			if filepath.Clean(val) == filepath.Clean(def) {
				delete(paths, key)
			} else {
				paths[key] = val
			}
		}
		setOrClear("cache", plan.CacheDir, defaults["cache"])
		setOrClear("data", plan.DataDir, defaults["data"])
		setOrClear("tool-bin", plan.ToolBinDir, defaults["tool-bin"])
		setOrClear("python", plan.PythonDir, filepath.Join(plan.DataDir, "python"))
		if len(paths) == 0 {
			delete(m, "paths")
		} else {
			m["paths"] = paths
		}

		if equalSets(plan.Features, features.Defaults()) {
			delete(m, "features")
		} else {
			m["features"] = map[string]any{"enabled": plan.Features}
		}

		net, _ := m["network"].(map[string]any)
		if plan.CABundle != "" {
			if net == nil {
				net = map[string]any{}
			}
			net["ca-bundle"] = plan.CABundle
			m["network"] = net
		} else if net != nil {
			delete(net, "ca-bundle")
			if len(net) == 0 {
				delete(m, "network")
			}
		}
		tool, _ := m["tool"].(map[string]any)
		if plan.MultiUser {
			if tool == nil {
				tool = map[string]any{}
			}
			tool["mode"] = "multi-user"
			m["tool"] = tool
		} else if tool != nil && tool["mode"] == "multi-user" {
			delete(tool, "mode")
		}
	})
	if err != nil {
		return fmt.Errorf("cannot write %s: %w", config.UserConfigPath(), err)
	}

	rec := Receipt{Plan: plan, Version: opts.Version, InstalledAt: time.Now().UTC(), Platform: runtime.GOOS + "-" + runtime.GOARCH}
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(plan.ConfigDir, "install-receipt.json"), append(data, '\n'), 0o644)
}

func printPlan(out io.Writer, plan Plan) {
	fmt.Fprintln(out, "\nSettings:")
	fmt.Fprintf(out, "  Binary:       %s\n", plan.BinDir)
	fmt.Fprintf(out, "  Cache:        %s\n", plan.CacheDir)
	fmt.Fprintf(out, "  Data:         %s\n", plan.DataDir)
	fmt.Fprintf(out, "  Python:       %s\n", plan.PythonDir)
	fmt.Fprintf(out, "  Config:       %s\n", plan.ConfigDir)
	fmt.Fprintf(out, "  Tool bin:     %s\n", plan.ToolBinDir)
	mode := "single-user"
	if plan.MultiUser {
		mode = "multi-user (shared cache)"
	}
	fmt.Fprintf(out, "  Mode:         %s\n", mode)
	ca := plan.CABundle
	if ca == "" {
		ca = "none (system store only)"
	}
	fmt.Fprintf(out, "  CA bundle:    %s\n", ca)
	fmt.Fprintf(out, "  Features:     %s\n", strings.Join(plan.Features, ", "))
	var off []string
	on := features.FromIDs(plan.Features)
	for _, f := range features.Catalogue {
		if !on[f.ID] {
			off = append(off, f.ID)
		}
	}
	if len(off) > 0 {
		fmt.Fprintf(out, "  Disabled:     %s  (enable later: fpm features enable <id>)\n", strings.Join(off, ", "))
	}
	fmt.Fprintln(out)
}

func report(out io.Writer, plan Plan, opts Options) {
	fmt.Fprintf(out, "Saved to %s\n", config.UserConfigPath())
	if plan.MultiUser {
		fmt.Fprintf(out, "\nMulti-user mode needs a shared cache directory (%s). As root:\n", config.SharedCacheDir())
		fmt.Fprintln(out, "  fpm repair --fix-permissions")
	}
	if !opts.FromInstaller && !opts.NoModifyPath && !onPath(plan.BinDir) {
		fmt.Fprintf(out, "\nNote: %s is not on your PATH. Add it to your shell profile.\n", plan.BinDir)
	}
	fmt.Fprintln(out, "\nAll set. Try: fpm init myproject")
}

func onPath(dir string) bool {
	for _, p := range filepath.SplitList(os.Getenv("PATH")) {
		if filepath.Clean(p) == filepath.Clean(dir) {
			return true
		}
	}
	return false
}

func expand(p string) string {
	p = strings.TrimSpace(p)
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, p[1:])
		}
	}
	return os.ExpandEnv(p)
}

func splitCSV(s string) []string {
	var out []string
	for _, f := range strings.Split(s, ",") {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	return out
}

func equalSets(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	m := map[string]bool{}
	for _, x := range a {
		m[x] = true
	}
	for _, x := range b {
		if !m[x] {
			return false
		}
	}
	return true
}
