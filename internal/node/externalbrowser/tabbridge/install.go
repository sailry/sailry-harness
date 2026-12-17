package tabbridge

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/sailry/sailry-harness/internal/core"
)

// Registration is an explicit per-user operation.
func Install(browser string) error {
	if browser != "chrome" && browser != "edge" {
		return errors.New("choose chrome or edge")
	}
	var data bytes.Buffer
	if helper := os.Getenv("SAILRY_DEV_TAB_HOST"); !core.Release() && helper != "" {
		info, err := os.Lstat(helper)
		if err != nil || !filepath.IsAbs(helper) || !info.Mode().IsRegular() || (runtime.GOOS != "windows" && info.Mode().Perm()&0111 == 0) {
			return errors.New("invalid development browser host")
		}
		if err := writeManifest(&data, helper); err != nil {
			return err
		}
	} else if err := Manifest(&data); err != nil {
		return err
	}
	root, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	dir := manifestDir(root, runtime.GOOS, browser)
	if dir == "" {
		return errors.New("unsupported operating system")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	path := filepath.Join(dir, "com.sailry.tab.json")
	if err := installManifest(path, data.Bytes()); err != nil {
		return err
	}
	return register(browser, path)
}

// The Code development launcher registers a stable helper outside the app.
// Only a packaged install can take over this particular development path.
func developmentHelper(path string) bool {
	name := "sailry-tab-host"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	suffix := filepath.Join(".runtime", "native", runtime.GOOS+"-"+runtime.GOARCH, "helpers", name)
	return filepath.Clean(path) == path && strings.HasSuffix(path, string(filepath.Separator)+suffix)
}

func installManifest(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if os.IsExist(err) {
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() {
			return errors.New("unexpected native host registration")
		}
		old, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if bytes.Equal(old, data) {
			return nil
		}
		// Only migrate byte-exact Sailry manifests. Preserve unrelated live hosts.
		var previous struct {
			Path string `json:"path"`
		}
		var expected, legacy bytes.Buffer
		if json.Unmarshal(old, &previous) != nil || !filepath.IsAbs(previous.Path) ||
			writeManifest(&expected, previous.Path) != nil ||
			encodeManifest(&legacy, previous.Path, []string{Origin}) != nil ||
			(!bytes.Equal(old, expected.Bytes()) && !bytes.Equal(old, legacy.Bytes())) {
			return errors.New("a different Sailry native host is already registered")
		}
		if !bytes.Equal(data, expected.Bytes()) {
			host, statErr := os.Lstat(previous.Path)
			upgrading := core.Release() && statErr == nil && host.Mode().IsRegular() && developmentHelper(previous.Path)
			if !upgrading && !errors.Is(statErr, os.ErrNotExist) {
				return errors.New("a different Sailry native host is already registered")
			}
		}
		replacement, err := os.CreateTemp(filepath.Dir(path), ".sailry-host-")
		if err != nil {
			return err
		}
		defer os.Remove(replacement.Name())
		_, writeErr := replacement.Write(data)
		if err := errors.Join(writeErr, replacement.Close()); err != nil {
			return err
		}
		current, err := os.Lstat(path)
		if err != nil || !os.SameFile(info, current) {
			return errors.New("browser registration changed during setup")
		}
		return os.Rename(replacement.Name(), path)
	} else if err != nil {
		return err
	} else {
		_, writeErr := f.Write(data)
		if err := errors.Join(writeErr, f.Close()); err != nil {
			_ = os.Remove(path)
			return err
		}
	}
	return nil
}

func manifestDir(root, platform, browser string) string {
	var chrome, edge string
	switch platform {
	case "windows":
		return filepath.Join(root, "Sailry", "NativeMessagingHosts")
	case "darwin":
		chrome, edge = "Google/Chrome", "Microsoft Edge"
	case "linux":
		chrome, edge = "google-chrome", "microsoft-edge"
	default:
		return ""
	}
	if browser == "edge" {
		return filepath.Join(root, edge, "NativeMessagingHosts")
	}
	return filepath.Join(root, chrome, "NativeMessagingHosts")
}
