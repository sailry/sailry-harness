//go:build linux || darwin

package host

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/sailry/sailry-harness/internal/identity"
	"github.com/sailry/sailry-harness/internal/node/wsl"
)

func selfUpdateFixture(t *testing.T, platform string, release identity.HostRelease) selfUpdate {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(dir, "Host's home")
	pkg := release.Package()
	root := filepath.Join(home, ".local/lib", pkg.Name())
	profile := filepath.Join(home, pkg.Profile())
	u := selfUpdate{
		version: "1.2.3", platform: platform, arch: "arm64", uid: os.Getuid(), pid: 987,
		home: home, executable: filepath.Join(root, pkg.Binary()),
		args: []string{"--data-dir", profile, "--internet", "--bootstrap"},
	}
	unit := filepath.Join(home, ".config/systemd/user", pkg.Binary()+".service")
	if platform == "darwin" {
		u.args = append(u.args, "--tray")
		unit = filepath.Join(home, "Library/LaunchAgents", pkg.LaunchAgent()+".plist")
	}
	for _, path := range []string{root, profile, filepath.Dir(unit), filepath.Join(home, ".local/bin")} {
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	command := filepath.Join(root, pkg.Name())
	for _, file := range []string{u.executable, unit, command} {
		if err := os.WriteFile(file, []byte("fixture"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(command, filepath.Join(home, ".local/bin", pkg.Name())); err != nil {
		t.Fatal(err)
	}
	u.run = func(ctx context.Context, path string, args ...string) ([]byte, error) {
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("unbounded service probe")
		}
		if platform == "linux" && path == "/usr/bin/systemctl" && slices.Equal(args, []string{"--user", "show", "--property=MainPID,FragmentPath,ActiveState", filepath.Base(unit)}) {
			return []byte("ActiveState=active\nMainPID=987\nFragmentPath=" + unit + "\n"), nil
		}
		if platform == "darwin" && path == "/bin/launchctl" && slices.Equal(args, []string{"print", "gui/" + strconv.Itoa(u.uid) + "/" + pkg.LaunchAgent()}) {
			return []byte("\tstate = running\n\tpid = 987\n\tpath = " + unit + "\n"), nil
		}
		t.Fatalf("unexpected service call: %s %q", path, args)
		return nil, nil
	}
	return u
}

func TestSelfUpdateSchedulesRelease(t *testing.T) {
	fork, err := identity.IndependentHost("example/fork", "fixture", "com.example.host")
	if err != nil {
		t.Fatal(err)
	}
	for _, platform := range []string{"linux", "darwin"} {
		for _, release := range []identity.HostRelease{identity.SuccessorHost("example/successor"), fork} {
			pkg := release.Package()
			t.Run(platform+"/"+pkg.Name(), func(t *testing.T) {
				u := selfUpdateFixture(t, platform, release)
				probe := u.run
				var events []string
				u.run = func(ctx context.Context, path string, args ...string) ([]byte, error) {
					if path == "/usr/bin/systemctl" || args[0] == "print" {
						events = append(events, "probe")
						return probe(ctx, path, args...)
					}
					events = append(events, "submit")
					script := args[len(args)-1]
					want := []string{"/bin/launchctl", "submit", "-l", pkg.LaunchAgent() + ".update", "--", "/bin/sh", "-c"}
					if platform == "linux" {
						want = []string{"/usr/bin/systemd-run", "--user", "--collect", "--unit=" + pkg.Binary() + "-update.service", "--property=Type=exec", "--", "/bin/sh", "-c"}
						script = strings.ReplaceAll(script, "$$", "$")
					}
					if !slices.Equal(append([]string{path}, args[:len(args)-1]...), want) {
						t.Fatalf("unexpected submission: %s %q", path, args)
					}
					bootstrap, err := wsl.ReleaseScriptFor(release, "1.10.0", true, nil)
					if err != nil || !strings.HasSuffix(script, "export SAILRY_HOST_EXPECT_CURRENT_VERSION='Sailry Host 1.2.3'\n"+bootstrap) {
						t.Fatalf("missing locked version check or unexpected release bootstrap: %v", err)
					}
					return nil, nil
				}
				checkIdle := func() error {
					events = append(events, "idle")
					return nil
				}
				err := u.start(t.Context(), release, u.version, "1.10.0", checkIdle, func(_ context.Context, source identity.HostRelease) (string, error) {
					if source != release {
						t.Fatal("wrong release source")
					}
					events = append(events, "resolve")
					return "1.10.0", nil
				})
				if err != nil || !slices.Equal(events, []string{"probe", "resolve", "probe", "idle", "submit"}) {
					t.Fatalf("events %v: %v", events, err)
				}
			})
		}
	}
}

func TestSelfUpdateTaskStartsDuringReleaseDiscovery(t *testing.T) {
	release := identity.OfficialHost()
	u := selfUpdateFixture(t, "linux", release) // The fixture fails on any submission.
	busy := errors.New("a task is running")
	running := false
	checks := 0
	checkIdle := func() error {
		checks++
		if running {
			return busy
		}
		return nil
	}
	err := u.start(t.Context(), release, u.version, "2.0.0", checkIdle, func(context.Context, identity.HostRelease) (string, error) {
		running = true
		return "2.0.0", nil
	})
	if err != busy || checks != 1 {
		t.Fatalf("idle checks = %d, error = %v; want one check returning the busy error", checks, err)
	}
}

func TestSelfUpdateSubmissionFailureDoesNotRetry(t *testing.T) {
	release := identity.OfficialHost()
	for _, platform := range []string{"linux", "darwin"} {
		t.Run(platform, func(t *testing.T) {
			u := selfUpdateFixture(t, platform, release)
			probe := u.run
			attempts := 0
			u.run = func(ctx context.Context, path string, args ...string) ([]byte, error) {
				if path == "/usr/bin/systemd-run" || path == "/bin/launchctl" && args[0] == "submit" {
					attempts++
					return nil, errors.New("manager refused job")
				}
				return probe(ctx, path, args...)
			}
			err := u.start(t.Context(), release, u.version, "2.0.0", nil, func(context.Context, identity.HostRelease) (string, error) {
				return "2.0.0", nil
			})
			if err == nil || attempts != 1 {
				t.Fatalf("submission attempts %d: %v", attempts, err)
			}
		})
	}
}

func TestSelfUpdateRejectsUnmanagedHost(t *testing.T) {
	release := identity.OfficialHost()
	for _, platform := range []string{"linux", "darwin"} {
		t.Run(platform, func(t *testing.T) {
			base := selfUpdateFixture(t, platform, release)
			if !base.supported(t.Context(), release) {
				t.Fatal("valid fixture not supported")
			}
			for name, change := range map[string]func(*selfUpdate){
				"windows":       func(u *selfUpdate) { u.platform = "windows" },
				"arch":          func(u *selfUpdate) { u.arch = "386" },
				"desktop":       func(u *selfUpdate) { u.executable = filepath.Join(u.home, "Desktop") },
				"development":   func(u *selfUpdate) { u.version = "1.2.3-dev" },
				"manual":        func(u *selfUpdate) { u.args = nil },
				"other profile": func(u *selfUpdate) { u.args = []string{"--data-dir", u.home, "--bootstrap"} },
				"owner":         func(u *selfUpdate) { u.uid++ },
				"pid":           func(u *selfUpdate) { u.pid = 98 },
				"unit": func(u *selfUpdate) {
					u.run = func(context.Context, string, ...string) ([]byte, error) {
						return []byte("MainPID=987\nActiveState=active\nFragmentPath=/other\n\tpid = 987\n\tstate = running\n\tpath = /other\n"), nil
					}
				},
			} {
				u := base
				change(&u)
				if u.supported(t.Context(), release) {
					t.Errorf("accepted %s", name)
				}
			}
			if err := os.Rename(base.executable, base.executable+".real"); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(base.executable+".real", base.executable); err != nil {
				t.Fatal(err)
			}
			if base.supported(t.Context(), release) {
				t.Fatal("accepted symlinked executable")
			}
		})
	}
}

func TestSelfUpdateRejectsVersionOrSource(t *testing.T) {
	release := identity.OfficialHost()
	u := selfUpdateFixture(t, "linux", release)
	unexpected := func(context.Context, identity.HostRelease) (string, error) {
		t.Fatal("unexpected release discovery")
		return "", nil
	}
	if err := u.start(t.Context(), identity.HostRelease{}, u.version, "2.0.0", nil, unexpected); err == nil {
		t.Fatal("accepted unpublished feed")
	}
	for _, versions := range [][2]string{{"1.2.2", "2.0.0"}, {"1.2.3", "1.2.3"}, {"1.2.3", "1.0.0"}, {"1.2.3", "2.0"}, {"1.2.3", "2.0.0-beta"}, {"1.2.3", "2.0.0+build"}, {"1.2.3", "2.0.0'; exit 1; #"}} {
		if err := u.start(t.Context(), release, versions[0], versions[1], nil, unexpected); err == nil {
			t.Errorf("accepted versions %q", versions)
		}
	}
	for _, latest := range []string{"", "2.0.1", "1.0.0", "https://example.invalid"} {
		err := u.start(t.Context(), release, u.version, "2.0.0", nil, func(context.Context, identity.HostRelease) (string, error) {
			if latest == "" {
				return "", errors.New("offline")
			}
			return latest, nil
		})
		if err == nil {
			t.Errorf("accepted publication %q", latest)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := u.start(ctx, release, u.version, "2.0.0", nil, unexpected); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled: %v", err)
	}
	err := u.start(t.Context(), release, u.version, "2.0.0", nil, func(context.Context, identity.HostRelease) (string, error) {
		if err := os.Remove(u.unit(release.Package())); err != nil {
			t.Fatal(err)
		}
		return "2.0.0", nil
	})
	if err == nil {
		t.Fatal("accepted changed installation")
	}
}
