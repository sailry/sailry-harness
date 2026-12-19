//go:build linux || darwin

package host

import (
	"context"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/sailry/sailry-harness/internal/identity"
	"github.com/sailry/sailry-harness/internal/link"
)

func localSelfUpdate() selfUpdate {
	home, err := os.UserHomeDir()
	if err != nil || os.Getuid() != os.Geteuid() || os.Getuid() <= 0 {
		return selfUpdate{}
	}
	account, err := user.Current()
	if err != nil || account.HomeDir != home || account.Uid != strconv.Itoa(os.Getuid()) {
		return selfUpdate{}
	}
	executable, err := os.Executable()
	if err != nil {
		return selfUpdate{}
	}
	if runtime.GOOS == "linux" {
		// os.Executable strips the deleted suffix of a replaced executable.
		running, err := os.Stat("/proc/self/exe")
		installed, statErr := os.Stat(executable)
		if err != nil || statErr != nil || !os.SameFile(running, installed) {
			return selfUpdate{}
		}
		if _, err := exec.LookPath("/usr/bin/systemd-run"); err != nil {
			return selfUpdate{}
		}
	}
	return selfUpdate{
		version: link.CurrentProductVersion(), platform: runtime.GOOS, arch: runtime.GOARCH,
		home: home, executable: executable, uid: os.Getuid(), pid: os.Getpid(), args: os.Args[1:],
		run: func(ctx context.Context, path string, args ...string) ([]byte, error) {
			cmd := exec.CommandContext(ctx, path, args...)
			cmd.Dir = home
			return cmd.Output()
		},
	}
}

func (u selfUpdate) unit(pkg identity.HostPackage) string {
	if u.platform == "darwin" {
		return filepath.Join(u.home, "Library/LaunchAgents", pkg.LaunchAgent()+".plist")
	}
	return filepath.Join(u.home, ".config/systemd/user", pkg.Binary()+".service")
}

func (u selfUpdate) owned(path string, kind os.FileMode, executable bool) bool {
	canonical, err := filepath.EvalSymlinks(path)
	if err != nil || canonical != path {
		return false
	}
	info, err := os.Lstat(path)
	if err != nil || info.Mode().Type() != kind || info.Mode().Perm()&0022 != 0 || executable && info.Mode().Perm()&0100 == 0 {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(stat.Uid) == u.uid
}

func (u selfUpdate) installed(pkg identity.HostPackage) bool {
	if u.platform != "linux" && u.platform != "darwin" || u.arch != "amd64" && u.arch != "arm64" || u.pid <= 0 || !filepath.IsAbs(u.home) {
		return false
	}
	root := filepath.Join(u.home, ".local/lib", pkg.Name())
	profile := filepath.Join(u.home, pkg.Profile())
	if u.executable != filepath.Join(root, pkg.Binary()) || len(u.args) < 3 || u.args[0] != "--data-dir" || u.args[1] != profile || !slices.Contains(u.args[2:], "--bootstrap") {
		return false
	}
	for _, arg := range u.args[2:] {
		if arg == "--data-dir" || strings.HasPrefix(arg, "--data-dir=") {
			return false
		}
	}
	command := filepath.Join(root, pkg.Name())
	bin := filepath.Join(u.home, ".local/bin")
	if actual, err := filepath.EvalSymlinks(bin); err != nil || actual != bin {
		return false
	}
	linkTarget, err := os.Readlink(filepath.Join(bin, pkg.Name()))
	return err == nil && linkTarget == command && u.owned(root, os.ModeDir, true) && u.owned(profile, os.ModeDir, true) &&
		u.owned(u.executable, 0, true) && u.owned(command, 0, true) && u.owned(u.unit(pkg), 0, false)
}

// A unit on disk (or another process running it) is not proof this Host is
// managed. Check the service manager's main PID and loaded definition path.
func (u selfUpdate) managed(ctx context.Context, pkg identity.HostPackage) bool {
	unit, pid := u.unit(pkg), strconv.Itoa(u.pid)
	if u.platform == "linux" {
		out, err := u.run(ctx, "/usr/bin/systemctl", "--user", "show", "--property=MainPID,FragmentPath,ActiveState", filepath.Base(unit))
		lines := strings.Split(string(out), "\n")
		return err == nil && slices.Contains(lines, "MainPID="+pid) && slices.Contains(lines, "FragmentPath="+unit) && slices.Contains(lines, "ActiveState=active")
	}
	out, err := u.run(ctx, "/bin/launchctl", "print", "gui/"+strconv.Itoa(u.uid)+"/"+pkg.LaunchAgent())
	lines := strings.Split(string(out), "\n")
	return err == nil && slices.Contains(lines, "\tpid = "+pid) && slices.Contains(lines, "\tpath = "+unit) && slices.Contains(lines, "\tstate = running")
}

func (u selfUpdate) submit(ctx context.Context, pkg identity.HostPackage, script string) error {
	// Use a separate, product-scoped job: stopping the Host must not kill the
	// installer or its rollback. No environment or argv comes from the peer.
	home, err := shellQuote(u.home)
	if err != nil {
		return err
	}
	script = "export PATH=/usr/bin:/bin:/usr/sbin:/sbin HOME=" + home + "\n" + script
	if u.platform == "linux" {
		// systemd expands $ in ExecStart even inside a single argv element.
		_, err = u.run(ctx, "/usr/bin/systemd-run", "--user", "--collect", "--unit="+pkg.Binary()+"-update.service", "--property=Type=exec", "--", "/bin/sh", "-c", strings.ReplaceAll(script, "$", "$$"))
	} else {
		_, err = u.run(ctx, "/bin/launchctl", "submit", "-l", pkg.LaunchAgent()+".update", "--", "/bin/sh", "-c", script)
	}
	if err != nil {
		if ctx.Err() != nil {
			return unknown("Host update submission could not be confirmed")
		}
		return unavailable("Could not schedule the Host update")
	}
	return nil
}
