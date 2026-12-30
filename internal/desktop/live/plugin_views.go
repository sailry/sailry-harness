package live

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	desktopplugins "github.com/sailry/sailry-harness/internal/desktop/plugins"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type pluginScopeKey struct {
	node         protocol.NodeID
	surface      string
	worktree     string
	session      string
	presentation string
}

type pluginMountKey struct {
	scope pluginScopeKey
	role  string
	name  string
}

type pluginViewFailure struct {
	reference protocol.PluginReference
	code      protocol.ErrorCode
	title     string
}

type pluginViewChange uint8

const (
	pluginSlotsChanged pluginViewChange = 1 << iota
	pluginShellChanged
)

type pluginViewState struct {
	overlays                                 *ui.Signal[struct{}]
	accounts                                 []*pluginRailAccount
	published                                *pluginMountedView
	drawNavigation, drawHeading, drawDetails func(*ui.Context)
	slots                                    *ui.Signal[struct{}]
	pending                                  pluginViewChange
	mounts                                   map[pluginMountKey]*pluginMountedView
	registries                               map[pluginScopeKey]*pluginContributionOwner
	drafts                                   map[string]*viewmodel.Conversation
	navigation                               map[string]pluginNavigationEntry
	panels                                   map[panel.Kind]pluginPanelEntry
	settings                                 map[settings.Section]pluginSettingsEntry
	schemas                                  map[settings.Section]*pluginSchemaSettings
	failures                                 map[pluginMountKey]pluginViewFailure
	icons                                    map[string]*ui.SVG
	iconFailures                             map[string]bool
	generation                               uint64
	closed                                   bool
	// locale is the window's resolved catalog, which package text follows.
	locale string
	// remounts are the bundles of the usage pages the Demo mode switch
	// disposed (demoChanged), which their next mounts take.
	remounts map[pluginMountKey]protocol.PluginDesktopBundle
	// demoBundles retains the immutable bundle of a statistics package read
	// before Demo mode unmounts live conversation views, so Demo mode reuses
	// it without sending read_plugin_view to the Node.
	demoBundles map[pluginDemoBundleKey]protocol.PluginDesktopBundle
	// sshDirectories caches recent SSH sidebar directory listings across
	// navigation switches so returning to the SSH panel renders immediately.
	sshDirectories *desktopplugins.SshDirectoryCache
	projectionKey  pluginViewsProjectionKey
}

type pluginViewsProjectionKey struct {
	valid            bool
	delivered        uint64
	locale           string
	viewPresent      bool
	rootConnected    bool
	rootRevision     uint64
	workspace        *Runtime
	workspaceConn    bool
	workspaceRev     uint64
	workspaceTree    protocol.WorktreeID
	selected         *Runtime
	selectedConn     bool
	selectedRev      uint64
	activeSection    settings.Section
	rootCatalog      *protocol.PluginInfo
	rootCatalogLen   int
	workCatalog      *protocol.PluginInfo
	workCatalogLen   int
	selCatalog       *protocol.PluginInfo
	selCatalogLen    int
	iconCount        int
	iconFailureCount int
}

func pluginCatalogSliceRef(catalog []protocol.PluginInfo) (*protocol.PluginInfo, int) {
	if len(catalog) == 0 {
		return nil, 0
	}
	return &catalog[0], len(catalog)
}

func (r *Runtime) pluginViewsProjectionKey(view *ui.Context) pluginViewsProjectionKey {
	root := r.localRuntime()
	state := root.pluginViews
	workspace := root.selectedRuntime()
	selected := root.packageOwner()
	rootCatalog := root.pluginViewCatalog(root)
	workCatalog := rootCatalog
	if workspace != root {
		workCatalog = root.pluginViewCatalog(workspace)
	}
	selCatalog := rootCatalog
	if selected == workspace {
		selCatalog = workCatalog
	} else if selected != root {
		selCatalog = root.pluginViewCatalog(selected)
	}
	key := pluginViewsProjectionKey{
		valid:         true,
		delivered:     root.delivered,
		locale:        root.packageLocale(),
		viewPresent:   view != nil,
		rootConnected: root.controller.Connected(),
		rootRevision:  root.controller.Revision(),
		workspace:     workspace,
		selected:      selected,
		activeSection: root.App.Settings.Section,
	}
	key.rootCatalog, key.rootCatalogLen = pluginCatalogSliceRef(rootCatalog)
	key.workCatalog, key.workCatalogLen = pluginCatalogSliceRef(workCatalog)
	key.selCatalog, key.selCatalogLen = pluginCatalogSliceRef(selCatalog)
	if workspace != nil {
		key.workspaceConn = workspace.controller.Connected()
		key.workspaceRev = workspace.controller.Revision()
		if workspace.workspace != nil {
			key.workspaceTree = workspace.workspace.selected
		}
	}
	if selected != nil {
		key.selectedConn = selected.controller.Connected()
		key.selectedRev = selected.controller.Revision()
	}
	if state != nil {
		key.iconCount = len(state.icons)
		key.iconFailureCount = len(state.iconFailures)
	}
	return key
}

type pluginDemoBundleKey struct {
	owner   *Runtime
	pkg     protocol.PluginReference
	surface string
}

type pluginMountedView struct {
	key            pluginMountKey
	owner          *Runtime
	info           protocol.PluginInfo
	scope          protocol.PluginContext
	locale         string
	generation     uint64
	ctx            context.Context
	cancel         context.CancelFunc
	registry       *desktopplugins.Registry
	hooks          desktopplugins.ContributionHooks
	link           *mountedPluginLink
	appNavigation  *shell.AppActionSource
	host           *desktopplugins.Host
	demoFrame      func()
	runtime        *desktopplugins.Runtime
	mounted        *desktopplugins.Mounted
	components     []desktopplugins.NativeComponent
	headerFilters  map[string]*pluginHeaderFilterState
	headerOverflow bool
	headerBody     string
	// details is what the page's Workspace gave the right column in the
	// frame being drawn.
	details            func(*ui.Context) error
	navigation         func(*ui.Context) error
	workspaceLayout    func() desktopplugins.WorkspaceLayout
	projectedWorkspace desktopplugins.WorkspaceLayout
	// detailsHeading is what those details gave the column's header.
	detailsHeading  func() func(*ui.Context) error
	activityVisible func(bool)
	loading         bool
	failure         error
	failureTitle    string
	reported        bool
	seen            bool
	visits          int
	prompts         func(*ui.Context)
	disconnected    bool
	mountedAt       time.Time
	providerWarmed  bool
	warmupTimer     *time.Timer
	// bundle is the package's immutable view as mounted, which a demo
	// conversation's mount of the package takes over (ensurePluginView).
	bundle *protocol.PluginDesktopBundle
}

func pluginScopeIdentity(node protocol.NodeID, scope protocol.PluginContext) pluginScopeKey {
	key := pluginScopeKey{node: node, surface: scope.Surface.Kind}
	if scope.Worktree != nil {
		key.worktree = scope.Worktree.String()
	}
	if scope.Session != nil {
		key.session = scope.Session.String()
	}
	return key
}

func (r *Runtime) initPluginViews() {
	if r.parent != nil || r.pluginViews != nil {
		return
	}
	r.pluginViews = &pluginViewState{
		mounts:         map[pluginMountKey]*pluginMountedView{},
		registries:     map[pluginScopeKey]*pluginContributionOwner{},
		drafts:         map[string]*viewmodel.Conversation{},
		navigation:     map[string]pluginNavigationEntry{},
		settings:       map[settings.Section]pluginSettingsEntry{},
		schemas:        map[settings.Section]*pluginSchemaSettings{},
		failures:       map[pluginMountKey]pluginViewFailure{},
		icons:          map[string]*ui.SVG{},
		iconFailures:   map[string]bool{},
		sshDirectories: desktopplugins.NewSshDirectoryCache(nil),
	}
	r.App.RailBottomSlots = append(r.App.RailBottomSlots, shell.RailBottomSlot{ID: "plugin-accounts", Order: 10, Render: r.renderPluginAccounts})
	r.App.Hooks.SelectPlugin = r.selectPluginView
	r.App.Hooks.PluginPage = r.renderPluginPage
	r.App.Hooks.PluginHeader = r.renderPluginHeader
	r.App.Hooks.PluginHeaderKey = r.pluginHeaderKey
	r.App.Hooks.DemoChanged = r.demoChanged
}

func (r *Runtime) closePluginViews() {
	root := r.localRuntime()
	state := root.pluginViews
	if state == nil {
		return
	}
	if r.parent == nil {
		state.closed = true
		state.sshDirectories.Clear()
		clear(state.icons)
		clear(state.iconFailures)
		root.showPluginDetails(nil)
	} else {
		state.sshDirectories.InvalidateNode(r.controller.Target())
	}
	for key, mounted := range state.mounts {
		if r.parent == nil || mounted.owner == r {
			root.dropPluginView(mounted, true)
			delete(state.mounts, key)
		}
	}
	for key, owner := range state.registries {
		if r.parent == nil || owner.owner == r {
			_ = owner.registry.Close()
			delete(state.registries, key)
		}
	}
	for section, schema := range state.schemas {
		if r.parent == nil || schema.owner == r {
			root.closePluginSchema(section, schema)
		}
	}
	for key := range state.demoBundles {
		if r.parent == nil || key.owner == r {
			delete(state.demoBundles, key)
		}
	}
}

// Keep the latest slot and header snapshots available to the rest of this
// frame, but never invalidate an owner while it is drawing the plugin.
func (r *Runtime) invalidatePluginViews(change pluginViewChange) {
	state := r.pluginViews
	if state == nil || state.closed {
		return
	}
	queued := state.pending != 0
	state.pending |= change
	if queued {
		return
	}
	// Publish after the page and its sibling slots have all been drawn. A
	// slot-only change must not wake the entire window or pump the scripts.
	r.App.AfterPresentation(func() {
		pending := state.pending
		state.pending = 0
		if state.closed || state != r.pluginViews {
			return
		}
		if pending&pluginSlotsChanged != 0 && state.slots != nil {
			state.slots.Notify()
		}
		if pending&pluginShellChanged != 0 {
			r.App.Notify()
		}
	})
}

func (r *Runtime) pluginViewsFrame(view *ui.Context) {
	if r.parent != nil {
		return
	}
	r.initPluginViews()
	state := r.pluginViews
	if state == nil || state.closed {
		return
	}
	state.locale = i18n.Match(view.Locale())
	r.ensureWarmProviderSlot()
	for _, owner := range state.registries {
		owner.menu = false
		owner.seen = owner.visits > 0 || owner.scope.Surface.Kind == "composer" && r.App.HasComposerRegistry(owner.registry) ||
			owner.scope.Surface.Kind == "provider" && providerSlotShown(r.providerSettingsScope(), owner.owner, r.App.Settings.DemoMode || r.App.DemoOn())
		if !rootPluginRegistryCurrent(r, owner) {
			r.closePluginRegistry(owner)
			continue
		}
		r.syncPluginRegistry(view, owner)
	}
	r.projectMenuRegistries()
	if key := r.pluginViewsProjectionKey(view); state.projectionKey != key {
		r.projectPluginViews(view)
	}
	for section, schema := range state.schemas {
		// Re-entering a failed settings page is an explicit read attempt.
		if !rootPluginSchemaCurrent(r, section, schema) || schema.failure != nil &&
			(r.App.Page != shell.SettingsPage || r.App.Settings.Section != section) {
			r.closePluginSchema(section, schema)
		}
	}
	if r.App.PluginFeature() == "" {
		r.showPluginDetails(nil)
	}
	for key := range state.demoBundles {
		if key.owner == nil || !slices.ContainsFunc(key.owner.snapshot().Plugins, func(summary protocol.PluginSummary) bool {
			return packageReference(summary) == key.pkg
		}) {
			delete(state.demoBundles, key)
		}
	}
	for key, mounted := range state.mounts {
		if !mounted.owner.controller.Connected() {
			r.disconnectPluginView(mounted)
		} else if mounted.disconnected {
			r.dropPluginView(mounted, false)
			delete(state.mounts, key)
			continue
		}
		if !r.pluginViewCurrent(mounted) {
			r.dropPluginView(mounted, mounted.owner.controller.Connected())
			delete(state.mounts, key)
			continue
		}
		if mounted.mounted != nil {
			if mounted.demoFrame != nil && !mounted.disconnected {
				mounted.demoFrame()
			} else if mounted.host != nil && !mounted.disconnected {
				native := mounted.host.Native()
				if native.Frame != nil {
					native.Frame(view)
				}
			}
			if err := mounted.mounted.Pump(); err != nil {
				r.failPluginView(view, mounted, err, "plugin_callback_failed")
			}
		}
		if mounted.failure != nil {
			if !mounted.reported {
				r.failPluginView(view, mounted, mounted.failure, mounted.failureTitle)
			}
			if key.role == "settings" && r.activeFailedPluginSettingsView() != mounted {
				delete(state.mounts, key)
			}
		}
	}
}

func (r *Runtime) pluginViewsAfterFrame() {
	if r.parent != nil || r.pluginViews == nil {
		return
	}
	for _, owner := range r.pluginViews.registries {
		// Session watches can rebind or leave the tree after pluginViewsFrame.
		// Retiring a live registry here wakes its own projection and mounts
		// the same scripts again on every delivery.
		if owner.scope.Surface.Kind == "composer" {
			owner.seen = owner.visits > 0 || r.App.HasComposerRegistry(owner.registry)
		}
		if !owner.seen && owner.intents.Load() == 0 && owner.scope.Surface.Kind != "provider" {
			r.closePluginRegistry(owner)
		}
	}
	for _, mounted := range r.pluginViews.mounts {
		visible := mounted.seen
		if mounted.key.role == "contribution" {
			if owner := r.pluginViews.registries[mounted.key.scope]; owner != nil {
				visible = owner.seen
				if owner.scope.Surface.Kind == "provider" && !visible {
					visible = r.providerSlotNeedsBackgroundVisible(owner, mounted)
				}
			}
		}
		if mounted.host != nil {
			mounted.host.SetVisible(visible)
		}
		r.syncMountedPluginLink(mounted, visible)
		r.syncMountedPluginAppNavigation(mounted, visible)
		if mounted.activityVisible != nil {
			mounted.activityVisible(visible && mounted.key.role == "navigation")
		}
	}
}

func pluginViewScopeExists(owner *Runtime, scope protocol.PluginContext) bool {
	if scope.Session != nil {
		session, exists := owner.sessionWithID(*scope.Session)
		if !exists || scope.Worktree != nil && session.Worktree != *scope.Worktree {
			return false
		}
		if scope.Surface.Kind == "composer" && delegated(session) && !owner.childComposerOpen(session) {
			return false
		}
	}
	if scope.Worktree != nil {
		for _, worktree := range owner.snapshot().Worktrees {
			if worktree.ID == *scope.Worktree {
				return true
			}
		}
		return false
	}
	return true
}

// sessionWithID is session for an identifier the caller already holds; each
// frame checks every mounted scope this way.
func (r *Runtime) sessionWithID(id protocol.SessionID) (protocol.Session, bool) {
	if len(r.admittedSessions) != 0 {
		return r.session(id.String())
	}
	sessions := r.snapshot().Sessions
	for i := range sessions {
		if sessions[i].ID == id {
			return sessions[i], true
		}
	}
	return protocol.Session{}, false
}

func (r *Runtime) pluginViewCurrent(mounted *pluginMountedView) bool {
	root := r.localRuntime()
	if root.pluginViews == nil || root.pluginViews.closed || root.pluginViews.mounts[mounted.key] != mounted ||
		mounted.ctx.Err() != nil && mounted.failure == nil && !mounted.disconnected || mounted.locale != root.packageLocale() ||
		!mounted.owner.controller.Connected() && !mounted.disconnected || !pluginViewScopeExists(mounted.owner, mounted.scope) {
		return false
	}
	if mounted.key.role == accountMenuRole {
		a := root.pluginViews.railAccount(mounted.scope.Package)
		if a == nil || !a.open || root.App.DemoOn() || mounted.owner != root || !root.controller.Connected() {
			return false
		}
	}
	if mounted.key.role == "settings" && !root.pluginSettingsRetained(mounted) {
		return false
	}
	if mounted.key.role == "navigation" && !root.pluginNavigationRetained(mounted) {
		return false
	}
	if mounted.key.role == "panel" && !root.pluginPanelRetained(mounted) {
		return false
	}
	if mounted.disconnected {
		return true
	}
	if mounted.key.role == "contribution" {
		owner := root.pluginViews.registries[mounted.key.scope]
		if owner == nil || !rootPluginRegistryCurrent(root, owner) {
			return false
		}
	}
	snapshot := mounted.owner.snapshot()
	if mounted.host != nil {
		mounted.host.ObserveSettings(snapshot.Plugins, true)
	}
	for _, summary := range snapshot.Plugins {
		if summary.Name != mounted.scope.Package.Name {
			continue
		}
		if summary.Compatibility.Kind != "compatible" || !summary.Enabled && mounted.scope.Surface.Kind != "settings" {
			return false
		}
		if packageReference(summary) != mounted.scope.Package {
			return mounted.host != nil && summary.Digest == mounted.scope.Package.Digest && mounted.host.RetainSettings()
		}
		return true
	}
	return false
}

func (r *Runtime) ensurePluginView(view *ui.Context, owner *Runtime, info protocol.PluginInfo, scope protocol.PluginContext, role string, registry *desktopplugins.Registry) *pluginMountedView {
	root := r.localRuntime()
	root.initPluginViews()
	if root.pluginViews == nil || root.pluginViews.closed || owner == nil || !pluginViewScopeExists(owner, scope) {
		return nil
	}
	scope.Package = packageReference(info.Summary)
	key := pluginMountKey{scope: pluginScopeIdentity(owner.controller.Target(), scope), role: role, name: scope.Package.Name}
	if registry != nil {
		for identity, contributions := range root.pluginViews.registries {
			if contributions.registry == registry {
				key.scope = identity
				break
			}
		}
	}
	if mounted := root.pluginViews.mounts[key]; mounted != nil {
		if mounted.owner == owner && root.pluginViewCurrent(mounted) {
			return mounted
		}
		root.dropPluginView(mounted, true)
		delete(root.pluginViews.mounts, key)
	}
	if !owner.controller.Connected() {
		return nil
	}
	ctx, cancel := context.WithCancel(owner.ctx)
	root.pluginViews.generation++
	mounted := &pluginMountedView{
		key: key, owner: owner, info: info, scope: scope, locale: root.packageLocale(),
		generation: root.pluginViews.generation, ctx: ctx, cancel: cancel, registry: registry,
		loading: true,
	}
	root.pluginViews.mounts[key] = mounted
	if registry != nil && info.Extension != nil {
		declarations := info.Extension.Ui
		var hidden []string
		if scope.Surface.Kind == "provider" || scope.Surface.Kind == "project" {
			declarations = pluginViewDeclarations(declarations, scope.Surface.Kind)
		}
		if scope.Surface.Kind == "project" {
			for _, declaration := range declarations {
				if !root.pluginViewShows(info, declaration, scope.Surface.Kind) {
					hidden = append(hidden, declaration.ID)
				}
			}
		}
		hooks, err := registry.Hooks(scope.Package, declarations, hidden...)
		if err != nil {
			root.failPluginView(view, mounted, err, "plugin_initialization_failed")
			return mounted
		}
		mounted.hooks = hooks
		_ = registry.SetActivity(scope.Package, false, false)
	}
	// The package is immutable, so a bundle read once is mounted again
	// without asking the Node.
	remount := func(bundle protocol.PluginDesktopBundle) *pluginMountedView {
		root.enqueue(func(current *ui.Context) {
			if mounted.ctx.Err() != nil || !root.pluginViewCurrent(mounted) {
				return
			}
			mounted.loading = false
			root.mountPluginView(current, mounted, bundle)
		})
		return mounted
	}
	// A usage page the Demo mode switch disposed takes the bundle it had.
	if bundle, kept := root.pluginViews.remounts[key]; kept {
		delete(root.pluginViews.remounts, key)
		if bundle.Package == scope.Package {
			return remount(bundle)
		}
	}
	// A demo conversation's mount takes the bundle another mount of the
	// package read: the demo asks the Node nothing it has answered.
	if strings.HasPrefix(key.scope.presentation, pluginDemoPresentation) {
		if bundle, cached := root.pluginViews.demoBundles[pluginDemoBundleKey{owner: owner, pkg: scope.Package, surface: scope.Surface.Kind}]; cached && bundle.Package == scope.Package {
			return remount(bundle)
		}
		for _, other := range root.pluginViews.mounts {
			if other == mounted || other.bundle == nil || other.owner != owner || other.scope.Package != scope.Package ||
				other.scope.Surface.Kind != scope.Surface.Kind {
				continue
			}
			return remount(*other.bundle)
		}
	}
	if !owner.async(func() {
		output, err := owner.controller.Do(ctx, protocol.Command{Kind: "read_plugin_view", Data: protocol.CommandReadPluginViewPayload{
			Package: scope.Package, Surface: scope.Surface,
		}})
		bundle, valid := detail[protocol.PluginDesktopBundle](output.Data)
		if err == nil && (output.Kind != "plugin_view" || !valid || bundle.Package != scope.Package) {
			err = errors.New("unexpected immutable plugin view response")
		}
		root.enqueue(func(current *ui.Context) {
			if mounted.disconnected || mounted.ctx.Err() != nil || !root.pluginViewCurrent(mounted) {
				return
			}
			mounted.loading = false
			if err != nil {
				root.failPluginView(current, mounted, err, "plugin_initialization_failed")
				return
			}
			root.mountPluginView(current, mounted, bundle)
		})
	}) {
		root.dropPluginView(mounted, true)
		delete(root.pluginViews.mounts, key)
		return nil
	}
	return mounted
}

func (r *Runtime) mountPluginView(view *ui.Context, mounted *pluginMountedView, bundle protocol.PluginDesktopBundle) {
	root := r.localRuntime()
	mounted.bundle = &bundle
	if demoStatisticsContribution(mounted.info) {
		if root.pluginViews.demoBundles == nil {
			root.pluginViews.demoBundles = map[pluginDemoBundleKey]protocol.PluginDesktopBundle{}
		}
		root.pluginViews.demoBundles[pluginDemoBundleKey{owner: mounted.owner, pkg: mounted.scope.Package, surface: mounted.scope.Surface.Kind}] = bundle
	}
	if id, demo := strings.CutPrefix(mounted.key.scope.presentation, pluginDemoPresentation); demo {
		if mounted.hooks.Publish == nil || !demoStatisticsContribution(mounted.info) {
			root.failPluginView(view, mounted, errors.New("demo statistics requires read-only metric declarations"), "plugin_initialization_failed")
			return
		}
		root.startPluginView(view, mounted, bundle, root.demoStatisticsBindings(mounted, id))
		return
	}
	presentation := mounted.key.scope.presentation
	if mounted.key.role == accountMenuRole {
		presentation = accountMenuRole
	}
	native := mounted.owner.pluginNativeResourceBinding(mounted.ctx, mounted.scope, presentation, nil, func(state *pluginNativeState) { mounted.prompts = state.mountPrompts })
	if native == nil {
		r.failPluginView(view, mounted, errors.New("plugin native services are unavailable"), "plugin_initialization_failed")
		return
	}
	bindPluginPanes(native, func() bool { return root.openPluginPanel(mounted.scope.Package) })
	native.InvokeAppAction = mounted.invokeAppAction
	mounted.activityVisible = root.bindPluginActivity(mounted, native)
	mounted.activityVisible(mounted.key.role == "navigation" && mounted.seen)
	native.Invalidate = root.wake
	native.Header = func(content json.RawMessage) error {
		_, err := decodePluginHeader(content)
		if err == nil && mounted.headerBody != string(content) {
			mounted.headerBody = string(content)
			root.invalidatePluginViews(pluginShellChanged)
		}
		return err
	}
	if mounted.key.role == "navigation" {
		var slots uint64
		publish := func() {
			if mounted.seen && root.App.Page == shell.PluginPage && root.pluginViews.mounts[mounted.key] == mounted && root.pluginNavigationRetained(mounted) {
				root.showPluginDetails(mounted)
				if revision := native.WorkspaceSlotRevision(); revision != slots {
					slots = revision
					root.invalidatePluginViews(pluginSlotsChanged)
				}
			}
		}
		native.Details = func(render func(*ui.Context) error) { mounted.details = render; publish() }
		native.Navigation = func(render func(*ui.Context) error) { mounted.navigation = render; publish() }
		mounted.workspaceLayout = native.WorkspaceLayout
		mounted.detailsHeading = native.DetailsHeading
	}
	post := native.Post
	native.Post = func(operation func(*ui.Context)) bool {
		if mounted.ctx.Err() != nil {
			return false
		}
		return post(func(current *ui.Context) {
			if mounted.ctx.Err() == nil && root.pluginViewCurrent(mounted) {
				operation(current)
			}
		})
	}
	var actions []protocol.PluginAction
	var executionResources bool
	if mounted.info.Extension != nil {
		actions = mounted.info.Extension.Actions
		executionResources = mounted.info.Extension.Scope == protocol.PluginScopeHost
	}
	host := desktopplugins.NewHost(desktopplugins.HostBinding{
		Context: mounted.ctx, Client: mounted.owner.controller, Resources: root.controller, Scope: mounted.scope, Locale: mounted.locale,
		Actions: actions, Contributions: mounted.hooks, Native: native,
		ExecutionResources: executionResources,
		ReadFiles:          slices.Contains(actions, protocol.PluginActionReadFiles),
		UsageSources:       root.pluginUsageSources, UsageChanges: root.pluginUsageChanges(mounted.ctx),
		UsageSample:       root.pluginUsageSample(),
		SshDirectoryCache: root.pluginViews.sshDirectories,
	})
	mounted.host = host
	modules, err := host.Modules()
	if err != nil {
		r.failPluginView(view, mounted, err, "plugin_initialization_failed")
		return
	}
	components, err := desktopplugins.NativeComponents(host.Native())
	if err != nil {
		r.failPluginView(view, mounted, err, "plugin_initialization_failed")
		return
	}
	mounted.components = components
	if native.Frame != nil {
		native.Frame(view)
	}
	root.startPluginView(view, mounted, bundle, desktopplugins.RuntimeBindings{Modules: modules, Components: components, BindActions: host.Native().BindActions})
}

func (r *Runtime) startPluginView(view *ui.Context, mounted *pluginMountedView, bundle protocol.PluginDesktopBundle, bindings desktopplugins.RuntimeBindings) {
	bindings.Contributions, bindings.Invalidate = mounted.hooks, r.wake
	bindings.Post = func(operation func()) {
		r.enqueue(func(*ui.Context) {
			if mounted.ctx.Err() == nil && r.pluginViewCurrent(mounted) {
				operation()
			}
		})
	}
	runtime, err := desktopplugins.NewRuntime(bindings)
	if err != nil {
		r.failPluginView(view, mounted, err, "plugin_initialization_failed")
		return
	}
	mounted.runtime = runtime
	// The entry is noted before the view exists, as the reference does: the
	// view's first change already carries it. Noted after the mount it is a
	// second change, and the view loads everything twice.
	if mounted.host != nil {
		mounted.host.Enter()
	}
	mounted.mounted, err = runtime.Mount(bundle, mounted.scope)
	if err != nil {
		r.failPluginView(view, mounted, err, "plugin_initialization_failed")
		return
	}
	mounted.mountedAt = time.Now()
	mounted.providerWarmed = false
	if mounted.key.role == "contribution" && mounted.scope.Surface.Kind == "provider" {
		if mounted.warmupTimer != nil {
			mounted.warmupTimer.Stop()
		}
		mounted.warmupTimer = time.AfterFunc(providerSlotWarmupBudget, r.localRuntime().wake)
	}
	if mounted.registry != nil {
		_ = mounted.registry.SetActivity(mounted.scope.Package, true, false)
	}
	r.bindMountedPluginLink(mounted)
	delete(r.pluginViews.failures, mounted.key)
}

func (r *Runtime) dropPluginView(mounted *pluginMountedView, forget bool) {
	mounted.releasePluginLink()
	mounted.link = nil
	mounted.releaseAppNavigation()
	if mounted.activityVisible != nil {
		mounted.activityVisible(false)
		mounted.activityVisible = nil
	}
	if mounted.warmupTimer != nil {
		mounted.warmupTimer.Stop()
		mounted.warmupTimer = nil
	}
	mounted.cancel()
	if mounted.runtime != nil {
		_ = mounted.runtime.Close()
		mounted.runtime, mounted.mounted = nil, nil
	}
	if mounted.host != nil {
		_ = mounted.host.Close()
		mounted.host = nil
	}
	mounted.bundle = nil
	mounted.demoFrame = nil
	mounted.components = nil
	mounted.prompts = nil
	mounted.headerFilters, mounted.headerBody, mounted.headerOverflow = nil, "", false
	mounted.details, mounted.navigation, mounted.detailsHeading, mounted.workspaceLayout = nil, nil, nil, nil
	mounted.projectedWorkspace = desktopplugins.WorkspaceLayout{}
	mounted.loading = false
	if forget {
		delete(r.localRuntime().pluginViews.failures, mounted.key)
	}
	if mounted.registry != nil {
		if forget {
			_, _ = mounted.registry.Hooks(mounted.scope.Package, nil)
		} else {
			_ = mounted.registry.SetActivity(mounted.scope.Package, false, mounted.failure != nil)
		}
	}
}

func (r *Runtime) disconnectPluginView(mounted *pluginMountedView) {
	if mounted.disconnected || mounted.failure != nil {
		return
	}
	mounted.releasePluginLink()
	mounted.releaseAppNavigation()
	if views := r.localRuntime().pluginViews; views != nil && mounted.owner != nil {
		views.sshDirectories.InvalidateNode(mounted.owner.controller.Target())
	}
	mounted.disconnected = true
	mounted.loading = false
	if mounted.activityVisible != nil {
		mounted.activityVisible(false)
	}
	if mounted.host != nil {
		_ = mounted.host.Disconnect()
	}
	mounted.cancel()
	if mounted.mounted != nil {
		mounted.mounted.Suspend()
	}
	if mounted.registry != nil {
		_ = mounted.registry.SetActivity(mounted.scope.Package, false, false)
	}
}

func (r *Runtime) failPluginView(view *ui.Context, mounted *pluginMountedView, failure error, title string) {
	mounted.failure = failure
	mounted.failureTitle = title
	r.dropPluginView(mounted, false)
	if mounted.registry != nil {
		_ = mounted.registry.SetActivity(mounted.scope.Package, false, true)
	}
	if view == nil || mounted.reported {
		return
	}
	mounted.reported = true
	signature := pluginViewFailure{reference: mounted.scope.Package, code: faultCode(failure), title: title}
	root := r.localRuntime()
	if previous, exists := root.pluginViews.failures[mounted.key]; exists && previous == signature {
		return
	}
	root.pluginViews.failures[mounted.key] = signature
	// A view that could not start is the Node's notice too; a callback's
	// failure is reported by the Node that ran it.
	if title == "plugin_initialization_failed" && mounted.owner != nil && !strings.HasPrefix(mounted.key.scope.presentation, pluginDemoPresentation) {
		mounted.owner.reportDiagnostic(pluginDiagnostic(protocol.NotificationSystemSystemSourcePluginInitialization,
			signature.code, mounted.scope.Package.Name, mounted.info.Summary.Version, "view_initialize", mounted.scope))
	}
	kit.Error(view, i18n.T(view, title), failure.Error())
}

// The runtime owns script updates. Only replacing or completing a bundle
// changes this branch; model notifications do not rebuild its native children.
type pluginPresentation struct {
	view            *pluginMountedView
	loaded          *desktopplugins.Mounted
	failed, offline bool
}

func pluginPresentationOf(m *pluginMountedView) pluginPresentation {
	if m == nil {
		return pluginPresentation{}
	}
	return pluginPresentation{m, m.mounted, m.failure != nil, m.disconnected}
}

// Do not restart a retiring branch when the shell has already selected a
// different route but has not yet disposed its previous children.
func (r *Runtime) pluginViewRequested(key pluginMountKey, ref protocol.PluginReference) bool {
	switch key.role {
	case accountMenuRole:
		a := r.pluginViews.railAccount(ref)
		return a != nil && a.open
	case "navigation":
		return r.pluginViews.navigation[r.App.PluginFeature()].scope.Package == ref
	case "settings":
		return r.App.Page == shell.SettingsPage && r.pluginViews.settings[r.App.Settings.Section].scope.Package == ref
	}
	return false
}

func (r *Runtime) presentPluginView(view *ui.Context, owner *Runtime, info protocol.PluginInfo, scope protocol.PluginContext, role string, draw func(*pluginMountedView)) {
	key := pluginMountKey{scope: pluginScopeIdentity(owner.controller.Target(), scope), role: role, name: info.Summary.Name}
	r.ensurePluginView(view, owner, info, scope, role, nil)
	ui.DynamicOn(func() pluginPresentation {
		r.App.Observe()
		return pluginPresentationOf(r.pluginViews.mounts[key])
	}, func(p pluginPresentation) {
		if p.view == nil && !r.pluginViews.closed && owner.controller.Connected() && r.pluginViewRequested(key, scope.Package) {
			// A retry or a reconnect can discard the mount without changing the route.
			if m := r.ensurePluginView(view, owner, info, scope, role, nil); m != nil {
				r.invalidatePluginViews(pluginShellChanged)
				return
			}
		}
		draw(p.view)
	})
}

func (r *Runtime) renderMountedPlugin(view *ui.Context, mounted *pluginMountedView) bool {
	if mounted == nil || !r.pluginViewCurrent(mounted) {
		return false
	}
	mounted.visits++
	mounted.seen = true
	ui.OnCleanup(func() {
		mounted.visits--
		mounted.seen = mounted.visits > 0
		if !mounted.seen && mounted.key.role == "contribution" {
			r.pluginViews.updateOverlays()
		}
	})
	if mounted.mounted == nil || mounted.failure != nil {
		// A mount takes a few frames; a spinner would only flash. A failed
		// view draws nothing either: its toast reports the failure.
		return false
	}
	if mounted.prompts != nil {
		mounted.prompts(view)
	}
	loaded := mounted.mounted
	_, err := loaded.Render(view)
	if err != nil {
		// Close releases reactive controls and reports a toast. Neither belongs
		// in the render that detected the failure.
		mounted.failure, mounted.failureTitle = err, "plugin_callback_failed"
		view.Post(func() {
			if mounted.mounted == loaded && !mounted.reported && !mounted.disconnected && r.pluginViewCurrent(mounted) {
				r.failPluginView(view, mounted, err, "plugin_callback_failed")
			}
		})
		return false
	}
	return true
}

// pluginViewCatalog is the owner's package catalog. Callers share it and
// must not modify it.
func (r *Runtime) pluginViewCatalog(owner *Runtime) []protocol.PluginInfo {
	return owner.pluginViewList()
}

// pluginViewInfos are the installed packages whose information this Runtime
// has read, at the Node's current version; it reads those it lacks.
func (owner *Runtime) pluginViewInfos() iter.Seq[protocol.PluginInfo] {
	return slices.Values(owner.pluginViewList())
}

// pluginCatalogKey is what the package catalog is derived from: package
// information only changes by delivered results.
type pluginCatalogKey struct {
	packages            *packageState
	revision, delivered uint64
	connected           bool
}

// Installed metadata is immutable. A new read can replace capabilities or
// skills even at the same version, so compare all its references. Only the
// summary comes from a separately copied Node snapshot.
func samePluginViewInfo(a, b *protocol.PluginInfo) bool {
	if a.Requirements != b.Requirements || a.UpdateSource != b.UpdateSource || a.ReleaseNotes != b.ReleaseNotes ||
		a.Origin != b.Origin || a.Icon != b.Icon || a.Skill != b.Skill || a.McpSource != b.McpSource ||
		a.Extension != b.Extension || a.Settings != b.Settings || !samePluginItems(a.Versions, b.Versions) ||
		!samePluginItems(a.Skills, b.Skills) || !samePluginItems(a.Mcp, b.Mcp) || !samePluginItems(a.Issues, b.Issues) {
		return false
	}
	if a.Summary.Compatibility.Data == nil && b.Summary.Compatibility.Data == nil && a.Summary == b.Summary {
		return true
	}
	return equalProtocolValue(reflect.ValueOf(&a.Summary).Elem(), reflect.ValueOf(&b.Summary).Elem())
}

func samePluginItems[T any](a, b []T) bool {
	return len(a) == len(b) && (a == nil) == (b == nil) && (len(a) == 0 || &a[0] == &b[0])
}

// pluginViewList builds the catalog once per change: views, menus and
// composer projections read it several times a frame.
func (owner *Runtime) pluginViewList() []protocol.PluginInfo {
	if owner == nil {
		return nil
	}
	if owner.packages == nil {
		owner.packages = newPackageState()
	}
	key := pluginCatalogKey{owner.packages, owner.controller.Revision(), owner.localRuntime().delivered, owner.controller.Connected()}
	if owner.pluginCatalogKey == key {
		return owner.pluginCatalog
	}
	// A delivery can concern any session. Still check for missing packages
	// and pending reads, but only allocate a new catalog at the first change.
	summaries := owner.snapshot().Plugins
	previous := owner.pluginCatalog
	var catalog []protocol.PluginInfo
	matched := 0
	for _, summary := range summaries {
		if removed, exists := owner.packages.removed[summary.Name]; exists && summary.Revision <= removed {
			continue
		}
		info, exists := owner.packages.infos[summary.Name]
		if (!exists || !samePackageVersion(info.Summary, summary)) && owner.controller.Connected() && !owner.packages.reads[summary.Name] {
			if version := packageVersion(summary); owner.packages.failures[summary.Name] != version {
				owner.readPackage(summary.Name, version, nil)
			}
		}
		if !exists || info.Summary.Digest != summary.Digest {
			continue
		}
		info.Summary = summary
		if catalog == nil {
			if matched < len(previous) && samePluginViewInfo(&previous[matched], &info) {
				matched++
				continue
			}
			catalog = make([]protocol.PluginInfo, matched, len(summaries))
			copy(catalog, previous[:matched])
		}
		catalog = append(catalog, info)
	}
	if catalog == nil {
		if matched == len(previous) {
			catalog = previous
		} else if matched != 0 {
			// Do not keep removed packages alive beyond the new end.
			catalog = slices.Clone(previous[:matched])
		}
	}
	owner.pluginCatalog, owner.pluginCatalogKey = slices.Clip(catalog), key
	return owner.pluginCatalog
}

const maxPluginNavIcons = 256

func (r *Runtime) pluginNavigationIcon(view *ui.Context, declaration *protocol.PluginDesktopIcon) *ui.SVG {
	if declaration == nil {
		return icons.Puzzle
	}
	root := r.localRuntime()
	body, err := json.Marshal(declaration)
	key := string(body)
	if icon := root.pluginViews.icons[key]; icon != nil {
		return icon
	}
	var icon *ui.SVG
	if err == nil {
		switch declaration.Kind {
		case "Name":
			var name string
			if json.Unmarshal(body, &name) == nil {
				icon, err = icons.Plugin(name)
			}
		case "Svg":
			var value protocol.PluginDesktopIconSvgPayload
			if err = json.Unmarshal(body, &value); err == nil {
				icon, err = ui.ParseSVG([]byte(value.Svg))
			}
		default:
			err = fmt.Errorf("unsupported plugin navigation icon")
		}
	}
	if icon == nil {
		if view != nil && !root.pluginViews.iconFailures[key] {
			if len(root.pluginViews.iconFailures) >= maxPluginNavIcons {
				clear(root.pluginViews.iconFailures)
			}
			root.pluginViews.iconFailures[key] = true
			if err == nil {
				err = errors.New("plugin navigation icon is unavailable")
			}
			root.packageReport(view, err)
		}
		return icons.Puzzle
	}
	if len(root.pluginViews.icons) >= maxPluginNavIcons {
		clear(root.pluginViews.icons)
	}
	root.pluginViews.icons[key] = icon
	return icon
}
