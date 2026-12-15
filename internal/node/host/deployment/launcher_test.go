//go:build !windows

package deployment

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestHostLauncherIdentity(t *testing.T) {
	script := string(readInstallerFixture(t, "package/sailry"))
	for _, name := range []string{"sailry", "example-fork"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			home := filepath.Join(dir, "test home")
			profile := filepath.Join(home, "."+name+"-host")
			root := filepath.Join(dir, "package")
			launcher := filepath.Join(dir, name)
			writeInstallerFixture(t, filepath.Join(root, name), []byte(strings.Replace(script, "task_package=sailry\n", "task_package="+name+"\n", 1)))
			// Only record argv. Never connect to a real Host or revoke a device.
			writeInstallerFixture(t, filepath.Join(root, name+"-host"), []byte("#!/bin/sh\nprintf '%s\\n' \"$@\"\n"))
			if err := os.Symlink(filepath.Join("package", name), launcher); err != nil {
				t.Fatal(err)
			}
			check := func(home string, args, want []string) {
				t.Helper()
				cmd := exec.CommandContext(t.Context(), launcher, args...)
				cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin"}
				out, err := cmd.CombinedOutput()
				if err != nil || string(out) != strings.Join(want, "\n")+"\n" {
					t.Fatalf("%v: got %q, %v, want %q", args, out, err, want)
				}
			}
			for _, command := range []string{"users", "devices"} {
				check(home, []string{command, "list"}, []string{command, "--data-dir", profile, "list"})
				override := []string{command, "list", "--data-dir", "/custom profile"}
				check("", override, override)
				help := []string{command, "--help"}
				check("", help, help)
			}
			revoke := []string{"devices", "revoke", strings.Repeat("01", 32), "--confirm-last", "--request-id", "00000000-0000-0000-0000-000000000001"}
			check(home, revoke, append([]string{"devices", "--data-dir", profile}, revoke[1:]...))
			check(home, []string{"share", "--relay", "auto"}, []string{"share", "--data-dir", profile, "--relay", "auto"})
			check("", []string{"share", "--help"}, []string{"share", "--help"})
			override := []string{"share", "--relay", "direct", "--data-dir", "/custom profile"}
			check("", override, override)
			check(home, []string{"link", "012345"}, []string{"link", "--data-dir", profile, "012345"})
			for _, command := range []string{"submit", "wait"} {
				cmd := exec.CommandContext(t.Context(), launcher, command)
				cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin"}
				if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "Unknown command") {
					t.Fatalf("obsolete command %s reached the Host: %q, %v", command, out, err)
				}
			}
			check(home, nil, []string{"menu", "--data-dir", profile})
		})
	}
}
