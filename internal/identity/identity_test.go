package identity

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDesktopProfileSelection(t *testing.T) {
	home := filepath.Join(t.TempDir(), "user")
	if _, err := os.Stat(home); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("fixture home already exists: %v", err)
	}
	official := OfficialDesktop()
	if official.ID != "harness" || official.DefaultProfile != "~/.sailry-harness" {
		t.Fatalf("Harness identity: %+v", official)
	}
	if path, err := profileFromHome(official.DefaultProfile, home); err != nil || path != filepath.Join(home, ".sailry-harness") {
		t.Fatalf("Harness profile: %q, %v", path, err)
	}
	if path, err := profileFromHome(SourceProfile, home); err != nil || path != filepath.Join(home, ".sailry-go") {
		t.Fatalf("shared legacy source profile: %q, %v", path, err)
	}
	if path, err := profileFromHome(InstalledProfile, home); err != nil || path != filepath.Join(home, ".sailry") {
		t.Fatalf("shared legacy release profile: %q, %v", path, err)
	}
	for _, invalidHome := range []string{"", "relative"} {
		if _, err := profileFromHome(official.DefaultProfile, invalidHome); err == nil || !strings.Contains(err.Error(), "--data-dir") {
			t.Fatalf("invalid home accepted: %q, %v", invalidHome, err)
		}
	}
	fork := Desktop{DefaultProfile: filepath.Join(home, ".fixture-desktop"), HostRelease: OfficialHost()}
	if path, err := fork.DataDir(""); err != nil || path != fork.DefaultProfile || !fork.HostRelease.Published() {
		t.Fatalf("fork profile or Host selection: %q, %v", path, err)
	}
	if path, err := fork.DataDir(filepath.Join(home, "override")); err != nil || path != filepath.Join(home, "override") {
		t.Fatalf("explicit profile: %q, %v", path, err)
	}
	if _, err := (Desktop{}).DataDir(""); err == nil || !strings.Contains(err.Error(), "--data-dir") {
		t.Fatalf("missing product profile accepted: %v", err)
	}
	if _, err := os.Stat(home); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("resolving the profile wrote a directory: %v", err)
	}
}

func TestDesktopNameForLocale(t *testing.T) {
	p := Desktop{
		Name: "Sailry Create",
		LocalizedNames: map[string]string{
			"zh-CN": "灵帆",
			"zh-TW": "靈帆",
			"en":    "Sailry Create",
		},
	}
	cases := []struct {
		lang string
		want string
	}{
		{"zh-CN", "灵帆"},
		{"zh-Hans-CN", "灵帆"},
		{"zh", "灵帆"},
		{"zh-TW", "靈帆"},
		{"zh-HK", "靈帆"},
		{"zh-Hant", "靈帆"},
		{"en", "Sailry Create"},
		{"en-US", "Sailry Create"},
		{"ja", "Sailry Create"},
		{"", "Sailry Create"},
	}
	for _, tc := range cases {
		if got := p.NameForLocale(tc.lang); got != tc.want {
			t.Errorf("NameForLocale(%q) = %q, want %q", tc.lang, got, tc.want)
		}
	}
	plain := Desktop{Name: "PlainApp"}
	if got := plain.NameForLocale("zh-CN"); got != "PlainApp" {
		t.Fatalf("plain fallback = %q, want PlainApp", got)
	}
}
