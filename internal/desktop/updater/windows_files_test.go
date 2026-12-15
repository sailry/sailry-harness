package updater

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWindowsPackageReconcilesOnlyOwnedFiles(t *testing.T) {
	for _, collision := range []bool{false, true} {
		name := "success"
		if collision {
			name = "conflict"
		}
		t.Run(name, func(t *testing.T) {
			base := t.TempDir()
			src, installed, backup := filepath.Join(base, "new"), filepath.Join(base, "installed"), filepath.Join(base, "backup")
			write := func(dir, path, value string) {
				t.Helper()
				path = filepath.Join(dir, path)
				if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(value), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			check := func(dir, path, want string) {
				t.Helper()
				data, err := os.ReadFile(filepath.Join(dir, path))
				if err != nil || string(data) != want {
					t.Fatalf("%s = %q, %v", path, data, err)
				}
			}
			write(installed, "build.json", `{"files":["build.json","app.exe","resources/retired","resources/current"]}`)
			write(installed, "app.exe", "old")
			write(installed, "resources/retired", "retired")
			write(installed, "resources/current", "old resource")
			write(installed, "resources/mine", "user")
			write(installed, "Uninstall.exe", "uninstaller")
			write(installed, ".mygo-files", "app.exe\r\nresources\r\nnative-plugin.dll\r\nold-plugin.dll\r\n")
			write(installed, "native-plugin.dll", "old plugin")
			write(installed, "old-plugin.dll", "retired plugin")
			write(src, ".mygo-files", "app.exe\nresources\nnative-plugin.dll\n")
			write(src, "native-plugin.dll", "updated plugin")
			write(src, "app.exe", "new")
			write(src, "resources/current", "new resource")
			write(src, "resources/new", "added")
			if collision {
				write(installed, "resources/new", "user collision")
			}
			err := applyWindowsFiles(src, installed, backup)
			check(installed, "Uninstall.exe", "uninstaller")
			check(installed, "resources/mine", "user")
			if collision {
				if err == nil || !strings.Contains(err.Error(), "conflicts") {
					t.Fatalf("conflicting file: %v", err)
				}
				check(installed, "app.exe", "old")
				check(installed, "resources/new", "user collision")
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			check(installed, "app.exe", "new")
			check(installed, "resources/new", "added")
			check(backup, "app.exe", "old")
			check(backup, "resources/retired", "retired")
			check(installed, "native-plugin.dll", "updated plugin")
			check(backup, "native-plugin.dll", "old plugin")
			check(backup, "old-plugin.dll", "retired plugin")
			if _, err := os.Stat(filepath.Join(installed, "old-plugin.dll")); !os.IsNotExist(err) {
				t.Fatal("retired plugin still installed")
			}
			if _, err := os.Stat(filepath.Join(installed, "resources/retired")); !os.IsNotExist(err) {
				t.Fatal("retired file still installed")
			}
		})
	}
}

func TestRetryWindowsFileOp(t *testing.T) {
	origMax, origDelay, origCheck := windowsFileRetryMax, windowsFileRetryDelay, windowsRetryableError
	t.Cleanup(func() {
		windowsFileRetryMax, windowsFileRetryDelay, windowsRetryableError = origMax, origDelay, origCheck
	})
	transientErr := errors.New("transient lock")
	permanentErr := errors.New("permanent failure")
	windowsFileRetryMax = 3
	windowsFileRetryDelay = time.Millisecond
	windowsRetryableError = func(err error) bool { return errors.Is(err, transientErr) }

	t.Run("retries transient error until success", func(t *testing.T) {
		attempts := 0
		err := retryWindowsFileOp(func() error {
			attempts++
			if attempts < 3 {
				return transientErr
			}
			return nil
		})
		if err != nil || attempts != 3 {
			t.Fatalf("err=%v attempts=%d, want nil, 3", err, attempts)
		}
	})

	t.Run("stops immediately on non-transient error", func(t *testing.T) {
		attempts := 0
		err := retryWindowsFileOp(func() error {
			attempts++
			return permanentErr
		})
		if !errors.Is(err, permanentErr) || attempts != 1 {
			t.Fatalf("err=%v attempts=%d, want permanentErr, 1", err, attempts)
		}
	})

	t.Run("retries ioFailure wrapping transient error", func(t *testing.T) {
		attempts := 0
		err := retryWindowsFileOp(func() error {
			attempts++
			if attempts < 3 {
				return ioFailure(transientErr)
			}
			return nil
		})
		if err != nil || attempts != 3 {
			t.Fatalf("ioFailure unwrap retry: err=%v attempts=%d, want nil, 3", err, attempts)
		}
	})

	t.Run("returns error after exhausting retries", func(t *testing.T) {
		attempts := 0
		err := retryWindowsFileOp(func() error {
			attempts++
			return transientErr
		})
		if !errors.Is(err, transientErr) || attempts != 4 {
			t.Fatalf("err=%v attempts=%d, want transientErr, 4", err, attempts)
		}
	})
}

func TestWindowsBackupLocations(t *testing.T) {
	for _, tc := range []struct {
		name      string
		parentErr error
	}{
		{"sibling", nil},
		{"child", os.ErrPermission},
		{"parent error", os.ErrInvalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			installed := filepath.Join(root, "Portable")
			if err := os.Mkdir(installed, 0o700); err != nil {
				t.Fatal(err)
			}
			backup, err := newWindowsBackup(installed, func(dir, pattern string) (string, error) {
				if dir == root && tc.parentErr != nil {
					return "", &os.PathError{Op: "mkdir", Path: dir, Err: tc.parentErr}
				}
				return os.MkdirTemp(dir, pattern)
			})
			if tc.parentErr == os.ErrInvalid {
				if !errors.Is(err, tc.parentErr) || backup != "" {
					t.Fatalf("unexpected fallback: %q %v", backup, err)
				}
				return
			}
			want := root
			if tc.parentErr != nil {
				want = installed
			}
			if err != nil || filepath.Dir(backup) != want {
				t.Fatalf("backup = %q %v", backup, err)
			}
			plan := windowsInstall{Installed: installed, Backup: backup, Receipt: filepath.Join(root, "receipt.json"), Bundle: "App", Executable: "App.exe", Version: "2.0.0"}
			for _, dir := range []string{filepath.Join(backup, "App"), filepath.Join(backup, "incoming", "App")} {
				if err := os.MkdirAll(dir, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			confirmed := func() bool { return confirmedWindowsBackup(backup, installed, "App", plan.Receipt, plan.Version) }
			if confirmed() {
				t.Fatal("accepted a user directory without an installation plan")
			}
			body, err := json.Marshal(plan)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(backup, "install.json"), body, 0o600); err != nil {
				t.Fatal(err)
			}
			if confirmed() {
				t.Fatal("accepted a transaction without an original bundle")
			}
			for _, file := range []string{"build.json", plan.Executable} {
				if err := os.WriteFile(filepath.Join(backup, plan.Bundle, file), body, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if !confirmed() {
				t.Fatal("rejected a matching transaction")
			}
			if confirmedWindowsBackup(backup, installed, "App", plan.Receipt, "3.0.0") ||
				confirmedWindowsBackup(backup, installed, "App", filepath.Join(root, "other", "receipt.json"), plan.Version) {
				t.Fatal("accepted another update's backup")
			}
			if err := os.WriteFile(filepath.Join(backup, "notes"), body, 0o600); err != nil {
				t.Fatal(err)
			}
			if confirmed() {
				t.Fatal("would remove unrelated files")
			}
			if err := os.Remove(filepath.Join(backup, "notes")); err != nil {
				t.Fatal(err)
			}
			saved := filepath.Join(backup, "App")
			if err := os.Rename(saved, filepath.Join(installed, "saved")); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(installed, saved); err != nil {
				t.Skipf("cannot create symlink: %v", err)
			}
			if confirmed() {
				t.Fatal("accepted a redirected backup")
			}
		})
	}
	t.Run("unwritable install", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "not-a-directory")
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := newWindowsBackup(file, func(string, string) (string, error) {
			t.Fatal("created a backup before checking the install directory")
			return "", nil
		}); err == nil {
			t.Fatal("ignored the failed installation probe")
		}
	})
}

func TestWindowsPlanPreflight(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(root, ".sailry-update-backup-1234")
	installed := filepath.Join(root, "Portable")
	plan := windowsInstall{Installed: installed, Backup: backup, Receipt: filepath.Join(root, "receipt.json"), Bundle: "App", Executable: "App.exe", Version: "2.0.0", Arguments: []string{"--portable"}}
	for _, dir := range []string{installed, filepath.Join(backup, plan.Bundle), filepath.Join(backup, "incoming", plan.Bundle)} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	path, digest, err := prepareWindowsPlan(plan)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := prepareWindowsPlan(plan); !errors.Is(err, os.ErrExist) {
		t.Fatalf("overwrote an existing plan: %v", err)
	}
	if _, err := readWindowsPlan(path, ""); err != nil {
		t.Fatalf("legacy handoff: %v", err)
	}
	plan.Arguments = []string{"--changed"}
	body, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readWindowsPlan(path, digest); err == nil {
		t.Fatal("accepted changed restart arguments")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	plan.Receipt = "relative"
	if _, _, err := prepareWindowsPlan(plan); err == nil {
		t.Fatal("accepted a plan that the helper cannot use")
	}
}
