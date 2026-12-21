package live

import (
	"context"
	"encoding/json"
	"strings"
	"unicode"
	"unicode/utf8"

	sty "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const accountMenuRole = "account-menu"

type pluginRailAccount struct {
	entry                   pluginSettingsEntry
	opened                  *ui.Signal[bool]
	open, signedIn          bool
	label, initial, nextTab string
}

func (s *pluginViewState) railAccount(ref protocol.PluginReference) *pluginRailAccount {
	for _, a := range s.accounts {
		if a.entry.scope.Package == ref {
			return a
		}
	}
	return nil
}

// Keep only local, opted-in packages. A changed installation cannot inherit
// an open menu or pending navigation from the previously approved package.
func (r *Runtime) projectPluginAccounts(entries []pluginSettingsEntry) {
	state := r.pluginViews
	var accounts []*pluginRailAccount
	for _, e := range entries {
		if e.owner != r || e.status != "" || !pluginNativePackageAvailable(e.info) || e.info.Extension == nil {
			continue
		}
		page := e.info.Extension.SettingsPage
		if page == nil || !page.AccountMenu || page.Entry == nil {
			continue
		}
		a := state.railAccount(e.scope.Package)
		if a == nil {
			a = &pluginRailAccount{}
		}
		a.entry = e
		a.label = pluginNavigation(page.Navigation, r.packageLocale())
		if display := e.info.Extension.Display; display != nil {
			a.label = pluginNavigation(*display, r.packageLocale())
		}
		a.signedIn, a.initial = false, ""
		if r.controller.Connected() && !r.App.DemoOn() {
			for _, p := range r.snapshot().Providers {
				if !p.Enabled || p.Credential == nil || p.Preset == nil || !providerPackageSource(p.Preset.Source, e.scope.Package.Name) {
					continue
				}
				if _, ok := packagePreset(e.info, p.Preset.ID); !ok {
					continue
				}
				credential, known := ownerCredentials(r)[p.Credential.ID]
				if known && (credential.Revoked || credential.Provider != p.ID) {
					continue
				}
				a.signedIn = true
				if name := strings.TrimSpace(stringValue(credential.AccountLabel)); name != "" {
					first, _ := utf8.DecodeRuneInString(name)
					a.initial = string(unicode.ToUpper(first))
				}
				break
			}
			if a.signedIn {
				// This is the same cached local metadata used in channel settings.
				// The package alone decides whether to request its online data.
				r.initProviders()
				r.readProviderCredentials(settings.PageTarget{Context: r.ctx, Current: func() bool {
					return !state.closed && state.railAccount(e.scope.Package) == a
				}})
			}
		} else {
			a.setOpen(false)
		}
		accounts = append(accounts, a)
	}
	state.accounts = accounts
}

func (a *pluginRailAccount) setOpen(open bool) {
	a.open = open
	if a.opened != nil {
		a.opened.Set(open)
	}
}
func (r *Runtime) renderPluginAccounts(c *ui.Context, slot shell.RailSlotContext) {
	ui.For(func() []*pluginRailAccount {
		r.App.Observe()
		state := r.pluginViews
		if state == nil || state.closed || r.App.DemoOn() {
			return nil
		}
		return state.accounts
	}, func(a *pluginRailAccount) *pluginRailAccount { return a }, func(a *pluginRailAccount) {
		open := ui.NewSignal(a.open)
		a.opened = open
		ui.Watch(open.Get, func(v, _ bool) {
			if a.open != v {
				a.open = v
				r.App.Notify()
			}
		})
		ui.OnCleanup(func() {
			if a.opened == open {
				a.opened = nil
				a.open = false
				r.App.Notify()
			}
		})
		type accountButton struct {
			label, initial string
			signedIn, open bool
		}
		ui.DynamicOn(func() accountButton {
			r.App.Observe()
			return accountButton{a.label, a.initial, a.signedIn, open.Get()}
		}, func(accountButton) { r.renderPluginAccount(c, a, slot.ButtonSize) })
	})
}

func (r *Runtime) renderPluginAccount(c *ui.Context, a *pluginRailAccount, size float32) {
	open := a.opened
	var btn ui.Element
	if a.signedIn && a.initial != "" {
		btn = kit.Ghost(c, a.label, a.open).Style(sty.Size(size))
		kit.Tooltip(c, btn, a.label, kit.TooltipProps{Placement: kit.Right})
		btn.Children(func() { ui.Text(a.initial).Style(sty.FontSize(kit.RowFont), sty.SingleLine(true)) })
	} else {
		btn = kit.IconButtonPlaced(c, icons.User, a.label, size, a.open, kit.Right)
	}
	shell.RailChosen(c, btn, a.open).Key(a.entry.scope.Package.Name).HasPopup(ui.PopupMenu).Expanded(open).OnClick(func() {
		for _, other := range r.pluginViews.accounts {
			other.setOpen(other == a && !a.open)
		}
		r.App.Notify()
	})
	window := c.Size()
	kit.Popover(c, btn, open, func(panel ui.Element) {
		kit.Snapped(panel).Style(sty.Padding(0), sty.Width(func() float32 { return min(338, window.Get().Width-size-48) }), sty.Radius(func() float32 { return theme.Of(c).RadiusLg + 6 }))
		if !a.open {
			return
		}
		ui.ScrollView().Key("content").Style(sty.Width(sty.Fill), sty.MaxHeight(func() float32 { return max(120, window.Get().Height-32) })).Children(func() {
			if !r.controller.Connected() {
				ui.Text(i18n.T(c, "plugins_view_offline")).Style(sty.FontSize(kit.RowFont), sty.Padding(12))
				return
			}
			r.presentPluginView(c, r, a.entry.info, a.entry.scope, accountMenuRole, func(mount *pluginMountedView) {
				if r.renderMountedPlugin(c, mount) {
					return
				}
				if mount != nil && mount.failure != nil {
					ui.Text(i18n.T(c, "plugins_view_load_failed")).Style(sty.FontSize(kit.RowFont), sty.Padding(12))
					return
				}
				ui.Box().Style(sty.Width(sty.Fill), sty.Height(72), sty.Align(sty.Center), sty.Justify(sty.Center)).Children(func() { ui.Dynamic(func() { kit.LoaderIn(c, kit.IconFont, theme.Of(c).MutedForeground) }) })
			})
		})
	}, ui.Placement{Side: ui.SideRight, Align: sty.End, Offset: 10})
}

// Each menu mounts the package's own settings bundle in its own short-lived
// view. The tab identifier is opaque to the shell, scoped to one page mount.
func (state *pluginNativeState) accountOperations() {
	menu := state.presentation == accountMenuRole
	tab := ""
	r := state.runtime
	if state.scope.Surface.Kind == "settings" && r.parent == nil && r.pluginViews != nil {
		if a := r.pluginViews.railAccount(state.scope.Package); a != nil {
			if menu {
				state.native.Operations["sailry/sdk.openAccountSettings"] = state.openAccountSettings
			} else {
				tab, a.nextTab = a.nextTab, ""
			}
		}
	}
	state.native.Operations["sailry/sdk.accountMenu"] = func(context.Context, []json.RawMessage) (json.RawMessage, error) { return json.Marshal(menu) }
	state.native.Operations["sailry/sdk.accountSettingsTab"] = func(context.Context, []json.RawMessage) (json.RawMessage, error) { return json.Marshal(tab) }
}

func (state *pluginNativeState) openAccountSettings(ctx context.Context, args []json.RawMessage) (json.RawMessage, error) {
	var tab string
	if len(args) > 1 || len(args) == 1 && (json.Unmarshal(args[0], &tab) != nil || len(tab) > 128 || strings.IndexFunc(tab, unicode.IsControl) >= 0) {
		return nil, pluginNativeFault(protocol.ErrorCodeInvalidRequest, "invalid settings tab")
	}
	return state.update(ctx, func(*ui.Context) (json.RawMessage, error) {
		r := state.runtime
		a := r.pluginViews.railAccount(state.scope.Package)
		if a == nil || !a.open || r.App.DemoOn() || !r.openPluginSettings(r, a.entry.info) {
			return nil, pluginNativeFault(protocol.ErrorCodeUnavailable, "account settings are unavailable")
		}
		a.setOpen(false)
		a.nextTab = tab
		// Re-entering a tab on the already displayed page requests a new
		// mount. Never reuse a tab selected on another installation.
		key := pluginMountKey{scope: pluginScopeIdentity(r.controller.Target(), a.entry.scope), role: "settings", name: state.scope.Package.Name}
		if previous := r.pluginViews.mounts[key]; previous != nil {
			r.dropPluginView(previous, true)
			delete(r.pluginViews.mounts, key)
		}
		return json.RawMessage("null"), nil
	})
}
