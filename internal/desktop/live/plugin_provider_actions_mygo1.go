//go:build mygo1

package live

import (
	"context"
	"encoding/json"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func providesChannels(info protocol.PluginInfo) bool {
	return info.Extension != nil && len(info.Extension.ModelProviders) != 0 &&
		slices.Contains(info.Extension.Actions, protocol.PluginActionProvideModels)
}

func packagePreset(info protocol.PluginInfo, id string) (protocol.ConversationPresetsPreset, bool) {
	if providesChannels(info) && id != "" {
		for _, preset := range info.Extension.ModelProviders {
			if preset.ID == id && preset.Offered {
				return preset, true
			}
		}
	}
	return protocol.ConversationPresetsPreset{}, false
}

func providerPackageSource(source protocol.ConversationPresetsSource, name string) bool {
	pkg, ok := detail[protocol.ConversationPresetsSourcePackagePayload](source.Data)
	return source.Kind == "package" && ok && pkg.Name == name
}

// Account pages need a provider reference for requestProviderHttp, but no
// credential ID or contribution scope. The Node authorizes every resource read.
func accountProviderContexts(info protocol.PluginInfo, connected bool, providers []protocol.ConversationProvider, credentials map[protocol.CredentialID]protocol.Credential) map[string]any {
	channels := []map[string]any{}
	if connected {
		for _, p := range providers {
			if p.Credential == nil || p.Preset == nil || !providerPackageSource(p.Preset.Source, info.Summary.Name) {
				continue
			}
			credential, known := credentials[p.Credential.ID]
			if _, ok := packagePreset(info, p.Preset.ID); !ok || known && (credential.Revoked || credential.Provider != p.ID) {
				continue
			}
			if ch, ok := pluginProviderContext(p, p.DefaultModel, info); ok {
				channels = append(channels, ch)
			}
		}
	}
	return map[string]any{"connected": connected, "providers": channels}
}

// Resolve a preset on the UI thread. Never accept a package, provider ID,
// Node, or URL from the script. Hidden views cannot redirect the user.
func (state *pluginNativeState) visiblePreset(args []json.RawMessage) (protocol.ConversationPresetsPreset, error) {
	id, err := pluginNativeArgument[string](args, 0)
	if err != nil || len(args) != 1 || id == "" {
		return protocol.ConversationPresetsPreset{}, pluginNativeFault(protocol.ErrorCodeInvalidRequest, "one provider preset ID is required")
	}
	return state.visiblePresetID(id)
}

func (state *pluginNativeState) visiblePresetID(id string) (protocol.ConversationPresetsPreset, error) {
	r := state.runtime
	info, current := state.packageInfo()
	preset, declared := packagePreset(info, id)
	if !current || !declared {
		return preset, pluginNativeFault(protocol.ErrorCodePermissionDenied, "provider preset is not declared by this package")
	}
	root := r.localRuntime()
	role := "navigation"
	if state.scope.Surface.Kind == "settings" {
		role = "settings"
		if state.presentation == accountMenuRole {
			role = accountMenuRole
		}
	}
	key := pluginMountKey{scope: pluginScopeIdentity(r.controller.Target(), state.scope), role: role, name: state.scope.Package.Name}
	if root.pluginViews != nil && !root.App.DemoOn() {
		mount := root.pluginViews.mounts[key]
		if mount != nil && mount.owner == r && mount.scope.Package == state.scope.Package && mount.appNavigation != nil && root.pluginViewCurrent(mount) {
			return preset, nil
		}
	}
	return preset, pluginNativeFault(protocol.ErrorCodeUnavailable, "provider account page is not visible")
}

func providerHomepage(preset protocol.ConversationPresetsPreset) (string, error) {
	if preset.Homepage != nil {
		raw := *preset.Homepage
		if u, err := url.Parse(raw); err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && !strings.ContainsAny(raw, "\\ \t\r\n") {
			return raw, nil
		}
	}
	return "", pluginNativeFault(protocol.ErrorCodeInvalidRequest, "provider homepage requires a declared HTTPS address")
}

func (state *pluginNativeState) openProviderHomepage(ctx context.Context, args []json.RawMessage) (json.RawMessage, error) {
	return state.update(ctx, func(view *ui.Context) (json.RawMessage, error) {
		preset, err := state.visiblePreset(args)
		if err != nil {
			return nil, err
		}
		address, err := providerHomepage(preset)
		if err != nil {
			return nil, err
		}
		view.OpenURL(address)
		return json.RawMessage("null"), nil
	})
}

func (state *pluginNativeState) openProvider(ctx context.Context, args []json.RawMessage) (json.RawMessage, error) {
	r := state.runtime
	var user protocol.UserID
	var packages []protocol.PluginSummary
	var listing *protocol.ConversationPresetsListing
	show := func(view *ui.Context) (json.RawMessage, error) {
		preset, err := state.visiblePreset(args)
		if err != nil {
			return nil, err
		}
		if r.parent != nil || r.App.ProviderUI == nil || !r.App.Settings.HasSection(settings.Providers) {
			return nil, pluginNativeFault(protocol.ErrorCodeUnavailable, "local channel settings are unavailable")
		}
		current := r.snapshot().Plugins
		if listing != nil {
			if settingsTargetUser(r) != user || !samePresetPackages(packages, current) {
				return nil, pluginNativeFault(protocol.ErrorCodeRevisionConflict, "provider catalog changed")
			}
			r.applyPresets(*listing)
			r.providerPresetsLoaded, r.providerPresetsFailed, r.providerPresetPackages = true, false, packages
		} else if !r.providerPresetsLoaded || !samePresetPackages(r.providerPresetPackages, current) {
			user, packages = settingsTargetUser(r), current
			return nil, nil
		}
		err = r.showPluginProvider(view, state.scope.Package, preset.ID)
		if err == nil && state.presentation == accountMenuRole {
			if a := r.pluginViews.railAccount(state.scope.Package); a != nil {
				a.setOpen(false)
			}
		}
		return json.RawMessage("null"), err
	}
	body, err := state.update(ctx, show)
	if err != nil || body != nil {
		return body, err
	}
	// A workspace can open before Settings has ever loaded the catalog.
	out, err := r.controller.Do(ctx, protocol.Command{Kind: "list_channel_presets", Data: protocol.CommandListChannelPresetsPayload{}})
	if err != nil {
		return nil, err
	}
	value, ok := detail[protocol.ConversationPresetsListing](out.Data)
	if !ok {
		return nil, pluginNativeFault(protocol.ErrorCodeUnavailable, "channel catalog is unavailable")
	}
	listing = &value
	return state.update(ctx, show)
}

func (r *Runtime) showPluginProvider(view *ui.Context, pkg protocol.PluginReference, id string) error {
	node := r.controller.Target().String()
	method := node + "/package:" + pkg.Name + ":" + id
	entry, ok := r.providerPresets[method+"/0"]
	if !ok || entry.Package == nil || *entry.Package != pkg || entry.Preset.ID != id || !entry.Preset.Offered || !providerPackageSource(entry.Source, pkg.Name) {
		return pluginNativeFault(protocol.ErrorCodeUnavailable, "channel preset is unavailable")
	}
	channel := ""
	for _, p := range r.snapshot().Providers {
		if p.Preset != nil && p.Preset.ID == id && samePresetSource(entry.Source, p.Preset.Source) {
			channel = p.ID.String()
			break
		}
	}
	r.initProviders()
	r.projectProviderSnapshot()
	if !r.App.ProviderUI.OpenProviderPreset(view, node, method, channel) {
		return pluginNativeFault(protocol.ErrorCodeUnavailable, "channel editor is unavailable")
	}
	r.openNodeSettings(settings.Providers)
	return nil
}

// The pending confirmation belongs to the native view. Only the desktop
// resolves credentials and chooses which provider fields to change.
type pluginProviderSignOut struct {
	id, revision, name string
	user               protocol.UserID
	credential         protocol.CredentialRef
	open               bool
}

func (state *pluginNativeState) signOutTarget(id, revision string) (protocol.ConversationProvider, error) {
	r := state.runtime
	p, ok := r.provider(id)
	if !ok || r.parent != nil || !r.controller.Connected() || !p.Enabled || p.Source != nil || p.ManagedSource != "" || p.Shared ||
		p.Owner != nil && *p.Owner != settingsTargetUser(r) ||
		p.Authentication != protocol.AuthenticationPlugin || p.Credential == nil || p.Credential.Node != r.controller.Target() ||
		p.Preset == nil || !providerPackageSource(p.Preset.Source, state.scope.Package.Name) {
		return p, pluginNativeFault(protocol.ErrorCodePermissionDenied, "provider account is unavailable")
	}
	if state.scope.Surface.Kind == "settings" && state.presentation != accountMenuRole && !r.settingsSectionVisible(r.App.Settings.Section) {
		return p, pluginNativeFault(protocol.ErrorCodeUnavailable, "account settings are not visible")
	}
	preset, err := state.visiblePresetID(p.Preset.ID)
	if err != nil {
		return p, err
	}
	credential, known := ownerCredentials(r)[p.Credential.ID]
	if preset.Auth.Kind != "plugin" || known && (credential.Revoked || credential.Provider != p.ID) {
		return p, pluginNativeFault(protocol.ErrorCodePermissionDenied, "provider account is not active")
	}
	if strconv.FormatUint(p.Revision, 10) != revision {
		return p, pluginNativeFault(protocol.ErrorCodeRevisionConflict, "provider revision changed")
	}
	return p, nil
}

func (state *pluginNativeState) signOutProvider(ctx context.Context, args []json.RawMessage) (json.RawMessage, error) {
	id, idErr := pluginNativeArgument[string](args, 0)
	revision, revErr := pluginNativeArgument[string](args, 1)
	if len(args) != 2 || idErr != nil || revErr != nil || id == "" || revision == "" {
		return nil, pluginNativeFault(protocol.ErrorCodeInvalidRequest, "provider ID and revision are required")
	}
	return state.update(ctx, func(view *ui.Context) (json.RawMessage, error) {
		if state.signOut != nil {
			return nil, pluginNativeFault(protocol.ErrorCodeConflict, "account confirmation already open")
		}
		p, err := state.signOutTarget(id, revision)
		if err != nil {
			return nil, err
		}
		state.signOut = &pluginProviderSignOut{id: id, revision: revision, user: settingsTargetUser(state.runtime), credential: *p.Credential, name: strings.Join(strings.Fields(p.Name), " "), open: true}
		state.runtime.localRuntime().App.Notify()
		return json.RawMessage("null"), nil
	})
}

func (state *pluginNativeState) confirmProviderSignOut(view *ui.Context) {
	prompt := state.signOut
	if prompt == nil || view == nil {
		return
	}
	r := state.runtime
	title := i18n.T(view, "provider_disconnect")
	kit.Confirm(view, ui.NewSignal(prompt.open), func() kit.Confirmation {
		return kit.Confirmation{
			Title: title, Message: prompt.name + "\n" + i18n.T(view, "provider_logout_effect"),
			Buttons: []string{i18n.T(view, "settings_cancel"), title}, Destructive: []int{1},
		}
	}, func(answer int) {
		if state.signOut != prompt {
			return
		}
		prompt.open = false
		state.signOut = nil
		defer r.localRuntime().App.Notify()
		if answer != 1 {
			return
		}
		p, err := state.signOutTarget(prompt.id, prompt.revision)
		if err != nil || settingsTargetUser(r) != prompt.user || *p.Credential != prompt.credential {
			kit.Toast(view, kit.Conflict, i18n.T(view, "provider_revision_changed"))
			return
		}
		p.Credential = nil
		command := protocol.Command{Kind: "put_provider", Data: protocol.CommandPutProviderPayload{Provider: p, ExpectedRevision: p.Revision, DisconnectCredential: &prompt.credential.ID}}
		r.execute(command, func(c *ui.Context, _ protocol.Output, err error) {
			if err != nil {
				r.reportKeys(c, err, "provider_logout_failed", "provider_revision_changed", "provider_logout_unknown")
				return
			}
			if r.authorizations != nil {
				delete(r.authorizations.savedProviders, prompt.id)
			}
			kit.Toast(c, kit.Done, i18n.T(c, "provider_logout_done"))
			r.refreshProviderSnapshot()
		})
	})
}
