package cli

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/Kartikey2011yadav/fpm/pkg/types"
)

// distInfoName extracts the normalized project name from "<name>-<version>.dist-info".
// Wheel names escape "-" as "_", so the first "-" always ends the name.
func distInfoName(dirName string) (string, bool) {
	base, ok := strings.CutSuffix(dirName, ".dist-info")
	if !ok {
		return "", false
	}
	namePart, _, found := strings.Cut(base, "-")
	if !found || namePart == "" {
		return "", false
	}
	return types.NewPackageName(namePart).Normalized(), true
}

// findDistInfo returns the dist-info directory of exactly this package, or "".
func findDistInfo(sitePackages string, name types.PackageName) string {
	entries, err := os.ReadDir(sitePackages)
	if err != nil {
		return ""
	}
	want := name.Normalized()
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if got, ok := distInfoName(e.Name()); ok && got == want {
			return filepath.Join(sitePackages, e.Name())
		}
	}
	return ""
}
