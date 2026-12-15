// Package identity defines build-owned application identity and release inputs.
package identity

import (
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// FrameworkVersion identifies the Harness capabilities available to packages,
// independently of the embedding product's published release version.
const FrameworkVersion = "0.3.0"

const (
	OfficialVersion        = "0.2.13"
	HarnessProfile         = "~/.sailry-harness"
	SourceProfile          = "~/.sailry-go"
	InstalledProfile       = "~/.sailry"
	OfficialRepository     = "sailry/sailry-harness"
	OfficialReleases       = "https://api.github.com/repos/" + OfficialRepository + "/releases"
	OfficialDownloads      = "https://github.com/" + OfficialRepository + "/releases/download"
	OfficialWebsite        = "https://sailry.dev"
	OfficialFeedback       = "https://github.com/" + OfficialRepository + "/issues"
	OfficialHostProfile    = "." + officialHostName + "-host"
	OfficialHostVersionTag = "Sailry Host "
)

//go:embed update-public-keys.txt
var officialUpdateKeys string

type DesktopPackage struct {
	Name       string // Bundle directory and release archive prefix.
	ID         string // Native bundle identifier.
	Executable string // Executable basename, without a Windows extension.
}

type DesktopRelease struct {
	Package       DesktopPackage
	Source        string
	Downloads     string
	GitHubMirrors string // Optional space-separated hosts for public release archives only.
	PublicKeys    string // Base64 Ed25519 public keys selected at build time.
}

type Desktop struct {
	ID   string
	Name string
	// LocalizedNames maps normalized locale tags (for example "zh-CN",
	// "zh-TW", "en") to localized product display names. Empty falls back
	// to Name.
	LocalizedNames map[string]string
	// WelcomeLogo is the new session page's logo as SVG source; empty
	// shows Sailry's ribbon.
	WelcomeLogo []byte
	// HideBranding suppresses the built-in welcome marks and conversation
	// export footer. Native menus and dialogs still identify the application.
	HideBranding   bool
	Release        DesktopRelease
	Version        string
	DefaultProfile string
	LegacyProfile  string // Optional previous profile adopted on a default Node startup only.
	DefaultEntry   string
	HostRelease    HostRelease
	Website        string
	Feedback       string
}

// DefaultDesktop is the source-built Harness application without binary feeds.
func DefaultDesktop() Desktop {
	return Desktop{
		Release: DesktopRelease{
			Package: DesktopPackage{Name: "Sailry", ID: "ai.sailry.desktop", Executable: "sailry-desktop"},
		},
		ID: "harness", Name: "Sailry", Version: OfficialVersion, DefaultProfile: HarnessProfile, DefaultEntry: "page:conversation",
		Website: OfficialWebsite, Feedback: OfficialFeedback,
	}
}

// OfficialDesktop retains the historical release inputs for explicit tooling.
func OfficialDesktop() Desktop {
	product := DefaultDesktop()
	product.Release.Source, product.Release.Downloads, product.Release.PublicKeys = OfficialReleases, OfficialDownloads, officialUpdateKeys
	return product
}

// NameForLocale returns the localized product display name for lang, falling
// back to Name and then Release.Package.Name.
func (product Desktop) NameForLocale(lang string) string {
	if len(product.LocalizedNames) > 0 {
		if raw := strings.TrimSpace(lang); raw != "" {
			if name := strings.TrimSpace(product.LocalizedNames[raw]); name != "" {
				return name
			}
			norm := normalizeLocaleTag(raw)
			if norm != "" {
				if name := strings.TrimSpace(product.LocalizedNames[norm]); name != "" {
					return name
				}
			}
			for k, v := range product.LocalizedNames {
				if strings.TrimSpace(v) == "" {
					continue
				}
				if strings.EqualFold(strings.TrimSpace(k), raw) || (norm != "" && strings.EqualFold(normalizeLocaleTag(k), norm)) {
					return strings.TrimSpace(v)
				}
			}
		}
	}
	if s := strings.TrimSpace(product.Name); s != "" {
		return s
	}
	return strings.TrimSpace(product.Release.Package.Name)
}

func normalizeLocaleTag(tag string) string {
	normalized := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(tag)), "_", "-")
	normalized, _, _ = strings.Cut(normalized, ".")
	if normalized == "" {
		return ""
	}
	parts := strings.Split(normalized, "-")
	switch parts[0] {
	case "zh":
		hasHans := false
		for _, p := range parts[1:] {
			if p == "hans" {
				hasHans = true
			}
		}
		for _, p := range parts[1:] {
			if p == "hant" || (!hasHans && (p == "tw" || p == "hk" || p == "mo")) {
				return "zh-TW"
			}
		}
		return "zh-CN"
	case "pt":
		for _, p := range parts[1:] {
			if p == "br" {
				return "pt-BR"
			}
		}
	}
	return parts[0]
}

// DataDir resolves the default profile or an explicit command-line override.
func (product Desktop) DataDir(override string) (string, error) {
	if override != "" {
		return filepath.Abs(override)
	}
	return ResolveProfile(product.DefaultProfile)
}

func ResolveProfile(location string) (string, error) {
	if filepath.IsAbs(location) {
		return location, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("user home directory is unavailable; specify --data-dir: %w", err)
	}
	return profileFromHome(location, home)
}

func profileFromHome(location, home string) (string, error) {
	if !filepath.IsAbs(home) {
		return "", errors.New("user home directory is unavailable; specify --data-dir")
	}
	if !strings.HasPrefix(location, "~/") {
		return "", errors.New("default data directory must be absolute or home-relative; specify --data-dir")
	}
	return filepath.Join(home, filepath.FromSlash(strings.TrimPrefix(location, "~/"))), nil
}
