package shell

import (
	"cmp"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// WelcomeTarget is a module-owned draft destination. Opening it does not send a message.
type WelcomeTarget struct {
	ID, Label string
	Group     bool
	Avatar    func(*ui.Context, float32)
	AvatarKey string // Changes when the same destination needs different artwork.
	Open      func()
}

type WelcomeStarter struct {
	Label string
	Run   func()
}

// WelcomeContext is passed to a product's WelcomeRenderer so downstream
// products can replace or wrap the default welcome screen while still
// embedding the native composer and shortcuts.
type WelcomeContext struct {
	ConversationID string
	NodeID         string
	AgentName      string
	Description    string
	Compact        bool
	Effects        bool // The appearance preference for animated theme effects.
	// A non-empty TargetID identifies the module that owns this draft.
	TargetID string
	Targets  []WelcomeTarget
	// ReadTargets subscribes a mounted destination strip to the current catalog.
	ReadTargets func() []WelcomeTarget
	// OpenProject is nil when the Projects workspace is unavailable.
	OpenProject func()
	// PageAction returns nil for an unregistered page.
	PageAction func(string) func()
	Starters   []WelcomeStarter
	// RenderWithStarters embeds the native composer with a flush starter strip
	// and a stable footer area across project and module drafts.
	RenderWithStarters func(height float32, draw func(*ui.Context))
	RenderComposer     func()
	RenderDefault      func()
	FillPrompt         func(string)
	OpenSettings       func(settings.Section)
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
// Order < 0 renders above transfers and search; Order >= 0 renders below Settings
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
	a.modelSelections.Renderer = assembly.ModelPickerRenderer
	if a.Settings != nil && a.Settings.Model != nil {
		a.Settings.Model.ModelPickerHooks = assembly.ModelPickerHooks
	}
}

func (a *App) welcomeTargets(c *ui.Context, node string) []WelcomeTarget {
	var targets []WelcomeTarget
	for _, page := range a.nativePages {
		binding := a.nativeWindowBindings[page.Page]
		if binding.WelcomeTargets != nil && (!a.DemoOn() || page.SupportsDemo) {
			targets = append(targets, binding.WelcomeTargets(c, node)...)
		}
	}
	return targets
}

// PopulateWelcomeTargets gathers destinations on the draft's Node without
// importing any of the modules that own them.
func (a *App) PopulateWelcomeTargets(c *ui.Context, w *WelcomeContext) {
	w.Targets = append(w.Targets, a.welcomeTargets(c, w.NodeID)...)
	w.PageAction = func(id string) func() {
		page := Page(id)
		if !a.hasPage(page) {
			return nil
		}
		return func() { a.Navigate(page) }
	}
	w.OpenProject = nil
	if !a.projectsEnabled {
		return
	}
	w.OpenProject = func() {
		a.Navigate(ConversationPage)
		if cv := a.SelectedConversation(); cv != nil && len(cv.Turns) == 0 && !cv.Archived {
			if a.FocusedConversation() != cv.ID {
				a.OpenConversation(cv.ID)
			}
			a.Composer(cv.ID).Focus()
		} else if pr := a.Data.ProjectOf(a.Sidebar.Selected); pr != nil {
			a.Sidebar.NewSession(pr)
		} else {
			a.Sidebar.NewChat()
		}
	}
}
