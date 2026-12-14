// Package desktop starts a native Desktop with a product-selected assembly.
package desktop

import (
	"github.com/sailry/sailry-harness/internal/desktop/application"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/sdk/kernel"
)

type Options = application.Options

// DemoSeed populates an isolated workspace before its first seeded --demo window.
type DemoSeed = application.DemoSeed

// DemoWorkspace exposes the selected product's demo directories, locale, and local Node.
type DemoWorkspace = application.DemoWorkspace

// DemoSession, DemoTurn, and DemoTaskWork describe synthetic conversation and
// task-work records seeded into an isolated --demo Node profile.
type (
	DemoToolCall = application.DemoToolCall
	DemoSession  = application.DemoSession
	DemoTurn     = application.DemoTurn
	DemoTaskWork = application.DemoTaskWork
)

type WelcomeCard = preferences.WelcomeCard
type Assembly = shell.Assembly
type Module = shell.Module
type Page = shell.Page

// DefaultPage configures the assembly's initial landing page and pins it first
// on the rail when registered as a visible workspace page.
func DefaultPage(page Page) Module {
	return func(a *Assembly) { a.DefaultPage = page }
}

// Assemble collects only the contributions selected by the caller.
func Assemble(modules ...Module) Assembly { return shell.Assemble(modules...) }

// Run owns the native application lifecycle and must run on the main goroutine.
func Run(args []string, options Options) error { return application.Run(args, options) }

// WindowModules starts an isolated service graph for each live window.
// Page and metric bindings can resolve these services from WindowContext.Kit.
func WindowModules(modules ...kernel.Module) Module {
	return func(a *Assembly) { a.WindowModules = append(a.WindowModules, modules...) }
}
