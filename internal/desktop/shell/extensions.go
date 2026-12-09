package shell

import (
	"cmp"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// WelcomeContext is passed to a product's WelcomeRenderer so downstream
// products can replace or wrap the default welcome screen while still
// embedding the native composer and shortcuts.
type WelcomeContext struct {
	ConversationID string
	NodeID         string
	AgentName      string
	Description    string
	Compact        bool
	RenderComposer func()
	RenderDefault  func()
	FillPrompt     func(string)
	OpenSettings   func(settings.Section)
}

// WelcomeRenderer optionally replaces the default welcome screen. Return true
// when the callback rendered the screen; return false to fall back to the
// Harness default welcome page.
type WelcomeRenderer func(c *ui.Context, w WelcomeContext) bool

// WelcomeModalContext is passed to a product's WelcomeModalRenderer so
// downstream products can replace the first-launch onboarding modal (for
// example, with a cloud login/register sheet).
type WelcomeModalContext struct {
	Open          *bool
	Seen          *bool
	ProductName   string
	OpenSettings  func(settings.Section)
	RenderDefault func()
}

// WelcomeModalRenderer replaces the default first-launch welcome modal.
type WelcomeModalRenderer func(c *ui.Context, w WelcomeModalContext)

// RailSlotContext provides layout metrics and navigation helpers to a custom
// left-rail bottom slot (e.g. user avatar / login popover).
type RailSlotContext struct {
	ButtonSize   float32
	OpenSettings func(settings.Section)
	OpenWelcome  func()
}

// RailBottomSlot contributes a custom UI control to the bottom utility section
// of the left navigation rail.
// Order < 0 renders above the Host button; Order >= 0 renders below Settings
// at the very bottom of the rail.
type RailBottomSlot struct {
	ID     string
	Order  int
	Render func(c *ui.Context, ctx RailSlotContext)
}

func (a *App) installExtensions(assembly Assembly) {
	a.WelcomeRenderer = assembly.WelcomeRenderer
	a.WelcomeModalRenderer = assembly.WelcomeModalRenderer
	if len(assembly.RailBottomSlots) > 0 {
		slots := slices.Clone(assembly.RailBottomSlots)
		slices.SortStableFunc(slots, func(x, y RailBottomSlot) int {
			if c := cmp.Compare(x.Order, y.Order); c != 0 {
				return c
			}
			return cmp.Compare(x.ID, y.ID)
		})
		a.RailBottomSlots = slots
	}
	reg := theme.DefaultSourceRegistry()
	if assembly.ConfigureThemeSources != nil {
		assembly.ConfigureThemeSources(reg)
	}
	a.ThemeSources = reg
	a.ModelPickerHooks = assembly.ModelPickerHooks
	if a.Settings != nil && a.Settings.Model != nil {
		a.Settings.Model.ModelPickerHooks = assembly.ModelPickerHooks
	}
}
