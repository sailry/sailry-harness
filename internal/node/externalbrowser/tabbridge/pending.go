package tabbridge

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sailry/sailry-harness/internal/core"
)

// Keep discovery local to the current OS user. Entries exist only while
// Accept is pending. The one-shot connection still checks the code and mode.
type invitation struct {
	Code       string `json:"code"`
	Background bool   `json:"background"`
}

func pendingDirectory() (string, error) {
	root, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(root, "Sailry", "BrowserRequests")
	return dir, core.PrivateDirectory(dir)
}

func announce(code string, background bool) (func(), error) {
	dir, err := pendingDirectory()
	if err != nil {
		return nil, err
	}
	prefix := "page-"
	if background {
		prefix = "tabs-"
	}
	// The filename contains no credential. Publish only a complete entry.
	f, err := os.CreateTemp(dir, ".pending-")
	if err != nil {
		return nil, err
	}
	path := f.Name()
	_, err = f.WriteString(code)
	if err = errors.Join(err, f.Close()); err != nil {
		_ = os.Remove(path)
		return nil, err
	}
	final := filepath.Join(dir, prefix+filepath.Base(path))
	if err = os.Rename(path, final); err != nil {
		_ = os.Remove(path)
		return nil, err
	}
	return func() { _ = os.Remove(final) }, nil
}

func pending() ([]invitation, error) {
	dir, err := pendingDirectory()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	list := []invitation{}
	for _, entry := range entries {
		name := entry.Name()
		background := strings.HasPrefix(name, "tabs-.pending-")
		if !background && !strings.HasPrefix(name, "page-.pending-") && !strings.HasPrefix(name, ".pending-") {
			continue
		}
		info, err := entry.Info()
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			continue
		}
		path := filepath.Join(dir, name)
		age := time.Since(info.ModTime())
		if age >= PairTimeout {
			_ = os.Remove(path)
			continue
		}
		if strings.HasPrefix(name, ".pending-") || age < 0 || info.Size() != 32 {
			continue
		}
		data, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if validCode.Match(data) {
			list = append(list, invitation{Code: string(data), Background: background})
		}
	}
	return list, nil
}
