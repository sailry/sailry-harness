package live

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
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

// providerSlotWarmupBudget bounds how long a newly mounted plugin provider view
// stays visible in the background after startup to fetch its initial quota.
const providerSlotWarmupBudget = 25 * time.Second

func ownerCredentials(owner *Runtime) map[protocol.CredentialID]protocol.Credential {
	if owner == nil || owner.authorizations == nil {
		return nil
	}
	return owner.authorizations.credentials
}

// hasPluginProviderChannels reports whether this Runtime has at least one
// enabled channel owned by a plugin package. Result is cached per snapshot
// revision and connection state so 60fps frame checks do zero work.
func (r *Runtime) hasPluginProviderChannels() bool {
	if r == nil || r.controller == nil {
		return false
	}
	connected := r.controller.Connected()
	if !connected {
		return false
	}
	rev := r.controller.Revision()
	if r.pluginProviderChannelsConn && r.pluginProviderChannelsRev == rev {
		return r.pluginProviderChannels
	}
	found := false
	for _, provider := range r.snapshot().Providers {
		if !provider.Enabled {
			continue
		}
		if provider.Api == protocol.ConversationModelApiPlugin ||
			(provider.Preset != nil && provider.Preset.Source.Kind == "package") {
			found = true
			break
		}
	}
	r.pluginProviderChannelsRev = rev
	r.pluginProviderChannelsConn = true
	r.pluginProviderChannels = found
	return found
}

// providerSlotRetained keeps the provider slot alive while Settings holds the
// Node OR while the connected Node has enabled plugin provider channels (so
// startup warmup and cached quota survive navigation without canceling in-flight
// fetches), outside Demo mode.
func providerSlotRetained(shown, owner *Runtime, demo bool) bool {
	return providerSlotShown(shown, owner, demo) || (owner != nil && !demo && owner.hasPluginProviderChannels())
}

// ensureWarmProviderSlot eagerly creates the provider slot registry on startup
// for connected Nodes with enabled plugin provider channels so plugin quotas
// (such as agy) warm up immediately alongside native provider-status.
func (r *Runtime) ensureWarmProviderSlot() {
	if r.parent != nil || r.App == nil || r.App.Settings.DemoMode || r.App.DemoOn() {
		return
	}
	ensure := func(owner *Runtime) {
		if !owner.hasPluginProviderChannels() {
			return
		}
		scope := protocol.PluginContext{Surface: protocol.PluginDesktopSurface{Kind: "provider"}}
		key := pluginScopeIdentity(owner.controller.Target(), scope)
		if r.pluginViews != nil && r.pluginViews.registries[key] != nil {
			return
		}
		// Create and queue initial sync without marking owner.seen so background
		// visibility is governed strictly by providerSlotNeedsBackgroundVisible.
		_ = owner.pluginRegistry(scope)
		if r.pluginViews != nil {
			if reg := r.pluginViews.registries[key]; reg != nil {
				reg.seen = false
			}
		}
	}
	ensure(r)
	for _, bound := range r.bindings {
		ensure(bound)
	}
}

// providerSlotNeedsBackgroundVisible reports whether a mounted provider-slot
// plugin view should stay visible while Settings › Models is not on screen:
// true only during its one-shot startup warmup (capped at 25s or until a
// visible figure is published). Once warmed, returning false lets the plugin
// retain its cached figure without background polling.
func (r *Runtime) providerSlotNeedsBackgroundVisible(owner *pluginContributionOwner, mounted *pluginMountedView) bool {
	if owner == nil || mounted == nil || owner.owner == nil || !owner.owner.controller.Connected() {
		return false
	}
	if r.App != nil && (r.App.Settings.DemoMode || r.App.DemoOn()) {
		return false
	}
	if mounted.providerWarmed {
		return false
	}
	if owner.registry != nil && owner.registry.HasVisibleProviderEntry(mounted.scope.Package) {
		mounted.providerWarmed = true
		if mounted.warmupTimer != nil {
			mounted.warmupTimer.Stop()
			mounted.warmupTimer = nil
		}
		return false
	}
	if !mounted.mountedAt.IsZero() && time.Since(mounted.mountedAt) >= providerSlotWarmupBudget {
		mounted.providerWarmed = true
		if mounted.warmupTimer != nil {
			mounted.warmupTimer.Stop()
			mounted.warmupTimer = nil
		}
		return false
	}
	return true
}

// refreshPluginProviderQuotas remounts provider-slot plugin views for target
// from their cached immutable bundles so JS-side refreshAt cooldowns reset and
// fresh usage is fetched immediately after an explicit catalog refresh.
func (r *Runtime) refreshPluginProviderQuotas(target *Runtime) {
	root := r.localRuntime()
	if root.pluginViews == nil || target == nil {
		return
	}
	scope := protocol.PluginContext{Surface: protocol.PluginDesktopSurface{Kind: "provider"}}
	key := pluginScopeIdentity(target.controller.Target(), scope)
	remounted := false
	for mountKey, mounted := range root.pluginViews.mounts {
		if mountKey.role != "contribution" || mountKey.scope != key {
			continue
		}
		if mounted.bundle != nil {
			if root.pluginViews.remounts == nil {
				root.pluginViews.remounts = map[pluginMountKey]protocol.PluginDesktopBundle{}
			}
			root.pluginViews.remounts[mountKey] = *mounted.bundle
		}
		root.dropPluginView(mounted, false)
		delete(root.pluginViews.mounts, mountKey)
		remounted = true
	}
	if remounted {
		root.wake()
	}
}

// teamPluginProviderMetrics surfaces cached warm provider-slot metrics for
// plugin channels present in scope.TeamProviders that were not already emitted
// by a composer footer contribution for the same package.
func (r *Runtime) teamPluginProviderMetrics(view *ui.Context, scope shell.ComposerMetricScope, coveredPackages map[string]bool) []conversation.Metric {
	if scope.Demo || !scope.Connected || len(scope.TeamProviders) == 0 {
		return nil
	}
	root := r.localRuntime()
	if root.pluginViews == nil {
		return nil
	}
	owner := root.runtimeFor(scope.Node)
	if owner == nil {
		owner = r
	}
	if owner == nil || !owner.controller.Connected() {
		return nil
	}
	providerScope := protocol.PluginContext{Surface: protocol.PluginDesktopSurface{Kind: "provider"}}
	regOwner := root.pluginViews.registries[pluginScopeIdentity(owner.controller.Target(), providerScope)]
	if regOwner == nil || regOwner.registry == nil {
		return nil
	}
	credentials := ownerCredentials(owner)
	providers := owner.snapshot().Providers
	var out []conversation.Metric
	for i, target := range scope.TeamProviders {
		if target.Provider == "" {
			continue
		}
		dup := false
		for j := range i {
			if scope.TeamProviders[j].Provider == target.Provider {
				dup = true
				break
			}
		}
		if dup {
			continue
		}
		var matched *protocol.ConversationProvider
		for idx := range providers {
			if providers[idx].Enabled && providers[idx].ID.String() == target.Provider {
				matched = &providers[idx]
				break
			}
		}
		if matched == nil {
			continue
		}
		pScope, scoped := providerPluginScope(owner.controller.Target(), *matched, credentials)
		if !scoped {
			continue
		}
		for _, entry := range regOwner.registry.ProviderEntries(pScope) {
			if coveredPackages[entry.Key.Package.Name] || root.legacyPluginControlReplaced(entry.Key.Package, entry.Declaration) {
				continue
			}
			metric := root.pluginMetric(view, entry)
			metric.Model = target.Model
			metric.Primary = target.Primary
			if len(target.Roles) > 0 {
				metric.Subtitle = strings.Join(target.Roles, ", ")
			}
			out = append(out, metric)
		}
	}
	return out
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
	credentials := ownerCredentials(owner)
	registry := owner.pluginRegistry(protocol.PluginContext{Surface: protocol.PluginDesktopSurface{Kind: "provider"}})
	if registry == nil {
		return nil
	}
	for _, provider := range owner.snapshot().Providers {
		if provider.ID.String() != channel {
			continue
		}
		scope, scoped := providerPluginScope(owner.controller.Target(), provider, credentials)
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
	mu            sync.Mutex
	view          pluginNativeProjection
	scopes        []protocol.PluginUiProviderScope
	set           bool
	revision      uint64
	credentialKey string
	connected     bool
}

// Provider slots receive metric scopes. A package's own account pages only
// receive public channel references for the presets they declare.
func (state *pluginNativeState) providerOperations() {
	switch state.scope.Surface.Kind {
	case "provider":
	case "workspace", "settings":
		info, ok := state.packageInfo()
		if !ok || !providesChannels(info) {
			return
		}
		state.native.Operations["sailry/sdk.openProvider"] = state.openProvider
		state.native.Operations["sailry/sdk.openProviderHomepage"] = state.openProviderHomepage
		if slices.Contains(info.Extension.Actions, protocol.PluginActionAuthenticateModels) {
			state.native.Operations["sailry/sdk.signOutProvider"] = state.signOutProvider
		}
	default:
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
	credentials := ownerCredentials(runtime)
	if state.scope.Surface.Kind != "provider" {
		connected := available && runtime.controller.Connected() && !runtime.App.DemoOn()
		owner.mu.Lock()
		defer owner.mu.Unlock()
		rev := runtime.controller.ProviderRevision()
		var credentialKey string
		if runtime.authorizations != nil {
			credentialKey = runtime.authorizations.credentialKey
		}
		if owner.set && owner.revision == rev && owner.connected == connected && owner.credentialKey == credentialKey {
			return
		}
		owner.set, owner.revision, owner.connected, owner.credentialKey = true, rev, connected, credentialKey
		publishNativeProjection(&owner.view, accountProviderContexts(info, connected, runtime.snapshot().Providers, credentials), nil)
		return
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
