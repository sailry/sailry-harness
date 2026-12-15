package updater

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

var (
	windowsFileRetryMax   = 12
	windowsFileRetryDelay = 50 * time.Millisecond
	windowsRetryableError = isTransientWindowsFileError
)

const (
	windowsFileRetryMaxDelay = 500 * time.Millisecond
	windowsFileRetryBudget   = 5 * time.Second
)

func retryWindowsFileOp(op func() error) error {
	var err error
	delay := windowsFileRetryDelay
	deadline := time.Now().Add(windowsFileRetryBudget)
	for attempt := 0; attempt <= windowsFileRetryMax; attempt++ {
		err = op()
		if err == nil || !windowsRetryableError(err) || attempt == windowsFileRetryMax {
			return err
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return err
		}
		sleep := min(delay, remaining)
		if sleep > 0 {
			time.Sleep(sleep)
		}
		delay = min(delay*2, windowsFileRetryMaxDelay)
	}
	return err
}

type windowsInstall struct {
	Installed, Backup, Receipt, Bundle, Executable, Version, ProductID string
	Arguments                                                          []string
}

// Windows replaces files in place. Check that the app directory itself
// accepts changes before stopping the Node, even if its parent is writable.
func newWindowsBackup(installed string, mkdirTemp func(string, string) (string, error)) (string, error) {
	probe, err := os.CreateTemp(installed, ".sailry-update-probe-")
	if err != nil {
		return "", err
	}
	closeErr := probe.Close()
	removeErr := retryWindowsFileOp(func() error { return os.Remove(probe.Name()) })
	if err := errors.Join(closeErr, removeErr); err != nil {
		return "", err
	}
	const prefix = ".sailry-update-backup-"
	backup, err := mkdirTemp(filepath.Dir(installed), prefix)
	if errors.Is(err, os.ErrPermission) {
		// A portable app can be writable under a read-only parent. Keep
		// incoming files and rollback copies on the installation's volume.
		return mkdirTemp(installed, prefix)
	}
	return backup, err
}

// Write and validate the handoff before stopping any running work. Keep a
// digest outside the transaction directory so the helper can check the exact
// plan the desktop prepared, including restart arguments.
func prepareWindowsPlan(plan windowsInstall) (string, string, error) {
	body, err := json.Marshal(plan)
	if err != nil {
		return "", "", err
	}
	path := filepath.Join(plan.Backup, "install.json")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", "", err
	}
	_, err = file.Write(body)
	if err == nil {
		err = file.Sync()
	}
	if err = errors.Join(err, file.Close()); err != nil {
		return "", "", err
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(body))
	if _, err := readWindowsPlan(path, digest); err != nil {
		return "", "", err
	}
	return path, digest, nil
}

// Both layouts use the same transaction tree. Only accept a direct sibling
// or child of the resolved installation, with no redirected directories.
func readWindowsPlan(path, digest string) (windowsInstall, error) {
	invalid := errors.New("invalid Windows installation plan")
	backup := filepath.Dir(path)
	suffix, ok := strings.CutPrefix(filepath.Base(backup), ".sailry-update-backup-")
	if !ok || suffix == "" || strings.Trim(suffix, "0123456789") != "" ||
		!filepath.IsAbs(path) || filepath.Join(backup, "install.json") != path {
		return windowsInstall{}, invalid
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil || resolved != path {
		return windowsInstall{}, invalid
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return windowsInstall{}, invalid
	}
	body, err := readLimited(path, 1<<20)
	if err != nil {
		return windowsInstall{}, err
	}
	if digest != "" && fmt.Sprintf("%x", sha256.Sum256(body)) != digest {
		return windowsInstall{}, invalid
	}
	var plan windowsInstall
	if err := json.Unmarshal(body, &plan); err != nil {
		return windowsInstall{}, err
	}
	parent := filepath.Dir(backup)
	if plan.Backup != backup || !filepath.IsAbs(plan.Installed) || filepath.Clean(plan.Installed) != plan.Installed ||
		strings.EqualFold(backup, plan.Installed) || parent != filepath.Dir(plan.Installed) && parent != plan.Installed ||
		!packageComponent(plan.Bundle) || !strings.EqualFold(plan.Executable, plan.Bundle+".exe") ||
		!filepath.IsAbs(plan.Receipt) || filepath.Clean(plan.Receipt) != plan.Receipt || filepath.Base(plan.Receipt) != "receipt.json" {
		return windowsInstall{}, invalid
	}
	for _, dir := range []string{plan.Installed, backup, filepath.Join(backup, plan.Bundle), filepath.Join(backup, "incoming"), filepath.Join(backup, "incoming", plan.Bundle)} {
		info, err := os.Lstat(dir)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return windowsInstall{}, invalid
		}
	}
	return plan, nil
}

// A matching prefix alone does not make a directory disposable. Require
// the helper's plan, the three transaction entries and a matching receipt.
func confirmedWindowsBackup(backup, installed, bundle, receiptPath, version string) bool {
	plan, err := readWindowsPlan(filepath.Join(backup, "install.json"), "")
	if err != nil || plan.Backup != backup || plan.Installed != installed || plan.Bundle != bundle ||
		plan.Receipt != receiptPath || plan.Version != version {
		return false
	}
	entries, err := os.ReadDir(backup)
	if err != nil || len(entries) != 3 {
		return false
	}
	for _, file := range []string{"build.json", plan.Executable} {
		info, err := os.Lstat(filepath.Join(backup, bundle, file))
		if err != nil || !info.Mode().IsRegular() {
			return false
		}
	}
	return true
}

// A portable app can share its directory with user files. Only the incoming
// payload and the old build's package inventory are owned by the updater.
func applyWindowsFiles(incoming, installed, backup string) (result error) {
	source, err := os.OpenRoot(incoming)
	if err != nil {
		return err
	}
	defer source.Close()
	target, err := os.OpenRoot(installed)
	if err != nil {
		return err
	}
	defer target.Close()
	var previous struct {
		Files []string `json:"files"`
	}
	metadata, err := target.ReadFile("build.json")
	if err != nil {
		return err
	}
	if err := json.Unmarshal(metadata, &previous); err != nil {
		return err
	}
	// MyGo adds native libraries from plugin manifests after the product
	// stages its resources. Its own inventory records those top-level files;
	// a listed directory does not confer ownership of local files inside it.
	list, err := target.ReadFile(".mygo-files")
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err == nil {
		previous.Files = append(previous.Files, ".mygo-files")
	}
	for line := range strings.Lines(string(list)) {
		name := strings.TrimRight(line, "\r\n")
		if !filepath.IsLocal(name) || name == "." || filepath.Base(name) != name || strings.EqualFold(name, "Uninstall.exe") {
			continue
		}
		info, err := target.Lstat(name)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err == nil && info.Mode().IsRegular() {
			previous.Files = append(previous.Files, name)
		}
	}
	// The package preserves the installer's own uninstaller, shortcuts and
	// registration. Windows treats case variants as the same path.
	owned := make(map[string]bool, len(previous.Files))
	for _, name := range previous.Files {
		owned[strings.ToLower(filepath.FromSlash(name))] = true
	}
	seen := map[string]bool{}
	type replacement struct {
		name               string
		incoming, original bool
	}
	var files []replacement
	add := func(name string, incoming bool) error {
		if !filepath.IsLocal(name) || filepath.Clean(name) != name || name == "." || strings.EqualFold(name, "Uninstall.exe") {
			return fmt.Errorf("invalid Windows package file %q", name)
		}
		key := strings.ToLower(name)
		if seen[key] {
			return nil
		}
		seen[key] = true
		// Do not traverse junctions or links in the installed tree.
		for parent := filepath.Dir(name); parent != "."; parent = filepath.Dir(parent) {
			info, err := target.Lstat(parent)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return err
			}
			if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("package directory %q is not a directory", parent)
			}
		}
		info, err := target.Lstat(name)
		exists := err == nil
		if exists && !info.Mode().IsRegular() {
			return fmt.Errorf("package file %q is not a regular file", name)
		}
		if exists && incoming && !owned[key] {
			return fmt.Errorf("update file %q conflicts with an existing non-package file", name)
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if incoming || exists {
			files = append(files, replacement{name, incoming, exists})
		}
		return nil
	}
	err = fs.WalkDir(source.FS(), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("invalid Windows package entry %q", path)
		}
		return add(filepath.FromSlash(path), true)
	})
	if err != nil {
		return err
	}
	for _, path := range previous.Files {
		if err := add(filepath.FromSlash(path), false); err != nil {
			return err
		}
	}

	// Keep every original before modifying the first installed file. The
	// receipt keeps this backup until the successor confirms its version.
	for _, file := range files {
		if file.original {
			saved := filepath.Join(backup, file.name)
			if err := os.MkdirAll(filepath.Dir(saved), 0o700); err != nil {
				return err
			}
			if err := retryWindowsFileOp(func() error {
				if err := os.Remove(saved); err != nil && !errors.Is(err, os.ErrNotExist) {
					return err
				}
				return copyTree(filepath.Join(installed, file.name), saved)
			}); err != nil {
				return err
			}
		}
	}
	var applied []replacement
	defer func() {
		if result == nil {
			return
		}
		for _, file := range slices.Backward(applied) {
			var err error
			if file.original {
				err = retryWindowsFileOp(func() error {
					return os.Rename(filepath.Join(backup, file.name), filepath.Join(installed, file.name))
				})
			} else {
				err = retryWindowsFileOp(func() error { return target.Remove(file.name) })
			}
			if err != nil {
				result = failure("updates_install_uncertain", errors.Join(result, err).Error())
			}
		}
	}()
	for _, file := range files {
		if file.incoming {
			if err := target.MkdirAll(filepath.Dir(file.name), 0o755); err != nil {
				return err
			}
			if err := retryWindowsFileOp(func() error {
				return os.Rename(filepath.Join(incoming, file.name), filepath.Join(installed, file.name))
			}); err != nil {
				return err
			}
		} else if err := retryWindowsFileOp(func() error { return target.Remove(file.name) }); err != nil {
			return err
		}
		applied = append(applied, file)
	}
	return nil
}
