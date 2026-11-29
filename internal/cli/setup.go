package cli

import (
	"fmt"
	"os"

	"github.com/Kartikey2011yadav/fpm/internal/setup"
	"github.com/spf13/cobra"
)

var setupOpts setup.Options
var setupExpress, setupAdvanced bool

var setupCmd = &cobra.Command{
	Use:     "setup",
	Short:   "Interactive setup: directories, features and options",
	GroupID: "advanced",
	Long: `Configure fpm. Express applies the recommended settings; Advanced lets you
choose the binary, cache, data, config and tool directories, multi-user mode,
system certificate trust, and which features to include.

Without a terminal (or with --yes) no questions are asked: recommended settings
plus any flags you pass are applied. Re-run at any time to change your choices.`,
	Example: `  fpm setup                       # choose Express or Advanced
  fpm setup --advanced
  fpm setup --yes --cache-dir /data/fpm-cache --no-features vcs,audit`,
	Args: cobra.NoArgs,
	RunE: runSetup,
}

func init() {
	f := setupCmd.Flags()
	f.BoolVarP(&setupOpts.Yes, "yes", "y", false, "Do not ask questions; use recommended settings plus flags")
	f.BoolVar(&setupExpress, "express", false, "Express setup (recommended settings)")
	f.BoolVar(&setupAdvanced, "advanced", false, "Advanced setup (choose everything)")
	f.BoolVar(&setupOpts.FromInstaller, "from-installer", false, "Invoked by install.sh/install.ps1")
	f.BoolVar(&setupOpts.NoModifyPath, "no-modify-path", false, "Do not suggest PATH changes")
	f.StringVar(&setupOpts.BinDir, "bin-dir", "", "Directory containing the fpm binary")
	f.StringVar(&setupOpts.CacheDir, "cache-dir", "", "Package cache directory")
	f.StringVar(&setupOpts.DataDir, "data-dir", "", "Data directory (Pythons, tools, journal)")
	f.StringVar(&setupOpts.ConfigDir, "config-dir", "", "Config directory")
	f.StringVar(&setupOpts.ToolBinDir, "tool-bin-dir", "", "Directory for tool executables")
	f.StringVar(&setupOpts.PythonDir, "python-dir", "", "Directory for managed Python installs")
	f.StringVar(&setupOpts.Features, "features", "", "Comma-separated features to enable (core is always on)")
	f.StringVar(&setupOpts.NoFeatures, "no-features", "", "Comma-separated features to disable")
	f.StringVar(&setupOpts.CABundle, "ca-bundle", "", "Extra CA certificate bundle (PEM) added to the system roots")
	f.BoolVar(&setupOpts.MultiUser, "multi-user", false, "Use a shared multi-user cache")
	rootCmd.AddCommand(setupCmd)
}

func runSetup(cmd *cobra.Command, args []string) error {
	opts := setupOpts
	if setupExpress && setupAdvanced {
		return fmt.Errorf("--express and --advanced are mutually exclusive")
	}
	switch {
	case setupExpress:
		opts.Mode = setup.ModeExpress
	case setupAdvanced:
		opts.Mode = setup.ModeAdvanced
	}
	if opts.BinDir == "" {
		opts.BinDir = os.Getenv("FPM_BIN_DIR")
	}
	opts.Version = Version

	if !opts.Yes && !stdinIsTerminal() {
		fmt.Fprintln(cmd.ErrOrStderr(), "No terminal detected; applying recommended settings (use --advanced in a terminal to customise).")
		opts.Yes = true
	}
	_, err := setup.Run(opts, cmd.InOrStdin(), cmd.OutOrStdout())
	return err
}

func stdinIsTerminal() bool {
	st, err := os.Stdin.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}
