package tabbridge

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/core"
)

func TestRegistrationRecovery(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "com.sailry.tab.json")
	oldHost := filepath.Join(root, "old-host")
	var old, next bytes.Buffer
	if err := writeManifest(&old, oldHost); err != nil {
		t.Fatal(err)
	}
	if err := writeManifest(&next, filepath.Join(root, "next-host")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(oldHost, nil, 0700); err != nil {
		t.Fatal(err)
	}
	if err := installManifest(path, old.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err := installManifest(path, next.Bytes()); err == nil {
		t.Fatal("replaced live host")
	}
	if err := os.Remove(oldHost); err != nil {
		t.Fatal(err)
	}
	if err := installManifest(path, next.Bytes()); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, next.Bytes()) {
		t.Fatal("failed to replace stale registration")
	}
	if err := installManifest(path, next.Bytes()); err != nil {
		t.Fatal(err)
	}
	other := bytes.Replace(old.Bytes(), []byte(Origin), []byte("chrome-extension://other/"), 1)
	if err := os.WriteFile(path, other, 0600); err != nil {
		t.Fatal(err)
	}
	if err := installManifest(path, next.Bytes()); err == nil {
		t.Fatal("replaced foreign host")
	}
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, other) {
		t.Fatal("foreign host changed")
	}
}

func TestDevelopmentHostRegistration(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("uses an isolated per-user manifest directory")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	root, err := os.UserConfigDir()
	if err != nil || !strings.HasPrefix(root, home) {
		t.Fatal("test registration directory not isolated")
	}
	helper := filepath.Join(home, "test helpers", "sailry-tab-host")
	if err := os.MkdirAll(filepath.Dir(helper), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(helper, nil, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SAILRY_DEV_TAB_HOST", helper)
	for _, browser := range []string{"chrome", "edge"} {
		if err := Install(browser); err != nil {
			t.Fatal(err)
		}
		if err := Install(browser); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(manifestDir(root, runtime.GOOS, browser), "com.sailry.tab.json")
		var expected bytes.Buffer
		if err := writeManifest(&expected, helper); err != nil {
			t.Fatal(err)
		}
		if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, expected.Bytes()) {
			t.Fatal("registered temporary desktop instead of helper")
		}
	}
}

func TestStoreOriginMigration(t *testing.T) {
	dir := t.TempDir()
	host, path := filepath.Join(dir, "host"), filepath.Join(dir, "native.json")
	if err := os.WriteFile(host, nil, 0700); err != nil {
		t.Fatal(err)
	}
	var old, current, other bytes.Buffer
	if err := encodeManifest(&old, host, []string{Origin}); err != nil {
		t.Fatal(err)
	}
	if err := writeManifest(&current, host); err != nil {
		t.Fatal(err)
	}
	if err := writeManifest(&other, host+"-other"); err != nil {
		t.Fatal(err)
	}
	if err := installManifest(path, old.Bytes()); err != nil {
		t.Fatal(err)
	}
	if installManifest(path, other.Bytes()) == nil {
		t.Fatal("replaced an unrelated live executable")
	}
	if err := installManifest(path, current.Bytes()); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, current.Bytes()) {
		t.Fatal("store migration failed")
	}
	for _, origin := range []string{ChromeStoreOrigin, EdgeStoreOrigin} {
		if !ValidInvocation([]string{origin}, "darwin") || !ValidInvocation([]string{origin, "--parent-window=0"}, "windows") || ValidInvocation([]string{origin + "extra"}, "darwin") {
			t.Fatalf("invalid store origin check for %s", origin)
		}
	}
}

func TestReleaseReplacesOnlyLauncherHelper(t *testing.T) {
	root := t.TempDir()
	name := "sailry-tab-host"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	original := core.Default
	t.Cleanup(func() { core.Default = original })
	core.Default = "release-test"
	for _, dir := range []string{".runtime", "unrelated.runtime"} {
		helper := filepath.Join(root, dir, "native", runtime.GOOS+"-"+runtime.GOARCH, "helpers", name)
		if err := os.MkdirAll(filepath.Dir(helper), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(helper, nil, 0700); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(root, dir, "manifest.json")
		var old, next bytes.Buffer
		if err := writeManifest(&old, helper); err != nil {
			t.Fatal(err)
		}
		if err := writeManifest(&next, filepath.Join(root, "desktop")); err != nil {
			t.Fatal(err)
		}
		if err := installManifest(path, old.Bytes()); err != nil {
			t.Fatal(err)
		}
		err := installManifest(path, next.Bytes())
		want := old.Bytes()
		if dir == ".runtime" {
			want = next.Bytes()
		}
		if (err == nil) != (dir == ".runtime") {
			t.Fatalf("unexpected migration for %s: %v", dir, err)
		}
		if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, want) {
			t.Fatalf("wrong registration for %s", dir)
		}
	}
}
