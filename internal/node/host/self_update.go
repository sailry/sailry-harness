package host

import (
	"context"
	"time"

	"github.com/sailry/sailry-harness/internal/identity"
	"github.com/sailry/sailry-harness/internal/node/wsl"
	"golang.org/x/mod/semver"
)

type selfUpdate struct {
	version, platform, arch string
	home, executable        string
	uid, pid                int
	args                    []string
	run                     func(context.Context, string, ...string) ([]byte, error)
}

// SelfUpdateSupported checks the running Host locally, without release discovery.
func SelfUpdateSupported(release identity.HostRelease) bool {
	return localSelfUpdate().supported(context.Background(), release)
}

// StartSelfUpdate only confirms submission. The controller must reconnect and
// verify the running version after the installer restarts the Host. The release
// must come from local product configuration. Versions are bare stable SemVer.
func StartSelfUpdate(ctx context.Context, release identity.HostRelease, expectedCurrent, target string) error {
	return StartSelfUpdateChecked(ctx, release, expectedCurrent, target, nil)
}

// StartSelfUpdateChecked runs checkIdle, if provided, after release discovery
// and the last service probe. Its error aborts submission and is returned as is.
func StartSelfUpdateChecked(ctx context.Context, release identity.HostRelease, expectedCurrent, target string, checkIdle func() error) error {
	return localSelfUpdate().start(ctx, release, expectedCurrent, target, checkIdle, wsl.ResolveRelease)
}

func stableHostVersion(version string) bool {
	tag := "v" + version
	return semver.Canonical(tag) == tag && semver.Prerelease(tag) == ""
}

func (u selfUpdate) supported(ctx context.Context, release identity.HostRelease) bool {
	if !release.Published() || !stableHostVersion(u.version) || !u.installed(release.Package()) {
		return false
	}
	probe, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return u.managed(probe, release.Package())
}

func (u selfUpdate) start(ctx context.Context, release identity.HostRelease, expectedCurrent, target string, checkIdle func() error, resolve func(context.Context, identity.HostRelease) (string, error)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if expectedCurrent != u.version || !stableHostVersion(expectedCurrent) || !stableHostVersion(target) || semver.Compare("v"+target, "v"+expectedCurrent) <= 0 {
		return invalid("Host update requires the running version and a newer stable version")
	}
	if !u.supported(ctx, release) {
		return unavailable("Host self-update requires a managed per-user installation")
	}
	// The requested version is an assertion, never the source of installer input.
	published, err := resolve(ctx, release)
	if err != nil {
		return err
	}
	if published != target {
		return unavailable("Published Host version changed; check for updates again")
	}
	script, err := wsl.ReleaseScriptFor(release, published, true, nil)
	if err != nil {
		return err
	}
	// The package installer rechecks this under its shared installation lock.
	script = "export SAILRY_HOST_EXPECT_CURRENT_VERSION='" + officialVersionPrefix + u.version + "'\n" + script
	if err := ctx.Err(); err != nil {
		return err
	}
	if !u.supported(ctx, release) {
		return unavailable("Managed Host installation changed during release discovery")
	}
	submit, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if checkIdle != nil {
		if err := checkIdle(); err != nil {
			return err
		}
	}
	return u.submit(submit, release.Package(), script)
}
