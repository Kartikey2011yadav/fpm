package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Kartikey2011yadav/fpm/internal/selfupdate"
	"github.com/spf13/cobra"
)

var flagSelfVersion string

func init() {
	selfUpdateCmd.RunE = runSelfUpdate
	selfUpdateCmd.Flags().StringVar(&flagSelfVersion, "version", "", "Install a specific version instead of the latest")
}

func runSelfUpdate(cmd *cobra.Command, args []string) error {
	ctx := cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	opts := selfupdate.Options{}

	target := strings.TrimPrefix(flagSelfVersion, "v")
	if target == "" {
		fmt.Println("Checking for updates...")
		latest, err := selfupdate.LatestVersion(ctx, opts)
		if err != nil {
			return err
		}
		target = latest
		if strings.TrimPrefix(Version, "v") == target {
			fmt.Printf("Already on latest version: %s\n", Version)
			return nil
		}
	}

	execPath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("cannot determine executable path: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(execPath); err == nil {
		execPath = resolved
	}

	fmt.Printf("Current: %s -> Installing: v%s\n", Version, target)
	if err := selfupdate.Update(ctx, opts, target, execPath); err != nil {
		return err
	}
	fmt.Printf("Updated to v%s (SHA256 verified).\n", target)
	return nil
}
