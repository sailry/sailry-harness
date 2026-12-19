//go:build !mygo1

package live

import (
	"context"
	"encoding/json"
	"strings"
	"unicode"
	"unicode/utf8"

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
			a.open = false
		}
		accounts = append(accounts, a)
	}
	state.accounts = accounts
}

func (r *Runtime) renderPluginAccounts(c *ui.Context, slot shell.RailSlotContext) {
	state := r.pluginViews
	if state == nil || state.closed || r.App.DemoOn() {
		return
	}
	for _, a := range state.accounts {
		r.renderPluginAccount(c.Key(a.entry.scope.Package.Name), a, slot.ButtonSize)
	}
}

func (r *Runtime) renderPluginAccount(c *ui.Context, a *pluginRailAccount, size float32) {
	pal := theme.Of(c)
	key := c.Key("account")
	var btn ui.Element
	if a.signedIn && a.initial != "" {
		btn = kit.Ghost(key, a.label, a.open).Size(size, size)
		kit.Tooltip(c, btn, a.label, kit.TooltipProps{Placement: kit.Right})
		btn.Children(func() { ui.Text(c, a.initial).FontSize(kit.RowFont).SingleLine() })
	} else {
		btn = kit.IconButtonPlaced(key, icons.User, a.label, size, a.open, kit.Right)
	}
	shell.RailChosen(c, btn, a.open).HasPopup(ui.PopupMenu).Expanded(a.open).OnClick(func() {
		for _, other := range r.pluginViews.accounts {
			other.open = other == a && !a.open
		}
	})
	width, height := c.Size()
	pop := kit.Popover(c.Key("menu"), btn, &a.open, func() {
		if !a.open {
			return
		}
		ui.Scroll(c.Key("content")).FillWidth().MaxHeight(max(120, height-32)).Children(func() {
			if !r.controller.Connected() {
				ui.Text(c, i18n.T(c, "plugins_view_offline")).FontSize(kit.RowFont).Padding(12)
				return
			}
			mount := r.ensurePluginView(c, r, a.entry.info, a.entry.scope, accountMenuRole, nil)
			if r.renderMountedPlugin(c, mount) {
				return
			}
			if mount != nil && mount.failure != nil {
				ui.Text(c, i18n.T(c, "plugins_view_load_failed")).FontSize(kit.RowFont).Padding(12)
				return
			}
			ui.Box(c).FillWidth().Height(72).Center().Children(func() { kit.LoaderIn(c, kit.IconFont, pal.MutedForeground) })
		})
	})
	if pop != (ui.Element{}) {
		kit.Snapped(pop).AttachTo(btn, ui.AnchorBottomEnd, ui.AnchorBottomStart).MarginStart(10).Padding(0).Width(min(338, width-size-48)).Radius(pal.RadiusLg + 6)
	}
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
		a.open = false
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
