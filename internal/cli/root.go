package cli

import (
	"github.com/Kartikey2011yadav/fpm/internal/config"
	"github.com/Kartikey2011yadav/fpm/internal/features"
	fpmlog "github.com/Kartikey2011yadav/fpm/internal/log"
	"github.com/spf13/cobra"
)

var (
	flagVerbose           bool
	flagQuiet             bool
	flagColor             string
	flagNoProgress        bool
	flagJSON              bool
	flagSystem            bool
	flagAllowInsecureHost []string
	flagLogLevel          string
)

var rootCmd = &cobra.Command{
	Use:   "fpm",
	Short: "Fast Package Manager for Python",
	Long: `fpm is a high-performance Python package manager that coexists with
pip/conda, provides immutable package pinning, and uses content-addressable
caching for zero-duplication installs.

Get started:
  fpm init            Create a new project
  fpm install <pkg>   Install a package
  fpm list            Show installed packages`,
	SilenceUsage:  true,
	SilenceErrors: true,
}

func init() {
	rootCmd.PersistentFlags().BoolVar(&flagVerbose, "verbose", false, "Enable verbose output")
	rootCmd.PersistentFlags().BoolVarP(&flagQuiet, "quiet", "q", false, "Suppress all output except errors")
	rootCmd.PersistentFlags().StringVar(&flagColor, "color", "auto", "Control color output (auto, always, never)")
	rootCmd.PersistentFlags().BoolVar(&flagNoProgress, "no-progress", false, "Disable progress bars")
	rootCmd.PersistentFlags().BoolVar(&flagJSON, "json", false, "Output in JSON format")
	rootCmd.PersistentFlags().BoolVarP(&flagSystem, "system", "s", false, "Install into system Python instead of virtual environment")
	rootCmd.PersistentFlags().StringSliceVar(&flagAllowInsecureHost, "allow-insecure-host", nil, "Skip TLS verification for specific hosts")
	rootCmd.PersistentFlags().StringVar(&flagLogLevel, "log-level", "", "Log level: debug, info, warn, error, off")

	rootCmd.AddGroup(
		&cobra.Group{ID: "package", Title: "Package Management:"},
		&cobra.Group{ID: "project", Title: "Project Management:"},
		&cobra.Group{ID: "environment", Title: "Environment:"},
		&cobra.Group{ID: "advanced", Title: "Advanced:"},
	)
}

func init() {
	rootCmd.PersistentPreRunE = func(cmd *cobra.Command, args []string) error {
		cfg, _ := config.LoadFromCwd()
		logLevel := cfg.Log.Level
		logFile := cfg.Log.File
		if flagLogLevel != "" {
			logLevel = flagLogLevel
		}
		if logLevel != "" && logLevel != "off" {
			if logFile == "" {
				logFile = config.DefaultLogFile()
			}
			fpmlog.Init(logLevel, logFile)
		}
		return nil
	}
}

func Execute() error {
	rootCmd.Version = Version
	gateCommands(rootCmd, features.Current())
	rootCmd.SetVersionTemplate("fpm {{.Version}}\n")
	rootCmd.Flags().BoolP("version", "v", false, "Print version information")

	err := rootCmd.Execute()
	fpmlog.Close()
	if err != nil {
		formatError(err)
	}
	return err
}
