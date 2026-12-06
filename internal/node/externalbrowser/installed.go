package externalbrowser

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"github.com/sailry/sailry-harness/internal/protocol"
)

// Installed finds a supported Chromium-based browser installed on this host,
// preferring Google Chrome, or returns "". Nothing is ever downloaded.
func Installed() string {
	var candidates []string
	switch runtime.GOOS {
	case "darwin":
		for _, root := range []string{"/Applications", filepath.Join(os.Getenv("HOME"), "Applications")} {
			candidates = append(candidates,
				filepath.Join(root, "Google Chrome.app/Contents/MacOS/Google Chrome"),
				filepath.Join(root, "Google Chrome Canary.app/Contents/MacOS/Google Chrome Canary"),
				filepath.Join(root, "Microsoft Edge.app/Contents/MacOS/Microsoft Edge"),
				filepath.Join(root, "Brave Browser.app/Contents/MacOS/Brave Browser"),
				filepath.Join(root, "Arc.app/Contents/MacOS/Arc"),
				filepath.Join(root, "Chromium.app/Contents/MacOS/Chromium"))
		}
	case "windows":
		for _, root := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("LocalAppData")} {
			if root != "" {
				candidates = append(candidates,
					filepath.Join(root, `Google\Chrome\Application\chrome.exe`),
					filepath.Join(root, `Google\Chrome SxS\Application\chrome.exe`),
					filepath.Join(root, `Microsoft\Edge\Application\msedge.exe`),
					filepath.Join(root, `BraveSoftware\Brave-Browser\Application\brave.exe`),
					filepath.Join(root, `Chromium\Application\chrome.exe`))
			}
		}
	default:
		for _, name := range []string{
			"google-chrome", "google-chrome-stable",
			"microsoft-edge", "microsoft-edge-stable",
			"brave-browser",
			"chromium", "chromium-browser",
		} {
			if found, err := exec.LookPath(name); err == nil {
				return found
			}
		}
		candidates = append(candidates, "/snap/bin/chromium")
	}
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() {
			return candidate
		}
	}
	return ""
}

// Browser resolves the browser a session uses: either an installed browser
// binary or a running local browser exposing CDP remote debugging. Without
// either, every call fails at once with the same fault.
func (browsers *Browsers) Browser() (string, error) {
	if browsers.options.Profile == "" {
		return "", unavailable("external browser is unavailable on the execution Node")
	}
	if found := browsers.find(); found != "" {
		return found, nil
	}
	if !browsers.options.DisableAttach && browsers.discover != nil {
		probeCtx, cancel := context.WithTimeout(browsers.ctx, 300*time.Millisecond)
		wsURL := browsers.discover(probeCtx)
		cancel()
		if wsURL != "" {
			return wsURL, nil
		}
	}
	return "", fault(protocol.ErrorCodeNotConfigured, "no supported browser is installed on the execution Node; install Google Chrome, Microsoft Edge, Brave, Arc or Chromium")
}
