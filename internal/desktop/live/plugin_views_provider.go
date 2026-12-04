package live

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// The provider slot is the channel rows of Settings › Providers
// (settings/providers/contributions.rs, list.rs provider_usage). One registry
// for the Node the pages hold mounts every enabled package that declares a
// control there, once for all the channels; each package is told the channels
// that are its own (readProviderContexts) and publishes a figure for each,
// scoped to the channel and its credential. A row shows the figures published
// for its channel in place of its login quota. A channel no package publishes
// for shows nothing more.

// providerSlotShown reports whether the provider slot stays mounted for a
// Node: while Settings holds that Node and Demo mode is off. A package's account
// figure is asked of the Node, and the demo asks it nothing.
func providerSlotShown(shown, owner *Runtime, demo bool) bool {
	return owner != nil && shown == owner && !demo
}

// providerUsage is what the provider slot holds for a channel of the Node
// Settings holds (settings.ProviderActions.Usage). Native metric contributors
// take precedence; non-replaced legacy plugin entries remain supported.
func (r *Runtime) providerUsage(view *ui.Context, node, channel string) *settings.ChannelUsage {
	root := r.localRuntime()
	owner := root.runtimeFor(node)
	if owner == nil || !owner.controller.Connected() || root.App.Settings.DemoMode || root.App.DemoOn() {
		return nil
	}
	if usage := root.App.ProviderUsage(view, node, channel); usage != nil {
		return usage
	}
	if owner.authorizations == nil {
		return nil
	}
	registry := owner.pluginRegistry(protocol.PluginContext{Surface: protocol.PluginDesktopSurface{Kind: "provider"}})
	if registry == nil {
		return nil
	}
	for _, provider := range owner.snapshot().Providers {
		if provider.ID.String() != channel {
			continue
		}
		scope, scoped := providerPluginScope(owner.controller.Target(), provider, owner.authorizations.credentials)
		if !scoped {
			return nil
		}
		entries := registry.ProviderEntries(scope)
		figures := make([]conversation.Metric, 0, len(entries))
		for _, entry := range entries {
			if root.legacyPluginControlReplaced(entry.Key.Package, entry.Declaration) {
				continue
			}
			figures = append(figures, root.pluginMetric(view, entry))
		}
		if len(figures) == 0 {
			return nil
		}
		return &settings.ChannelUsage{
			Lines: providerUsageLines(figures[0]), Icon: figures[0].Icon,
			Card: func(view *ui.Context, over ui.Element) { conversation.UsageCard(view, over, figures...) },
		}
	}
	return nil
}

// compactProviderMeterLabel strips model-group prefixes from standard 5h/7d
// window labels so plugin-supplied provider rows match native quota labels.
func compactProviderMeterLabel(key, label string) string {
	k := strings.ToLower(strings.TrimSpace(key))
	trimmed := strings.TrimSpace(label)
	l := strings.ToLower(trimmed)
	switch {
	case k == "five_hour" || strings.HasSuffix(k, "_five_hour") || l == "5h" || strings.HasSuffix(l, " 5h"):
		return "5h"
	case k == "seven_day" || strings.HasSuffix(k, "_seven_day") || strings.HasPrefix(k, "seven_day_") || l == "7d" || strings.HasSuffix(l, " 7d") || strings.HasPrefix(l, "7d "):
		return "7d"
	default:
		return trimmed
	}
}

// providerUsageLines are the lines of a channel's row for its first figure:
// up to two compact meters (deduplicated by window, keeping lowest remaining),
// and without a meter its first row's value or its own. The card on hover has
// the rest.
func providerUsageLines(figure conversation.Metric) []settings.UsageLine {
	var lines []settings.UsageLine
	indexByLabel := make(map[string]int, 4)
	for _, row := range figure.Rows {
		if !row.Meter {
			continue
		}
		label := compactProviderMeterLabel(row.Key, row.Label)
		if idx, exists := indexByLabel[label]; exists {
			if row.Progress < lines[idx].Progress {
				lines[idx].Value = row.Value
				lines[idx].Progress = row.Progress
			}
			continue
		}
		if len(lines) >= 2 {
			continue
		}
		indexByLabel[label] = len(lines)
		lines = append(lines, settings.UsageLine{Label: label, Value: row.Value, Meter: true, Progress: row.Progress})
	}
	if len(lines) != 0 {
		return lines
	}
	if len(figure.Rows) != 0 {
		return []settings.UsageLine{{Value: figure.Rows[0].Value}}
	}
	return []settings.UsageLine{{Value: figure.Value}}
}

// providerPluginScope is the identity a package's figure for a channel is
// published and read under: the channel, its credential, and the revisions of
// both, so a figure of an account signed out or replaced is never shown
// (plugins/providers.rs Source::scope). A channel without a current
// credential has none.
func providerPluginScope(node protocol.NodeID, provider protocol.ConversationProvider, credentials map[protocol.CredentialID]protocol.Credential) (protocol.PluginUiProviderScope, bool) {
	if provider.Credential == nil {
		if provider.Preset != nil && provider.Preset.Source.Kind == "package" && provider.Api == protocol.ConversationModelApiPlugin {
			return protocol.PluginUiProviderScope{
				Provider:   provider.ID,
				Revision:   strconv.FormatUint(provider.Revision, 10) + ":0",
				Credential: protocol.CredentialRef{Node: node, ID: protocol.CredentialID(provider.ID)},
			}, true
		}
		return protocol.PluginUiProviderScope{}, false
	}
	credential, exists := credentials[provider.Credential.ID]
	if !exists || credential.Provider != provider.ID || credential.Revoked {
		return protocol.PluginUiProviderScope{}, false
	}
	return protocol.PluginUiProviderScope{
		Provider:   provider.ID,
		Revision:   strconv.FormatUint(provider.Revision, 10) + ":" + strconv.FormatUint(credential.Revision, 10),
		Credential: *provider.Credential,
	}, true
}

// providerPluginContexts are the channels a package's provider view is told
// of, each with its scope, and those scopes: the enabled channels that are
// the package's own and have a current credential, none while the Node is
// away (plugins/providers.rs Source::read). The channel's endpoint and
// account stay out.
func providerPluginContexts(node protocol.NodeID, connected bool, providers []protocol.ConversationProvider, credentials map[protocol.CredentialID]protocol.Credential, info protocol.PluginInfo) (map[string]any, []protocol.PluginUiProviderScope) {
	contexts, scopes := []map[string]any{}, []protocol.PluginUiProviderScope{}
	if connected {
		for _, provider := range providers {
			scope, scoped := providerPluginScope(node, provider, credentials)
			if !scoped {
				continue
			}
			channel, shown := pluginProviderContext(provider, provider.DefaultModel, info)
			if !shown {
				continue
			}
			channel["scope"] = scope
			contexts, scopes = append(contexts, channel), append(scopes, scope)
		}
	}
	return map[string]any{"connected": connected, "providers": contexts}, scopes
}

// pluginNativeProviders is a provider view's channels as it last read them,
// and the scopes its registry accepts figures for.
type pluginNativeProviders struct {
	mu     sync.Mutex
	view   pluginNativeProjection
	scopes []protocol.PluginUiProviderScope
	set    bool
}

// providerOperations gives a view mounted in the provider slot its channels.
// A view of another surface has none, and the calls answer unavailable.
func (state *pluginNativeState) providerOperations() {
	if state.scope.Surface.Kind != "provider" {
		return
	}
	state.providers = &pluginNativeProviders{view: pluginNativeProjection{changed: make(chan struct{})}}
	state.native.Operations["sailry/ui.readProviderContexts"] = func(context.Context, []json.RawMessage) (json.RawMessage, error) {
		state.refreshProviders()
		state.providers.mu.Lock()
		defer state.providers.mu.Unlock()
		return append(json.RawMessage{}, state.providers.view.body...), state.providers.view.err
	}
	state.native.Operations["sailry/ui.nextProviderContexts"] = func(ctx context.Context, arguments []json.RawMessage) (json.RawMessage, error) {
		seen, err := pluginNativeArgument[string](arguments, 0)
		if err != nil {
			return nil, err
		}
		for {
			state.providers.mu.Lock()
			view := &state.providers.view
			body, cursor, changed, failure := append(json.RawMessage{}, view.body...), view.cursor, view.changed, view.err
			state.providers.mu.Unlock()
			if failure != nil {
				return nil, failure
			}
			if body != nil && strconv.FormatUint(cursor, 10) != seen {
				return body, nil
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-state.native.Context.Done():
				return nil, state.native.Context.Err()
			case <-changed:
			}
		}
	}
	state.refreshProviders()
}

// refreshProviders publishes the view's channels as they are now. The
// registry is given their scopes first: the view publishes a figure for a
// channel as soon as it reads of it, and the registry refuses a figure whose
// scope it was not given and forgets those of a scope withdrawn.
func (state *pluginNativeState) refreshProviders() {
	owner := state.providers
	if owner == nil {
		return
	}
	runtime := state.runtime
	info, available := state.packageInfo()
	var credentials map[protocol.CredentialID]protocol.Credential
	if runtime.authorizations != nil {
		credentials = runtime.authorizations.credentials
	}
	value, scopes := providerPluginContexts(runtime.controller.Target(), available && runtime.controller.Connected(), runtime.snapshot().Providers, credentials, info)
	if !owner.set || !slices.Equal(owner.scopes, scopes) {
		var registry *pluginContributionOwner
		if root := runtime.localRuntime(); root.pluginViews != nil {
			registry = root.pluginViews.registries[pluginScopeIdentity(runtime.controller.Target(), state.scope)]
		}
		if registry != nil && registry.registry.SetProviderScopes(state.scope.Package, scopes) == nil {
			owner.scopes, owner.set = scopes, true
		} else {
			// The registry took no scope: the view is told of no channel
			// until it does, on a later frame.
			value["providers"], owner.set = []map[string]any{}, false
		}
	}
	owner.mu.Lock()
	publishNativeProjection(&owner.view, value, nil)
	owner.mu.Unlock()
}
