package externalbrowser

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const (
	cdpTCPProbeTimeout  = 150 * time.Millisecond
	cdpHTTPProbeTimeout = 250 * time.Millisecond
	cdpActivePortMax    = 4096
)

func devToolsActivePortCandidates() []string {
	switch runtime.GOOS {
	case "darwin":
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return nil
		}
		base := filepath.Join(home, "Library", "Application Support")
		return []string{
			filepath.Join(base, "Google", "Chrome", "DevToolsActivePort"),
			filepath.Join(base, "Google", "Chrome Canary", "DevToolsActivePort"),
			filepath.Join(base, "Microsoft Edge", "DevToolsActivePort"),
			filepath.Join(base, "BraveSoftware", "Brave-Browser", "DevToolsActivePort"),
			filepath.Join(base, "Arc", "User Data", "DevToolsActivePort"),
			filepath.Join(base, "Chromium", "DevToolsActivePort"),
		}
	case "windows":
		localAppData := os.Getenv("LocalAppData")
		if localAppData == "" {
			return nil
		}
		return []string{
			filepath.Join(localAppData, "Google", "Chrome", "User Data", "DevToolsActivePort"),
			filepath.Join(localAppData, "Google", "Chrome SxS", "User Data", "DevToolsActivePort"),
			filepath.Join(localAppData, "Microsoft", "Edge", "User Data", "DevToolsActivePort"),
			filepath.Join(localAppData, "BraveSoftware", "Brave-Browser", "User Data", "DevToolsActivePort"),
			filepath.Join(localAppData, "Chromium", "User Data", "DevToolsActivePort"),
		}
	default:
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return nil
		}
		base := filepath.Join(home, ".config")
		return []string{
			filepath.Join(base, "google-chrome", "DevToolsActivePort"),
			filepath.Join(base, "microsoft-edge", "DevToolsActivePort"),
			filepath.Join(base, "BraveSoftware", "Brave-Browser", "DevToolsActivePort"),
			filepath.Join(base, "chromium", "DevToolsActivePort"),
		}
	}
}

func parseDevToolsActivePort(raw string) (int, string, bool) {
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	if len(lines) < 2 {
		return 0, "", false
	}
	port, err := strconv.Atoi(strings.TrimSpace(lines[0]))
	if err != nil || port < 1 || port > 65535 {
		return 0, "", false
	}
	wsPath := strings.TrimSpace(lines[1])
	if !strings.HasPrefix(wsPath, "/devtools/browser/") || len(wsPath) <= len("/devtools/browser/") || strings.ContainsAny(wsPath, " \t\r\n") {
		return 0, "", false
	}
	return port, wsPath, true
}

func probeTCP(ctx context.Context, addr string) bool {
	dialer := net.Dialer{Timeout: cdpTCPProbeTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

func probeHTTPVersion(ctx context.Context, endpoint string) string {
	reqCtx, cancel := context.WithTimeout(ctx, cdpHTTPProbeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, strings.TrimRight(endpoint, "/")+"/json/version", nil)
	if err != nil {
		return ""
	}
	client := &http.Client{Timeout: cdpHTTPProbeTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16*1024))
	if err != nil {
		return ""
	}
	var payload struct {
		WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
	}
	if json.Unmarshal(body, &payload) != nil {
		return ""
	}
	wsURL := strings.TrimSpace(payload.WebSocketDebuggerURL)
	if strings.HasPrefix(wsURL, "ws://127.0.0.1:") || strings.HasPrefix(wsURL, "ws://localhost:") {
		return wsURL
	}
	return ""
}

func discoverRunningCDPFrom(ctx context.Context, candidates []string, fallbackHTTP string) string {
	for _, path := range candidates {
		if ctx.Err() != nil {
			return ""
		}
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		raw, readErr := io.ReadAll(io.LimitReader(f, cdpActivePortMax))
		_ = f.Close()
		if readErr != nil {
			continue
		}
		port, wsPath, ok := parseDevToolsActivePort(string(raw))
		if !ok {
			continue
		}
		if probeTCP(ctx, fmt.Sprintf("127.0.0.1:%d", port)) {
			return fmt.Sprintf("ws://127.0.0.1:%d%s", port, wsPath)
		}
	}
	if ctx.Err() != nil || fallbackHTTP == "" {
		return ""
	}
	return probeHTTPVersion(ctx, fallbackHTTP)
}

func discoverRunningCDP(ctx context.Context) string {
	return discoverRunningCDPFrom(ctx, devToolsActivePortCandidates(), "http://127.0.0.1:9222")
}

func shouldUseVisibleWindow(options Options) bool {
	if options.Headless {
		return false
	}
	switch runtime.GOOS {
	case "darwin", "windows":
		return true
	default:
		return os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != ""
	}
}
