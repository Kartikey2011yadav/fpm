package cli

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/Kartikey2011yadav/fpm/internal/env"
	"github.com/Kartikey2011yadav/fpm/internal/python"
	"github.com/Kartikey2011yadav/fpm/internal/resolver"
	"github.com/Kartikey2011yadav/fpm/internal/venv"
	fpmErrors "github.com/Kartikey2011yadav/fpm/pkg/errors"
	"github.com/spf13/cobra"
)

var checkCmd = &cobra.Command{
	Use:     "check",
	Short:   "Verify installed packages have compatible dependencies",
	GroupID: "package",
	Long: `Checks every installed package's requirements against what is installed and
reports anything missing or at an incompatible version. Exits non-zero if problems are found.`,
	Args: cobra.NoArgs,
	RunE: runCheck,
}

func init() { rootCmd.AddCommand(checkCmd) }

func runCheck(cmd *cobra.Command, args []string) error {
	cwd, _ := os.Getwd()
	activeVenv, _ := venv.Detect(cwd)

	var sitePackages string
	switch {
	case activeVenv != nil && !flagSystem:
		sitePackages = activeVenv.SitePackages
	case flagSystem:
		interp, err := python.NewFinder().FindBest("")
		if err != nil {
			return fmt.Errorf("no Python found: %w", err)
		}
		sitePackages = interp.SitePackages
	default:
		return &fpmErrors.FpmError{
			Message:  "No virtual environment found",
			ExitCode: fpmErrors.ExitFailure,
			Hint:     "Run `fpm venv` to create an environment, or pass `--system` (`-s`) to check the system Python.",
		}
	}
	if sitePackages == "" {
		return fmt.Errorf("cannot determine site-packages directory")
	}

	scan, _ := env.NewScanner([]string{sitePackages}).Scan()
	if scan == nil {
		scan = &env.ScanResult{}
	}
	installed := installedForResolver(scan)
	problems := resolver.CheckInstalled(installed, resolver.DefaultMarkerEnvironment(targetPythonVersion(activeVenv, sitePackages)))

	if flagJSON {
		enc := json.NewEncoder(cmd.OutOrStdout())
		enc.SetIndent("", "  ")
		if problems == nil {
			problems = []resolver.Problem{}
		}
		if err := enc.Encode(problems); err != nil {
			return err
		}
	} else if len(problems) == 0 {
		fmt.Fprintf(cmd.OutOrStdout(), "No broken requirements found (%d packages checked).\n", len(installed))
	} else {
		fmt.Fprintf(cmd.OutOrStdout(), "Found %d problem(s):\n", len(problems))
		for _, p := range problems {
			fmt.Fprintf(cmd.OutOrStdout(), "  - %s\n", p)
		}
	}
	if len(problems) > 0 {
		return &fpmErrors.FpmError{
			Message:  fmt.Sprintf("%d broken requirement(s) in the environment", len(problems)),
			ExitCode: fpmErrors.ExitFailure,
			Hint:     "Reinstall the affected packages (fpm install <package>) or remove the ones that no longer fit.",
		}
	}
	return nil
}
