// Package updater checks, downloads, verifies and installs the Desktop's
// signed update-v1 releases. Controller updates never replace or shut down a
// remote execution Host.
package updater

import (
	"crypto/ed25519"
	"net/url"
	"runtime"
	"strings"

	"filippo.io/edwards25519"
	"github.com/Masterminds/semver/v3"
	"github.com/MoeForge/moego/base64"
	"github.com/sailry/sailry-harness/internal/identity"
)

const (
	// Releases and Downloads are the official release source.
	Releases    = identity.OfficialReleases
	Downloads   = identity.OfficialDownloads
	maxManifest = 1024 * 1024
	maxArchive  = 2 * 1024 * 1024 * 1024
)

// Failure is an update failure: its i18n key and the detail for the dialog.
type Failure struct {
	Key    string
	Detail string
	Err    error
}

func (f *Failure) Error() string { return f.Detail }

func (f *Failure) Unwrap() error { return f.Err }

func failure(key, detail string) *Failure { return &Failure{Key: key, Detail: detail} }

func ioFailure(err error) *Failure {
	if err == nil {
		return failure("updates_io_failed", "")
	}
	return &Failure{Key: "updates_io_failed", Detail: err.Error(), Err: err}
}

// asFailure keeps a Failure and files anything else under I/O.
func asFailure(err error) *Failure {
	if f, ok := err.(*Failure); ok {
		return f
	}
	return ioFailure(err)
}

// Channel is the release channel.
type Channel int

const (
	Stable Channel = iota
	Experience
)

// InitialChannel is the channel of a first launch: a prerelease build follows
// Experience.
func InitialChannel(version string) Channel {
	if v, err := semver.StrictNewVersion(version); err == nil && v.Prerelease() != "" {
		return Experience
	}
	return Stable
}

func (c Channel) accepts(version *semver.Version) bool {
	return c == Experience || version.Prerelease() == ""
}

// Config is one check's source, trust and identity of the running build.
type Config struct {
	Source    string
	Downloads string
	Required  string // an exact version a newer Host asks for, or empty
	Channel   Channel
	Keys      []ed25519.PublicKey
	Target    string
	Version   string
	System    string
	Package   identity.DesktopPackage
	local     bool // tests admit plain HTTP on the loopback interface
}

// Target is the release target of this build, empty where updates are
// unsupported.
func Target() string {
	arch := map[string]string{"arm64": "aarch64", "amd64": "x86_64"}[runtime.GOARCH]
	system := map[string]string{"darwin": "apple-darwin", "windows": "pc-windows-msvc"}[runtime.GOOS]
	if arch == "" || system == "" {
		return ""
	}
	return arch + "-" + system
}

// ReleaseConfig is the official configuration for the running version.
func ReleaseConfig(channel Channel, version string) (Config, error) {
	return releaseConfig(identity.OfficialDesktop().Release, channel, version)
}

func releaseConfig(release identity.DesktopRelease, channel Channel, version string) (Config, error) {
	config, err := releaseInputs(release)
	if err != nil {
		return Config{}, err
	}
	system, err := systemVersion()
	if err != nil {
		return Config{}, err
	}
	config.Channel, config.Target, config.Version, config.System = channel, Target(), version, system
	return config, nil
}

func releaseInputs(release identity.DesktopRelease) (Config, error) {
	if release.Package.ID == "" || !packageComponent(release.Package.Name) || !packageComponent(release.Package.Executable) {
		return Config{}, failure("updates_source_unready", "invalid configured desktop package identity")
	}
	keys, err := parseKeys(release.PublicKeys)
	if err != nil {
		return Config{}, err
	}
	config := Config{Source: release.Source, Downloads: release.Downloads, Keys: keys, Package: release.Package}
	for _, address := range []string{config.Source, config.Downloads} {
		if err := config.validateURL(address); err != nil {
			return Config{}, err
		}
	}
	if strings.Contains(config.Downloads, "?") || strings.HasSuffix(config.Downloads, "/") {
		return Config{}, failure("updates_source_unready", "invalid configured release download base")
	}
	return config, nil
}

func (c *Config) packageIdentity() identity.DesktopPackage {
	if c.Package == (identity.DesktopPackage{}) {
		return identity.DefaultDesktop().Release.Package
	}
	return c.Package
}

func packageComponent(value string) bool {
	return safeRelative(value) && strings.IndexFunc(value, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.')
	}) == -1
}

func parseKeys(encoded string) ([]ed25519.PublicKey, error) {
	var keys []ed25519.PublicKey
	for _, value := range strings.FieldsFunc(encoded, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' || r == '\r' }) {
		bytes, err := base64.StdEncoding.DecodeString(value)
		if err != nil {
			return nil, failure("updates_source_unready", "invalid configured update public key")
		}
		if len(bytes) != ed25519.PublicKeySize {
			return nil, failure("updates_source_unready", "update public keys must have 32 bytes")
		}
		point, err := new(edwards25519.Point).SetBytes(bytes)
		if err != nil {
			return nil, failure("updates_source_unready", "invalid configured update public key")
		}
		if new(edwards25519.Point).MultByCofactor(point).Equal(edwards25519.NewIdentityPoint()) == 1 {
			return nil, failure("updates_source_unready", "weak update public key")
		}
		keys = append(keys, ed25519.PublicKey(bytes))
	}
	if len(keys) == 0 {
		return nil, failure("updates_source_unready", "no trusted update public key is configured")
	}
	return keys, nil
}

func (c *Config) validateURL(value string) error {
	u, err := url.Parse(value)
	if err != nil {
		return failure("updates_manifest_invalid", "invalid update URL")
	}
	host := u.Hostname()
	fixture := c.local && u.Scheme == "http" && (host == "127.0.0.1" || host == "::1" || host == "localhost")
	if (u.Scheme != "https" && !fixture) || host == "" || u.User != nil || u.Fragment != "" || strings.Contains(value, "#") {
		return failure("updates_manifest_invalid", "update URLs require HTTPS without credentials or fragments")
	}
	return nil
}
