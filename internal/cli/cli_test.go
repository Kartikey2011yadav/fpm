package cli

import (
	"bytes"
	"runtime"
	"strings"
	"testing"

	"github.com/Kartikey2011yadav/fpm/internal/features"
	"github.com/spf13/cobra"
)

func init() {
	rootCmd.Version = Version
	rootCmd.SetVersionTemplate("fpm {{.Version}}\n")
	rootCmd.Flags().BoolP("version", "v", false, "Print version information")
}

func TestHelpContainsAllCommands(t *testing.T) {
	var buf bytes.Buffer
	rootCmd.SetOut(&buf)
	rootCmd.SetErr(&buf)
	rootCmd.SetArgs([]string{"--help"})
	rootCmd.Execute()
	rootCmd.SetArgs(nil)
	rootCmd.SetOut(nil)
	rootCmd.SetErr(nil)

	output := buf.String()
	commands := []string{"install", "remove", "list", "sync", "lock", "run", "init", "venv",
		"python", "tool", "cache", "snapshot", "tree", "build", "publish", "audit", "pip"}
	for _, cmd := range commands {
		if !strings.Contains(output, cmd) {
			t.Errorf("help output missing command %q", cmd)
		}
	}
}

func TestCommandsExistAndDontPanic(t *testing.T) {
	subcommands := rootCmd.Commands()
	expected := map[string]bool{
		"install": false, "remove": false, "list": false, "sync": false, "lock": false,
		"run": false, "init": false, "venv": false, "python": false,
		"tool": false, "cache": false, "snapshot": false, "tree": false,
		"build": false, "publish": false, "audit": false, "pip": false,
		"self": false, "version": false,
	}

	for _, cmd := range subcommands {
		expected[cmd.Name()] = true
	}

	for name, found := range expected {
		if !found {
			t.Errorf("command %q not registered", name)
		}
	}
}

func TestVersionFlagRegistered(t *testing.T) {
	f := rootCmd.Flags().Lookup("version")
	if f == nil {
		t.Fatal("--version flag not registered")
	}
	if f.Shorthand != "v" {
		t.Errorf("expected shorthand 'v', got %q", f.Shorthand)
	}
}

func TestVersionTemplate(t *testing.T) {
	if rootCmd.Version == "" {
		t.Error("rootCmd.Version not set")
	}
	if rootCmd.Version != Version {
		t.Errorf("rootCmd.Version = %q, want %q", rootCmd.Version, Version)
	}
}

func TestUninstallAlias(t *testing.T) {
	for _, cmd := range rootCmd.Commands() {
		if cmd.Name() == "remove" {
			for _, alias := range cmd.Aliases {
				if alias == "uninstall" {
					return
				}
			}
			t.Error("'remove' command missing 'uninstall' alias")
			return
		}
	}
	t.Error("'remove' command not found")
}

func TestListCommandHasFlags(t *testing.T) {
	for _, cmd := range rootCmd.Commands() {
		if cmd.Name() == "list" {
			flags := []string{"all", "manager"}
			for _, f := range flags {
				if cmd.Flags().Lookup(f) == nil {
					t.Errorf("list command missing flag %q", f)
				}
			}
			return
		}
	}
	t.Error("'list' command not found")
}

func TestHelpShowsCommandGroups(t *testing.T) {
	var buf bytes.Buffer
	rootCmd.SetOut(&buf)
	rootCmd.SetErr(&buf)
	rootCmd.SetArgs([]string{"--help"})
	rootCmd.Execute()
	rootCmd.SetArgs(nil)
	rootCmd.SetOut(nil)
	rootCmd.SetErr(nil)

	output := buf.String()
	groups := []string{"Package Management:", "Project Management:", "Environment:", "Advanced:"}
	for _, g := range groups {
		if !strings.Contains(output, g) {
			t.Errorf("help output missing group %q", g)
		}
	}
}

func TestCommandExamples(t *testing.T) {
	commandsWithExamples := []string{"install", "remove", "list", "run", "init", "build", "publish", "sync", "lock", "tree", "venv"}
	subcommands := rootCmd.Commands()

	for _, name := range commandsWithExamples {
		found := false
		for _, cmd := range subcommands {
			if cmd.Name() == name {
				found = true
				if cmd.Example == "" {
					t.Errorf("command %q has no example text", name)
				}
				break
			}
		}
		if !found {
			t.Errorf("command %q not found", name)
		}
	}
}

func TestVersionSubcommand(t *testing.T) {
	var buf bytes.Buffer
	rootCmd.SetOut(&buf)
	rootCmd.SetErr(&buf)
	rootCmd.SetArgs([]string{"version"})
	rootCmd.Execute()
	rootCmd.SetArgs(nil)
	rootCmd.SetOut(nil)
	rootCmd.SetErr(nil)

	output := buf.String()
	if !strings.Contains(output, "fpm") {
		t.Errorf("version subcommand should output 'fpm', got %q", output)
	}
}

func TestVersionWritesToStdout(t *testing.T) {
	var out, errOut bytes.Buffer
	versionCmd.SetOut(&out)
	versionCmd.SetErr(&errOut)
	defer versionCmd.SetOut(nil)
	defer versionCmd.SetErr(nil)
	versionCmd.Run(versionCmd, nil)
	if got, want := out.String(), "fpm "+Version+"\n"; got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
	if errOut.Len() != 0 {
		t.Errorf("stderr should be empty, got %q", errOut.String())
	}
}

func TestGateCommands(t *testing.T) {
	newRoot := func() *cobra.Command {
		root := &cobra.Command{Use: "fpm", SilenceUsage: true, SilenceErrors: true}
		for _, n := range []string{"install", "snapshot", "tag", "tool", "audit"} {
			c := &cobra.Command{Use: n, RunE: func(cmd *cobra.Command, args []string) error { return nil }}
			c.AddCommand(&cobra.Command{Use: "sub", Run: func(*cobra.Command, []string) {}})
			root.AddCommand(c)
		}
		return root
	}
	tests := []struct {
		name       string
		enabled    []string
		hidden     []string
		visible    []string
		runDenied  string // command that must fail with a hint
		runAllowed string
	}{
		{"all on", features.Defaults(), nil, []string{"install", "snapshot", "tag", "tool", "audit"}, "", "snapshot"},
		{"vcs off", []string{"tools", "audit"}, []string{"snapshot", "tag"}, []string{"install", "tool", "audit"}, "snapshot", "tool"},
		{"only core", nil, []string{"snapshot", "tag", "tool", "audit"}, []string{"install"}, "audit", "install"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := newRoot()
			gateCommands(root, features.FromIDs(tt.enabled))
			for _, n := range tt.hidden {
				if c := findTopLevel(root, n); !c.Hidden {
					t.Errorf("%s should be hidden", n)
				}
			}
			for _, n := range tt.visible {
				if c := findTopLevel(root, n); c.Hidden {
					t.Errorf("%s should be visible", n)
				}
			}
			if tt.runDenied != "" {
				root.SetArgs([]string{tt.runDenied, "--whatever", "x"})
				err := root.Execute()
				if err == nil || !strings.Contains(err.Error(), "fpm features enable") {
					t.Errorf("denied command error = %v", err)
				}
			}
			root.SetArgs([]string{tt.runAllowed})
			if err := root.Execute(); err != nil {
				t.Errorf("allowed command failed: %v", err)
			}
		})
	}
}

func TestFeaturesCommandsRegistered(t *testing.T) {
	for _, n := range []string{"features"} {
		if findTopLevel(rootCmd, n) == nil {
			t.Errorf("%s missing", n)
		}
	}
	for _, f := range features.Catalogue {
		for _, c := range f.Commands {
			if findTopLevel(rootCmd, c) == nil {
				t.Errorf("catalogue lists %q (feature %s) but no such top-level command exists", c, f.ID)
			}
		}
	}
}

func runtimeIsWindows() bool { return runtime.GOOS == "windows" }
