package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/Kartikey2011yadav/fpm/internal/config"
	"github.com/Kartikey2011yadav/fpm/internal/features"
	"github.com/spf13/cobra"
)

var featuresCmd = &cobra.Command{
	Use:     "features",
	Short:   "List, enable or disable optional fpm features",
	GroupID: "advanced",
	Long: `fpm is split into feature groups. Core is always on; the rest can be turned
off to keep fpm minimal. Disabled commands disappear from --help and explain how
to re-enable themselves. Your data is never deleted.`,
}

var featuresListCmd = &cobra.Command{
	Use:   "list",
	Short: "Show all features and whether they are enabled",
	Args:  cobra.NoArgs,
	RunE:  runFeaturesList,
}

var featuresEnableCmd = &cobra.Command{
	Use:               "enable <feature>...",
	Short:             "Enable one or more features",
	Args:              cobra.MinimumNArgs(1),
	ValidArgsFunction: featureIDCompletion,
	RunE:              func(cmd *cobra.Command, args []string) error { return changeFeatures(args, true) },
}

var featuresDisableCmd = &cobra.Command{
	Use:               "disable <feature>...",
	Short:             "Disable one or more features",
	Args:              cobra.MinimumNArgs(1),
	ValidArgsFunction: featureIDCompletion,
	RunE:              func(cmd *cobra.Command, args []string) error { return changeFeatures(args, false) },
}

var featuresResetCmd = &cobra.Command{
	Use:   "reset",
	Short: "Restore the recommended feature set",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		if err := features.Reset(); err != nil {
			return err
		}
		fmt.Println("Features reset to the recommended set.")
		return nil
	},
}

func init() {
	featuresCmd.AddCommand(featuresListCmd, featuresEnableCmd, featuresDisableCmd, featuresResetCmd)
	rootCmd.AddCommand(featuresCmd)
}

func featureIDCompletion(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	return features.IDs(), cobra.ShellCompDirectiveNoFileComp
}

type featureStatus struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Enabled     bool   `json:"enabled"`
	Locked      bool   `json:"locked,omitempty"`
	Description string `json:"description"`
}

func runFeaturesList(cmd *cobra.Command, args []string) error {
	cur := features.Current()
	var rows []featureStatus
	for _, f := range features.Catalogue {
		rows = append(rows, featureStatus{f.ID, f.Name, cur[f.ID], f.Locked, f.Description})
	}
	if flagJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(rows)
	}
	fmt.Println("Features:")
	for _, r := range rows {
		mark := "[ ]"
		if r.Enabled {
			mark = "[x]"
		}
		lock := ""
		if r.Locked {
			lock = " (always on)"
		}
		fmt.Printf("  %s %-11s %s%s\n", mark, r.ID, r.Name, lock)
		fmt.Printf("      %s\n", r.Description)
	}
	fmt.Printf("\nConfig: %s\nChange with: fpm features enable|disable <id>\n", config.UserConfigPath())
	return nil
}

func changeFeatures(ids []string, enable bool) error {
	for _, id := range ids {
		f, ok := features.Lookup(id)
		if !ok {
			return fmt.Errorf("unknown feature %q (known: %s)", id, strings.Join(features.IDs(), ", "))
		}
		if f.Locked && !enable {
			return fmt.Errorf("feature %q is always on and cannot be disabled", id)
		}
	}
	set := features.Current()
	for _, id := range ids {
		set[id] = enable
	}
	var next []string
	for _, id := range features.IDs() {
		if set[id] {
			next = append(next, id)
		}
	}
	if err := features.Save(next); err != nil {
		return err
	}
	verb := "Enabled"
	if !enable {
		verb = "Disabled"
	}
	fmt.Printf("%s: %s\n", verb, strings.Join(ids, ", "))
	return nil
}

// gateCommands hides commands of disabled features and makes them explain how
// to turn the feature back on. Safe to call once on a fully-built command tree.
func gateCommands(root *cobra.Command, enabled features.Set) {
	for _, f := range features.Catalogue {
		if enabled[f.ID] {
			continue
		}
		for _, name := range f.Commands {
			c := findTopLevel(root, name)
			if c == nil {
				continue
			}
			feat := f
			c.Hidden = true
			c.DisableFlagParsing = true
			c.Args = cobra.ArbitraryArgs
			c.Run = nil
			c.PreRun, c.PreRunE, c.PersistentPreRun, c.PersistentPreRunE = nil, nil, nil, nil
			c.RunE = func(cmd *cobra.Command, args []string) error {
				return fmt.Errorf("'fpm %s' is part of the %q feature (%s), which is disabled\n  Enable it with: fpm features enable %s",
					cmd.Name(), feat.ID, feat.Name, feat.ID)
			}
			for _, sub := range c.Commands() {
				c.RemoveCommand(sub)
			}
		}
	}
}

func findTopLevel(root *cobra.Command, name string) *cobra.Command {
	for _, c := range root.Commands() {
		if c.Name() == name {
			return c
		}
	}
	return nil
}
