//go:build mygo1

package shell

import (
	"cmp"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/onboarding"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
)

// ProviderUI is the model channels page's presentation for this window.
type ProviderUI interface {
	Picker(c *ui.Context, chosen, back func())
	OpenProviderPreset(c *ui.Context, node, method, channel string) bool
	CloseProviderEditor(nextNode string)
	LoginDialog(*ui.Context)
	ShowProviderAuthorization(node, id string, view *settings.Authorization)
	ProviderAuthorization() *settings.Authorization
	WarnProviderAuthorization(title, text string, proceed, cancel func())
}

func (a *App) hasWelcome() bool {
	return a.WelcomeModalRenderer != nil || (a.ProviderUI != nil && a.Settings.HasSection(settings.Providers))
}

// welcome is the welcome guide over the window (Shell::open_welcome). A
// provider chosen in it continues in Settings › Providers with the add
// editor on that choice; the editor's first Back reopens the guide
// (welcome_provider, launch).
func (a *App) welcome(c *ui.Context) {
	if !a.hasWelcome() {
		ui.Effect(func() {
			a.Observe()
			a.Welcome.SetOpen(false)
		})
		return
	}
	ui.Watch(func() bool { a.Observe(); return a.Welcome.Open }, func(open, _ bool) { a.Welcome.SetOpen(open) })
	productName := cmp.Or(a.Settings.DisplayProductName(c.Locale()), i18n.T(c, "app"))
	renderDefault := func() {
		if a.ProviderUI == nil || !a.Settings.HasSection(settings.Providers) {
			return
		}
		onboarding.View(c, &a.Welcome, productName, a.WelcomeMark, a.HideBranding, func() {
			a.ProviderUI.Picker(c, a.action(func() {
				a.Welcome.SetOpen(false)
				a.Welcome.Seen = true
				a.Navigate(SettingsPage)
				a.Settings.Open(settings.Providers)
			}), a.action(func() { a.Welcome.SetOpen(true) }))
		})
	}
	if a.WelcomeModalRenderer != nil {
		a.WelcomeModalRenderer(c, WelcomeModalContext{
			Open:          &a.Welcome.Open,
			Seen:          &a.Welcome.Seen,
			ProductName:   productName,
			OpenSettings:  func(sec settings.Section) { a.Settings.Open(sec); a.Navigate(SettingsPage); a.Notify() },
			RenderDefault: renderDefault,
		})
		return
	}
	renderDefault()
}
