package env

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

// ReadRequires returns the Requires-Dist lines of an installed distribution
// (from <dist-info>/METADATA). Missing or unreadable metadata yields nil.
func ReadRequires(distInfo string) []string {
	if distInfo == "" {
		return nil
	}
	f, err := os.Open(filepath.Join(distInfo, "METADATA"))
	if err != nil {
		return nil
	}
	defer f.Close()

	var out []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			break // end of headers; the description body follows
		}
		if v, ok := strings.CutPrefix(line, "Requires-Dist:"); ok {
			out = append(out, strings.TrimSpace(v))
		}
	}
	return out
}
