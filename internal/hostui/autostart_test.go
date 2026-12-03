package hostui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/identity"
)

type memoryWindowsRunStore struct {
	entries map[string]string
}

func (m *memoryWindowsRunStore) Get(name string) (string, bool, error) {
	v, ok := m.entries[name]
	return v, ok, nil
}

func (m *memoryWindowsRunStore) Set(name, value string) error {
	if m.entries == nil {
		m.entries = map[string]string{}
	}
	m.entries[name] = value
	return nil
}

func (m *memoryWindowsRunStore) Delete(name string) error {
	delete(m.entries, name)
	return nil
}

func TestAutostartDarwinStandaloneAndManagedLaunchAgent(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	product := identity.Desktop{
		ID:   "acme",
		Name: "Acme",
		Release: identity.DesktopRelease{
			Package: identity.DesktopPackage{Name: "Acme", ID: "com.acme.desktop"},
		},
	}
	auto := NewAutostart(AutostartConfig{
		GOOS:       "darwin",
		HomeDir:    home,
		Executable: "/Applications/Acme.app/Contents/MacOS/acme-host",
		Profile:    filepath.Join(home, ".acme"),
		Product:    product,
	})
	if auto.Enabled() {
		t.Fatal("expected autostart disabled initially")
	}
	if err := auto.SetEnabled(true); err != nil {
		t.Fatalf("SetEnabled(true): %v", err)
	}
	if !auto.Enabled() {
		t.Fatal("expected autostart enabled after SetEnabled(true)")
	}
	plistPath := filepath.Join(home, "Library", "LaunchAgents", "com.acme.host.plist")
	content, err := os.ReadFile(plistPath)
	if err != nil {
		t.Fatalf("missing standalone LaunchAgent plist: %v", err)
	}
	if !strings.Contains(string(content), "<string>--tray</string>") || !strings.Contains(string(content), "<string>com.acme.host</string>") {
		t.Fatalf("unexpected plist content: %s", content)
	}
	if err := auto.SetEnabled(false); err != nil {
		t.Fatalf("SetEnabled(false): %v", err)
	}
	if auto.Enabled() {
		t.Fatal("expected autostart disabled after SetEnabled(false)")
	}

	// Verify detection of service.sh's ai.sailry.host.plist when already installed.
	managedPath := filepath.Join(home, "Library", "LaunchAgents", "ai.sailry.host.plist")
	managedPlist := `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
	<key>Label</key><string>ai.sailry.host</string>
	<key>RunAtLoad</key><true/>
</dict></plist>`
	if err := os.WriteFile(managedPath, []byte(managedPlist), 0o600); err != nil {
		t.Fatal(err)
	}
	if !auto.Enabled() {
		t.Fatal("expected service.sh LaunchAgent ai.sailry.host.plist to be detected as enabled")
	}
	if err := auto.SetEnabled(false); err != nil {
		t.Fatalf("SetEnabled(false) on managed plist: %v", err)
	}
	if auto.Enabled() {
		t.Fatal("expected managed plist RunAtLoad=false to report disabled")
	}
	if err := auto.SetEnabled(true); err != nil {
		t.Fatalf("SetEnabled(true) on managed plist: %v", err)
	}
	if !auto.Enabled() {
		t.Fatal("expected managed plist RunAtLoad=true after re-enable")
	}
}

func TestAutostartWindowsRunRegistry(t *testing.T) {
	t.Parallel()
	store := &memoryWindowsRunStore{}
	auto := NewAutostart(AutostartConfig{
		GOOS:            "windows",
		Executable:      `C:\Program Files\Sailry\sailry-host.exe`,
		Profile:         `C:\Users\Alice\.sailry`,
		ExplicitProfile: true,
		Product:         identity.DefaultDesktop(),
		WindowsRun:      store,
	})
	if auto.Enabled() {
		t.Fatal("expected Windows autostart disabled initially")
	}
	if err := auto.SetEnabled(true); err != nil {
		t.Fatalf("SetEnabled(true): %v", err)
	}
	if !auto.Enabled() {
		t.Fatal("expected Windows autostart enabled")
	}
	cmd, ok, _ := store.Get("sailry-host")
	if !ok || !strings.Contains(cmd, `"C:\Program Files\Sailry\sailry-host.exe" serve --data-dir C:\Users\Alice\.sailry --internet --tray`) {
		t.Fatalf("unexpected Windows Run command: %q", cmd)
	}
	if err := auto.SetEnabled(false); err != nil {
		t.Fatalf("SetEnabled(false): %v", err)
	}
	if auto.Enabled() {
		t.Fatal("expected Windows autostart disabled after Delete")
	}
}

func TestAutostartLinuxXDGAndSystemdDetection(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	configHome := filepath.Join(home, ".config")
	auto := NewAutostart(AutostartConfig{
		GOOS:       "linux",
		HomeDir:    home,
		ConfigHome: configHome,
		Executable: "/usr/local/bin/sailry-host",
		Product:    identity.DefaultDesktop(),
	})
	if auto.Enabled() {
		t.Fatal("expected Linux autostart disabled initially")
	}
	if err := auto.SetEnabled(true); err != nil {
		t.Fatalf("SetEnabled(true): %v", err)
	}
	if !auto.Enabled() {
		t.Fatal("expected Linux autostart enabled")
	}
	desktopPath := filepath.Join(configHome, "autostart", "sailry-host.desktop")
	body, err := os.ReadFile(desktopPath)
	if err != nil || !strings.Contains(string(body), `Exec="/usr/local/bin/sailry-host" "serve" "--internet" "--tray"`) {
		t.Fatalf("unexpected Linux desktop entry: %q, %v", body, err)
	}
	if err := auto.SetEnabled(false); err != nil {
		t.Fatalf("SetEnabled(false): %v", err)
	}
	if auto.Enabled() {
		t.Fatal("expected Linux autostart disabled after removal")
	}

	// Verify user systemd unit symlink detection.
	wantsUnit := filepath.Join(configHome, "systemd", "user", "default.target.wants", "sailry-host.service")
	if err := os.MkdirAll(filepath.Dir(wantsUnit), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(wantsUnit, []byte("[Unit]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !auto.Enabled() {
		t.Fatal("expected enabled user systemd service to be detected")
	}
}
