// Command sailry-tab-host is Chromium's stdio-only Native Messaging host.
package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"

	"github.com/sailry/sailry-harness/internal/node/externalbrowser/tabbridge"
)

// Print registration data only on explicit request. The browser invokes
// the normal stdio protocol with its extension origin as the sole argument.
func manifest(out io.Writer) error {
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	path, err := filepath.Abs(executable)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(map[string]any{
		"name":            "com.sailry.tab",
		"description":     "Sailry single-tab bridge",
		"path":            path,
		"type":            "stdio",
		"allowed_origins": []string{tabbridge.Origin},
	})
}

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--manifest" {
		if manifest(os.Stdout) != nil {
			os.Exit(1)
		}
		return
	}
	if len(os.Args) != 2 || tabbridge.Host(os.Args[1], os.Stdin, os.Stdout) != nil {
		os.Exit(1)
	}
}
