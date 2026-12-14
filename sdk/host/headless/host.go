// Package headless runs the Host CLI without linking its graphical tray.
// The host still owns the native Node, profile and peer transport.
// Applications must also select modules without graphical dependencies.
package headless

import (
	"context"

	"github.com/sailry/sailry-harness/internal/hostctl"
)

type Options = hostctl.Options

// Run owns process signals. Use serve to start the service.
func Run(args []string, options Options) (int, error) {
	return hostctl.Run(args, options, nil)
}

// RunContext leaves signal handling to the embedding application.
func RunContext(ctx context.Context, args []string, options Options) (int, error) {
	return hostctl.RunHeadlessContext(ctx, args, options)
}
