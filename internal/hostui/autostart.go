package hostui

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/sailry/sailry-harness/internal/identity"
)

// WindowsRunStore abstracts HKCU\Software\Microsoft\Windows\CurrentVersion\Run
// so Windows autostart logic can be unit-tested on every OS.
type WindowsRunStore interface {
	Get(name string) (string, bool, error)
	Set(name, value string) error
	Delete(name string) error
}

// AutostartConfig configures login autostart management for a standalone Host.
type AutostartConfig struct {
	GOOS            string
	HomeDir         string
	ConfigHome      string
	Executable      string
	Profile         string
	ExplicitProfile bool
	Product         identity.Desktop
	WindowsRun      WindowsRunStore
}

// Autostart inspects and toggles OS login startup for the standalone Host.
type Autostart struct {
	cfg AutostartConfig
}

// NewAutostart constructs an Autostart manager using OS defaults for omitted fields.
func NewAutostart(cfg AutostartConfig) *Autostart {
	if cfg.GOOS == "" {
		cfg.GOOS = runtime.GOOS
	}
	if cfg.HomeDir == "" {
		cfg.HomeDir, _ = os.UserHomeDir()
	}
	if cfg.ConfigHome == "" && cfg.GOOS == "linux" {
		cfg.ConfigHome = os.Getenv("XDG_CONFIG_HOME")
	}
	if cfg.Executable == "" {
		cfg.Executable, _ = os.Executable()
	}
	if cfg.WindowsRun == nil && cfg.GOOS == "windows" {
		cfg.WindowsRun = defaultWindowsRunStore()
	}
	return &Autostart{cfg: cfg}
}

// Enabled reports whether standalone Host launch-at-login (or an active managed
// user Host service from service.sh) is enabled.
func (a *Autostart) Enabled() bool {
	if a == nil {
		return false
	}
	switch a.cfg.GOOS {
	case "darwin":
		return a.darwinEnabled()
	case "windows":
		return a.windowsEnabled()
	case "linux":
		return a.linuxEnabled()
	default:
		return false
	}
}

// SetEnabled enables or disables login startup for the standalone Host.
func (a *Autostart) SetEnabled(enable bool) error {
	if a == nil {
		return errors.New("autostart is unavailable")
	}
	switch a.cfg.GOOS {
	case "darwin":
		return a.setDarwinEnabled(enable)
	case "windows":
		return a.setWindowsEnabled(enable)
	case "linux":
		return a.setLinuxEnabled(enable)
	default:
		return errors.ErrUnsupported
	}
}

func (a *Autostart) serviceArguments() []string {
	args := []string{a.cfg.Executable, "serve"}
	if a.cfg.ExplicitProfile && a.cfg.Profile != "" {
		args = append(args, "--data-dir", a.cfg.Profile)
	}
	args = append(args, "--internet", "--tray")
	return args
}

func hostSlug(product identity.Desktop) string {
	raw := strings.ToLower(strings.TrimSpace(product.ID))
	if raw == "" || raw == "harness" {
		raw = product.HostRelease.Package().Name()
	}
	var out strings.Builder
	for _, r := range raw {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' {
			out.WriteRune(r)
		} else if r == '_' || r == '.' || r == ' ' {
			out.WriteByte('-')
		}
	}
	cleaned := strings.Trim(out.String(), "-")
	if cleaned == "" {
		return "sailry"
	}
	return cleaned
}

func darwinAutostartLabel(product identity.Desktop) string {
	managed := product.HostRelease.Package().LaunchAgent()
	base := strings.TrimSpace(product.Release.Package.ID)
	if base != "" {
		trimmed := strings.TrimSuffix(base, ".desktop")
		candidate := trimmed + ".host"
		if candidate != managed {
			return candidate
		}
		return base + ".host"
	}
	slug := hostSlug(product)
	candidate := "ai.sailry." + slug + ".host"
	if candidate == managed {
		return managed + ".tray"
	}
	return candidate
}

func (a *Autostart) darwinPaths() (standalonePath, managedPath string, label string, ok bool) {
	if a.cfg.HomeDir == "" {
		return "", "", "", false
	}
	agentsDir := filepath.Join(a.cfg.HomeDir, "Library", "LaunchAgents")
	label = darwinAutostartLabel(a.cfg.Product)
	managed := a.cfg.Product.HostRelease.Package().LaunchAgent()
	return filepath.Join(agentsDir, label+".plist"), filepath.Join(agentsDir, managed+".plist"), label, true
}

var runAtLoadPattern = regexp.MustCompile(`(?s)<key>\s*RunAtLoad\s*</key>\s*<(true|false)\s*/>`)

func plistRunAtLoad(data []byte) bool {
	match := runAtLoadPattern.FindSubmatch(data)
	if len(match) == 2 {
		return string(match[1]) == "true"
	}
	// A LaunchAgent plist present without an explicit false flag is treated as active.
	return len(bytes.TrimSpace(data)) > 0
}

func (a *Autostart) darwinEnabled() bool {
	standalone, managed, _, ok := a.darwinPaths()
	if !ok {
		return false
	}
	if data, err := os.ReadFile(standalone); err == nil && plistRunAtLoad(data) {
		return true
	}
	if data, err := os.ReadFile(managed); err == nil && plistRunAtLoad(data) {
		return true
	}
	return false
}

func (a *Autostart) setDarwinEnabled(enable bool) error {
	standalone, managed, label, ok := a.darwinPaths()
	if !ok || a.cfg.Executable == "" {
		return errors.New("macOS LaunchAgents path is unavailable")
	}
	if enable {
		if a.darwinEnabled() {
			return nil
		}
		if data, err := os.ReadFile(managed); err == nil && runAtLoadPattern.Match(data) {
			updated := runAtLoadPattern.ReplaceAll(data, []byte("<key>RunAtLoad</key>\n\t<true/>"))
			return writeFileAtomic(managed, updated, 0o600)
		}
		if err := os.MkdirAll(filepath.Dir(standalone), 0o755); err != nil {
			return err
		}
		plist := renderDarwinPlist(label, a.serviceArguments(), a.cfg.Profile)
		return writeFileAtomic(standalone, []byte(plist), 0o600)
	}
	if err := os.Remove(standalone); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if data, err := os.ReadFile(managed); err == nil && plistRunAtLoad(data) {
		if runAtLoadPattern.Match(data) {
			updated := runAtLoadPattern.ReplaceAll(data, []byte("<key>RunAtLoad</key>\n\t<false/>"))
			return writeFileAtomic(managed, updated, 0o600)
		}
	}
	return nil
}

func renderDarwinPlist(label string, args []string, profile string) string {
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n")
	b.WriteString(`<plist version="1.0">` + "\n<dict>\n")
	b.WriteString("\t<key>Label</key>\n\t<string>" + xmlEscape(label) + "</string>\n")
	b.WriteString("\t<key>ProgramArguments</key>\n\t<array>\n")
	for _, arg := range args {
		b.WriteString("\t\t<string>" + xmlEscape(arg) + "</string>\n")
	}
	b.WriteString("\t</array>\n")
	b.WriteString("\t<key>RunAtLoad</key>\n\t<true/>\n")
	b.WriteString("\t<key>ProcessType</key>\n\t<string>Interactive</string>\n")
	if profile != "" {
		b.WriteString("\t<key>StandardOutPath</key>\n\t<string>" + xmlEscape(filepath.Join(profile, "host.stdout.log")) + "</string>\n")
		b.WriteString("\t<key>StandardErrorPath</key>\n\t<string>" + xmlEscape(filepath.Join(profile, "host.stderr.log")) + "</string>\n")
	}
	b.WriteString("</dict>\n</plist>\n")
	return b.String()
}

func xmlEscape(value string) string {
	replacer := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		`"`, "&quot;",
		"'", "&apos;",
	)
	return replacer.Replace(value)
}

func (a *Autostart) windowsValueName() string {
	return hostSlug(a.cfg.Product) + "-host"
}

func (a *Autostart) windowsCommandLine() string {
	args := a.serviceArguments()
	quoted := make([]string, 0, len(args))
	for _, arg := range args {
		quoted = append(quoted, quoteWindowsArg(arg))
	}
	return strings.Join(quoted, " ")
}

func quoteWindowsArg(arg string) string {
	if arg != "" && !strings.ContainsAny(arg, " \t\"") {
		return arg
	}
	return `"` + strings.ReplaceAll(arg, `"`, `\"`) + `"`
}

func (a *Autostart) windowsEnabled() bool {
	if a.cfg.WindowsRun == nil {
		return false
	}
	val, ok, err := a.cfg.WindowsRun.Get(a.windowsValueName())
	return err == nil && ok && strings.TrimSpace(val) != ""
}

func (a *Autostart) setWindowsEnabled(enable bool) error {
	if a.cfg.WindowsRun == nil || a.cfg.Executable == "" {
		return errors.New("Windows Run registry store is unavailable")
	}
	name := a.windowsValueName()
	if enable {
		return a.cfg.WindowsRun.Set(name, a.windowsCommandLine())
	}
	return a.cfg.WindowsRun.Delete(name)
}

func (a *Autostart) linuxConfigDir() string {
	if a.cfg.ConfigHome != "" {
		return a.cfg.ConfigHome
	}
	if a.cfg.HomeDir != "" {
		return filepath.Join(a.cfg.HomeDir, ".config")
	}
	return ""
}

func (a *Autostart) linuxPaths() (desktopFile, systemdWantsUnit string, ok bool) {
	configDir := a.linuxConfigDir()
	if configDir == "" {
		return "", "", false
	}
	slug := hostSlug(a.cfg.Product)
	serviceName := a.cfg.Product.HostRelease.Package().Binary() + ".service"
	return filepath.Join(configDir, "autostart", slug+"-host.desktop"),
		filepath.Join(configDir, "systemd", "user", "default.target.wants", serviceName),
		true
}

func (a *Autostart) linuxEnabled() bool {
	desktop, wants, ok := a.linuxPaths()
	if !ok {
		return false
	}
	if data, err := os.ReadFile(desktop); err == nil {
		text := string(data)
		if strings.Contains(text, "Hidden=true") || strings.Contains(text, "X-GNOME-Autostart-enabled=false") {
			return false
		}
		return true
	}
	if _, err := os.Stat(wants); err == nil {
		return true
	}
	return false
}

func (a *Autostart) setLinuxEnabled(enable bool) error {
	desktop, _, ok := a.linuxPaths()
	if !ok || a.cfg.Executable == "" {
		return errors.New("Linux autostart path is unavailable")
	}
	if !enable {
		if err := os.Remove(desktop); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(desktop), 0o755); err != nil {
		return err
	}
	args := a.serviceArguments()
	quoted := make([]string, 0, len(args))
	for _, arg := range args {
		quoted = append(quoted, fmt.Sprintf("%q", arg))
	}
	content := strings.Join([]string{
		"[Desktop Entry]",
		"Type=Application",
		"Version=1.0",
		"Name=" + DisplayName(a.cfg.Product),
		"Exec=" + strings.Join(quoted, " "),
		"Terminal=false",
		"StartupNotify=false",
		"X-GNOME-Autostart-enabled=true",
		"",
	}, "\n")
	return writeFileAtomic(desktop, []byte(content), 0o600)
}

func writeFileAtomic(path string, content []byte, mode os.FileMode) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".autostart-*")
	if err != nil {
		return err
	}
	tmp := file.Name()
	defer os.Remove(tmp)
	if err := file.Chmod(mode); err != nil {
		_ = file.Close()
		return err
	}
	if _, err := file.Write(content); err != nil {
		_ = file.Close()
		return err
	}
	if err := errors.Join(file.Sync(), file.Close()); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
