package desktop

import (
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

type (
	WelcomeTarget          = shell.WelcomeTarget
	WelcomeStarter         = shell.WelcomeStarter
	WelcomeContext         = shell.WelcomeContext
	WelcomeRenderer        = shell.WelcomeRenderer
	WelcomeModalContext    = shell.WelcomeModalContext
	WelcomeModalRenderer   = shell.WelcomeModalRenderer
	RailSlotContext        = shell.RailSlotContext
	RailBottomSlot         = shell.RailBottomSlot
	ThemeSourceSpec        = theme.SourceSpec
	ThemeSourceRegistry    = theme.SourceRegistry
	ModelPickerSlotContext = kit.ModelPickerSlotContext
	ModelPickerHooks       = kit.ModelPickerHooks
)

// WithWelcome installs a custom welcome screen renderer on the desktop assembly.
func WithWelcome(renderer WelcomeRenderer) Module {
	return func(a *Assembly) { a.WelcomeRenderer = renderer }
}

// WithWelcomeModal replaces the first-launch welcome modal (for example, with
// a login/register sheet).
func WithWelcomeModal(renderer WelcomeModalRenderer) Module {
	return func(a *Assembly) { a.WelcomeModalRenderer = renderer }
}

// WithRailBottomSlot registers a custom control in the bottom area of the left
// navigation rail (for example, an account avatar with a login/profile popover).
func WithRailBottomSlot(slot RailBottomSlot) Module {
	return func(a *Assembly) { a.RailBottomSlots = append(a.RailBottomSlots, slot) }
}

// WithThemeSources customizes, replaces, or appends Theme Market catalog sources.
func WithThemeSources(configure func(*ThemeSourceRegistry)) Module {
	return func(a *Assembly) { a.ConfigureThemeSources = configure }
}

// WithModelPickerHooks installs custom header/footer/empty slots and locked
// model handlers across the desktop's model pickers.
func WithModelPickerHooks(hooks *ModelPickerHooks) Module {
	return func(a *Assembly) { a.ModelPickerHooks = hooks }
}
