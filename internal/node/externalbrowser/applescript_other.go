//go:build !darwin

package externalbrowser

import (
	"context"

	"github.com/jonboulle/clockwork"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type appleScriptSession struct{}

func probeAppleScriptBrowser(context.Context) string { return "" }

func startAppleScriptSession(context.Context, string, clockwork.Clock) (*appleScriptSession, error) {
	return nil, unavailable("AppleScript browser control is only available on macOS")
}

func (*appleScriptSession) execute(context.Context, protocol.ExternalBrowserAction, map[string]any) (map[string]any, error) {
	return nil, unavailable("AppleScript browser control is only available on macOS")
}

func (*appleScriptSession) close() {}
