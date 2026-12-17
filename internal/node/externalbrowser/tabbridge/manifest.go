package tabbridge

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Print registration data only on explicit request. The browser invokes
// the normal stdio protocol with its extension origin and an optional Windows parent handle.
func Manifest(out io.Writer) error {
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	path, err := filepath.Abs(executable)
	if err != nil {
		return err
	}
	return writeManifest(out, path)
}

func writeManifest(out io.Writer, path string) error {
	return encodeManifest(out, path, hostOrigins())
}

func hostOrigins() []string { return []string{Origin, ChromeStoreOrigin, EdgeStoreOrigin} }

func allowedOrigin(origin string) bool { return slices.Contains(hostOrigins(), origin) }

func encodeManifest(out io.Writer, path string, origins []string) error {
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(map[string]any{
		"name":            "com.sailry.tab",
		"description":     "Sailry browser bridge",
		"path":            path,
		"type":            "stdio",
		"allowed_origins": origins,
	})
}

func ValidInvocation(args []string, platform string) bool {
	if len(args) == 0 || !allowedOrigin(args[0]) {
		return false
	}
	if len(args) == 1 {
		return true
	}
	if platform != "windows" || len(args) != 2 {
		return false
	}
	value, ok := strings.CutPrefix(args[1], "--parent-window=")
	_, err := strconv.ParseUint(value, 10, 64)
	return ok && err == nil
}
