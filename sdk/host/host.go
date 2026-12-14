// Package host runs a product-owned Host assembly through the shared Host CLI.
package host

import (
	"context"

	"github.com/sailry/sailry-harness/internal/hostctl"
	"github.com/sailry/sailry-harness/internal/hostui"
	"github.com/sailry/sailry-harness/internal/identity"
	"github.com/sailry/sailry-harness/internal/node"
)

type Options = hostctl.Options

// Run owns process signals and returns the CLI exit code after Host shutdown.
func Run(args []string, options Options) (int, error) {
	return hostctl.Run(args, options, &hostctl.Tray{
		Available: hostui.Available, Supported: hostui.Supported,
		Run: func(ctx context.Context, id identity.Desktop, profile string, explicit bool, n *node.Node) error {
			return hostui.Run(ctx, hostui.Options{Identity: id, Profile: profile, ExplicitProfile: explicit, Node: n})
		},
	})
}

// RunContext uses the caller's context without installing signal handlers.
func RunContext(ctx context.Context, args []string, options Options) (int, error) {
	return hostctl.RunContext(ctx, args, options)
}
