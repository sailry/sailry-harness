package updater

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/sailry/sailry-harness/internal/identity"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func systemVersion() (string, error) {
	if runtime.GOARCH != "amd64" {
		return "", failure("updates_platform", "no Windows update package is published for this architecture")
	}
	version := windows.RtlGetVersion()
	return fmt.Sprintf("%d.%d.%d", version.MajorVersion, version.MinorVersion, version.BuildNumber), nil
}

func installedBundle(product identity.DesktopPackage) (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", err
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	if !strings.EqualFold(filepath.Base(path), product.Name+".exe") {
		return "", failure("updates_bundle_required", "updates require a packaged Windows application")
	}
	root := filepath.Dir(path)
	metadata, err := readLimited(filepath.Join(root, "build.json"), 1024*1024)
	var packaged build
	if err != nil || json.Unmarshal(metadata, &packaged) != nil || packaged.Version != 1 || packaged.Target != Target() || packaged.ApplicationVersion == "" {
		return "", failure("updates_bundle_required", "the running Windows executable has no matching package metadata")
	}
	return root, nil
}

func exchangeBundles(string, string) error {
	return failure("updates_platform", "Windows replaces application files after the process exits")
}

// Keep the file readable by the verifier and Windows loader, denying writes
// and deletion from verification through process creation.
func lockWindowsPayload(path string) (windows.Handle, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	var handle windows.Handle
	err = retryWindowsFileOp(func() error {
		var openErr error
		handle, openErr = windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
		return openErr
	})
	return handle, err
}

func (s *Service) installWindows(update *staged, config *Config, installed, root string) (bool, error) {
	release := update.selection.Release
	archiveLock, err := lockWindowsPayload(update.archive)
	if err != nil {
		return false, ioFailure(err)
	}
	defer windows.CloseHandle(archiveLock)
	if err := verifyArchive(update.archive, release, config.Keys); err != nil {
		return false, err
	}
	if err := config.validateBundle(filepath.Join(update.directory, "contents", release.Bundle), release); err != nil {
		return false, err
	}
	backup, err := newWindowsBackup(installed, os.MkdirTemp)
	if err != nil {
		return false, ioFailure(err)
	}
	handedOff := false
	defer func() {
		if !handedOff {
			_ = os.RemoveAll(backup)
		}
	}()
	incoming := filepath.Join(backup, "incoming")
	if err := os.Mkdir(incoming, 0o700); err != nil {
		return false, ioFailure(err)
	}
	bundle, err := config.extract(update.archive, release, incoming)
	if err != nil {
		return false, err
	}
	if err := os.Mkdir(filepath.Join(backup, release.Bundle), 0o700); err != nil {
		return false, ioFailure(err)
	}
	// Copy the verified tool outside both trees. Windows keeps a running EXE
	// mapped; the next start may safely delete the entire transaction.
	helper := filepath.Join(root, windowsHelper)
	tmp, err := os.MkdirTemp(root, "helper-")
	if err != nil {
		return false, ioFailure(err)
	}
	defer os.RemoveAll(tmp)
	name := filepath.Join(tmp, windowsHelper)
	if err := retryWindowsFileOp(func() error {
		if err := os.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return copyTree(filepath.Join(bundle, windowsHelper), name)
	}); err != nil {
		return false, err
	}
	if err := retryWindowsFileOp(func() error { return os.Rename(name, helper) }); err != nil {
		return false, ioFailure(err)
	}
	helperLock, err := lockWindowsPayload(helper)
	if err != nil {
		return false, ioFailure(err)
	}
	defer windows.CloseHandle(helperLock)
	if err := verifyWindowsHelper(update.archive, release.Bundle, helper); err != nil {
		return false, err
	}
	plan := windowsInstall{Installed: installed, Backup: backup, Receipt: filepath.Join(root, "receipt.json"), Bundle: release.Bundle,
		Executable: release.Executable, Version: release.Version, ProductID: config.packageIdentity().ID, Arguments: os.Args[1:]}
	planPath, digest, err := prepareWindowsPlan(plan)
	if err != nil {
		return false, ioFailure(err)
	}
	if err := s.options.Stop(); err != nil {
		return true, failure("updates_shutdown_failed", err.Error())
	}
	if err := startWindowsHelper(helper, planPath, digest); err != nil {
		return true, failure("updates_install_failed", err.Error())
	}
	handedOff = true
	return true, nil
}

// Inherit a synchronize-only handle to this exact process. A PID lookup in
// the child would race exit and reuse. The helper inherits the working
// directory as well, preserving any relative paths in the original arguments.
func startWindowsHelper(helper, planPath, digest string) error {
	handle, err := windows.OpenProcess(windows.SYNCHRONIZE, true, uint32(os.Getpid()))
	if err != nil {
		return err
	}
	defer windows.CloseHandle(handle)
	cmd := exec.Command(helper, strconv.FormatUint(uint64(handle), 10), planPath, digest)
	cmd.SysProcAttr = &syscall.SysProcAttr{AdditionalInheritedHandles: []syscall.Handle{syscall.Handle(handle)}}
	if err := cmd.Start(); err != nil {
		return err
	}
	_ = cmd.Process.Release()
	return nil
}

// FinishWindowsInstall runs in the signed package's standalone updater.
func FinishWindowsInstall(args []string) error {
	// Older desktops hand off to the new archive's helper with two arguments.
	var digest string
	if len(args) == 3 && args[2] != "" {
		digest = args[2]
	} else if len(args) != 2 {
		return fmt.Errorf("expected a parent process handle and an installation plan")
	}
	h, err := strconv.ParseUint(args[0], 10, strconv.IntSize)
	if err != nil {
		return err
	}
	handle := windows.Handle(h)
	defer windows.CloseHandle(handle)
	plan, err := readWindowsPlan(args[1], digest)
	if err != nil {
		return err
	}
	logPath := filepath.Join(filepath.Dir(plan.Receipt), "windows-install.log")
	logWindowsUpdate(logPath, "starting Windows update version=%s installed=%q backup=%q", plan.Version, plan.Installed, plan.Backup)
	event, err := windows.WaitForSingleObject(handle, windows.INFINITE)
	if err != nil || event != windows.WAIT_OBJECT_0 {
		logWindowsUpdate(logPath, "wait for desktop process failed: result=%d err=%v", event, err)
		return fmt.Errorf("waiting for the desktop process: result %d, error %v", event, err)
	}
	original := filepath.Join(plan.Backup, plan.Bundle)
	// A crash or power loss after the first file replacement must leave an
	// actionable receipt in the same place checked by the next desktop.
	message := "Windows update interrupted; retained files are at " + original
	uncertain := true
	pending := receipt{Version: 1, Result: "failure", Message: &message, Uncertain: &uncertain, Backup: &plan.Backup}
	executable := filepath.Join(plan.Installed, plan.Executable)
	if err := retryWindowsFileOp(func() error {
		if err := os.Remove(plan.Receipt); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return writeReceipt(plan.Receipt, pending)
	}); err != nil {
		logWindowsUpdate(logPath, "write pending receipt %q failed: %v", plan.Receipt, err)
		return errors.Join(err, relaunch(executable, plan.Arguments))
	}
	err = applyWindowsFiles(filepath.Join(plan.Backup, "incoming", plan.Bundle), plan.Installed, original)
	result := receipt{Version: 1, Result: "success", ApplicationVersion: &plan.Version, Backup: &plan.Backup}
	if err != nil {
		logWindowsUpdate(logPath, "applyWindowsFiles failed: %v", err)
		message = fmt.Sprintf("%s; installation backup retained at %s", err, original)
		var f *Failure
		uncertain = errors.As(err, &f) && f.Key == "updates_install_uncertain"
		result = pending
	} else {
		refreshWindowsRegistration(plan)
	}
	recordErr := replaceWindowsReceipt(plan.Receipt, result)
	if recordErr != nil {
		logWindowsUpdate(logPath, "replaceWindowsReceipt %q failed: %v", plan.Receipt, recordErr)
	}
	launchErr := relaunch(executable, plan.Arguments)
	if launchErr != nil {
		logWindowsUpdate(logPath, "relaunch %q failed: %v", executable, launchErr)
	}
	if launchErr != nil && err == nil && recordErr == nil {
		installed := true
		message = fmt.Sprintf("%s; backup retained at %s", launchErr, original)
		result.Result, result.Message, result.Installed = "failure", &message, &installed
		recordErr = replaceWindowsReceipt(plan.Receipt, result)
		if recordErr != nil {
			logWindowsUpdate(logPath, "replaceWindowsReceipt %q after relaunch error failed: %v", plan.Receipt, recordErr)
		}
	}
	if err == nil && recordErr == nil && launchErr == nil {
		logWindowsUpdate(logPath, "completed Windows update version=%s", plan.Version)
	}
	return errors.Join(err, recordErr, launchErr)
}

func replaceWindowsReceipt(path string, result receipt) error {
	dir, err := os.MkdirTemp(filepath.Dir(path), "result-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	temp := filepath.Join(dir, "receipt.json")
	if err := writeReceipt(temp, result); err != nil {
		return err
	}
	return retryWindowsFileOp(func() error { return os.Rename(temp, path) })
}

func isTransientWindowsFileError(err error) bool {
	var errno syscall.Errno
	if !errors.As(err, &errno) {
		return false
	}
	switch errno {
	case windows.ERROR_ACCESS_DENIED,
		windows.ERROR_SHARING_VIOLATION,
		windows.ERROR_LOCK_VIOLATION:
		return true
	default:
		return false
	}
}

const windowsUpdateLogMaxBytes = 256 * 1024

func logWindowsUpdate(logPath, format string, args ...any) {
	if logPath == "" {
		return
	}
	flags := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if info, err := os.Lstat(logPath); err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return
		}
		if info.Size() >= windowsUpdateLogMaxBytes {
			flags = os.O_CREATE | os.O_WRONLY | os.O_TRUNC
		}
	}
	file, err := os.OpenFile(logPath, flags, 0o600)
	if err != nil {
		return
	}
	msg := strings.NewReplacer("\r", " ", "\n", " ").Replace(fmt.Sprintf(format, args...))
	_, _ = fmt.Fprintf(file, "%s %s\n", time.Now().UTC().Format(time.RFC3339Nano), msg)
	_ = file.Close()
}

// Update an existing per-user NSIS registration only for its exact install
// directory. Portable copies do not register themselves.
func refreshWindowsRegistration(plan windowsInstall) {
	if !packageComponent(plan.ProductID) {
		return
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Uninstall\`+plan.ProductID, registry.QUERY_VALUE|registry.SET_VALUE|registry.WOW64_32KEY)
	if err != nil {
		return
	}
	defer key.Close()
	dir, _, err := key.GetStringValue("InstallLocation")
	if err == nil && strings.EqualFold(filepath.Clean(dir), filepath.Clean(plan.Installed)) {
		_ = key.SetStringValue("DisplayVersion", plan.Version)
	}
}
