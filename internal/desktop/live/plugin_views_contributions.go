package live

import (
	"cmp"
	"slices"
	"strings"
	"sync/atomic"

	sty "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	desktopplugins "github.com/sailry/sailry-harness/internal/desktop/plugins"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type pluginContributionOwner struct {
	status     *pluginStatusFeed
	key        pluginScopeKey
	owner      *Runtime
	scope      protocol.PluginContext
	registry   *desktopplugins.Registry
	draft      string
	seen, menu bool
	visits     int
	queued     bool
	intents    atomic.Int32
}

func (r *Runtime) pluginComposerView(id string) *viewmodel.Conversation {
	root := r.localRuntime()
	if conversation := root.App.Data.Find(id); conversation != nil {
		return conversation
	}
	if root.pluginViews != nil {
		return root.pluginViews.drafts[id]
	}
	return nil
}

func pluginViewAccepts(surface string, slot protocol.PluginUiSlot) bool {
	switch surface {
	case "provider":
		return slot == "provider"
	case "project":
		return slot == "project" || slot == "project_menu"
	default:
		return slot != "provider" && slot != "project" && slot != "project_menu"
	}
}

func pluginViewDeclarations(declarations []protocol.PluginUiContribution, surface string) []protocol.PluginUiContribution {
	return slices.DeleteFunc(slices.Clone(declarations), func(declaration protocol.PluginUiContribution) bool {
		return !pluginViewAccepts(surface, declaration.Slot)
	})
}

func (r *Runtime) pluginViewShows(info protocol.PluginInfo, declaration protocol.PluginUiContribution, surface string) bool {
	ref := packageReference(info.Summary)
	return pluginViewAccepts(surface, declaration.Slot) && !r.legacyPluginControlReplaced(ref, declaration) && !pluginTerminalLauncher(info, declaration)
}

func (r *Runtime) pluginRegistry(scope protocol.PluginContext, presentation ...string) *desktopplugins.Registry {
	root := r.localRuntime()
	root.initPluginViews()
	if root.pluginViews == nil || root.pluginViews.closed {
		return nil
	}
	if scope.Surface.Kind == "" || scope.Surface.Kind == "workspace" {
		scope.Surface = protocol.PluginDesktopSurface{Kind: "composer"}
	}
	if scope.Surface.Kind == "project" {
		scope.Session = nil
	}
	scope.Package, scope.Invocation, scope.Turn = protocol.PluginReference{}, nil, nil
	key := pluginScopeIdentity(r.controller.Target(), scope)
	draft := ""
	if scope.Surface.Kind == "composer" && scope.Session == nil {
		draft = root.App.Sidebar.Selected
		if len(presentation) != 0 {
			draft = presentation[0]
		}
		key.presentation = draft
	}
	owner := root.pluginViews.registries[key]
	// A lookup is not a presentation. Only a new or rebound registry needs synchronization.
	changed := false
	if owner == nil {
		owner = &pluginContributionOwner{key: key, owner: r, scope: scope, draft: draft}
		// A session can arrive before its worktree. Creating a registry that
		// sync immediately retires would wake the same projection forever.
		if !rootPluginRegistryCurrent(root, owner) {
			return nil
		}
		owner.registry = desktopplugins.NewRegistry(desktopplugins.RegistryOptions{
			Node: r.controller.Target(), Context: scope, Invalidate: root.wake,
		})
		root.pluginViews.registries[key] = owner
		changed = true
	} else if owner.owner != r || owner.draft != draft {
		for mountKey, mounted := range root.pluginViews.mounts {
			if mountKey.role == "contribution" && mountKey.scope == key {
				root.dropPluginView(mounted, true)
				delete(root.pluginViews.mounts, mountKey)
			}
		}
		owner.owner, owner.scope, owner.draft = r, scope, draft
		changed = true
	}
	if changed && !owner.queued {
		owner.queued = true
		root.enqueue(func(current *ui.Context) {
			owner.queued = false
			if root.pluginViews == nil || root.pluginViews.closed || root.pluginViews.registries[key] != owner {
				return
			}
			root.syncPluginRegistry(current, owner)
		})
	}
	return owner.registry
}

func rootPluginRegistryCurrent(root *Runtime, owner *pluginContributionOwner) bool {
	if id, demo := strings.CutPrefix(owner.draft, pluginDemoPresentation); demo {
		return owner.owner == root && owner.scope.Surface.Kind == "composer" && owner.scope.Session == nil && owner.scope.Worktree == nil &&
			root.App.DemoConversation(id) != nil
	}
	if !pluginViewScopeExists(owner.owner, owner.scope) {
		return false
	}
	if owner.scope.Surface.Kind == "provider" {
		return providerSlotRetained(root.providerSettingsScope(), owner.owner, root.App.Settings.DemoMode)
	}
	if owner.draft == "" {
		return true
	}
	conversation := root.pluginComposerView(owner.draft)
	if conversation == nil {
		return false
	}
	composer := root.App.ComposerOn(conversation.Node, conversation.ID)
	current := root.conversationRuntime(conversation, composer)
	return current == owner.owner &&
		pluginScopeIdentity(current.controller.Target(), composerPluginScope(current, conversation, composer)) ==
			pluginScopeIdentity(owner.owner.controller.Target(), owner.scope)
}

func (r *Runtime) syncPluginRegistry(view *ui.Context, owner *pluginContributionOwner) {
	root := r.localRuntime()
	if root.pluginViews == nil || root.pluginViews.registries[owner.key] != owner {
		return
	}
	if !rootPluginRegistryCurrent(root, owner) {
		root.closePluginRegistry(owner)
		return
	}
	if !owner.owner.controller.Connected() {
		for _, mounted := range root.pluginViews.mounts {
			if mounted.key.role == "contribution" && mounted.key.scope == owner.key {
				root.disconnectPluginView(mounted)
			}
		}
		return
	}
	demo := strings.HasPrefix(owner.draft, pluginDemoPresentation)
	var assistant *protocol.PluginConversationBinding
	if !demo {
		if owner.scope.Session != nil && owner.scope.Surface.Kind != "project" {
			if session, exists := owner.owner.sessionWithID(*owner.scope.Session); exists {
				assistant = session.Config.Assistant
			}
		} else if owner.draft != "" {
			if conversation := root.pluginComposerView(owner.draft); conversation != nil {
				composer := root.App.ComposerOn(conversation.Node, conversation.ID)
				if config, exists := owner.owner.composerBases[composer]; exists {
					assistant = config.Assistant
				}
			}
		}
	}
	// The catalog is shared and unchanged between frames; the packages this
	// surface mounts are filtered from it in place.
	catalog := root.pluginViewCatalog(owner.owner)
	desired := func(info protocol.PluginInfo) bool {
		extension := info.Extension
		if demo && !demoStatisticsContribution(info) {
			return false
		}
		if extension == nil || extension.Desktop == nil || extension.Desktop.UiEntry == nil ||
			root.pluginViewsRetired(packageReference(info.Summary)) || !info.Summary.Enabled || info.Summary.Compatibility.Kind != "compatible" ||
			!slices.ContainsFunc(extension.Ui, func(declaration protocol.PluginUiContribution) bool {
				return root.pluginViewShows(info, declaration, owner.scope.Surface.Kind)
			}) {
			return false
		}
		if assistant == nil {
			return extension.Scope == protocol.PluginScopeHost
		}
		return assistant.Package.Name == info.Summary.Name || extension.Scope == protocol.PluginScopeHost && extension.Desktop.UiShared
	}
	for key, mounted := range root.pluginViews.mounts {
		if key.role != "contribution" || key.scope != owner.key {
			continue
		}
		index := slices.IndexFunc(catalog, func(info protocol.PluginInfo) bool { return info.Summary.Name == key.name })
		if index < 0 || !desired(catalog[index]) || packageReference(catalog[index].Summary) != mounted.scope.Package ||
			mounted.locale != root.packageLocale() {
			root.dropPluginView(mounted, true)
			delete(root.pluginViews.mounts, key)
		}
	}
	for _, info := range catalog {
		if desired(info) {
			root.ensurePluginView(view, owner.owner, info, owner.scope, "contribution", owner.registry)
		}
	}
}

func (r *Runtime) closePluginRegistry(owner *pluginContributionOwner) {
	root := r.localRuntime()
	for key, mounted := range root.pluginViews.mounts {
		if key.role == "contribution" && key.scope == owner.key {
			root.dropPluginView(mounted, true)
			delete(root.pluginViews.mounts, key)
		}
	}
	if root.App != nil && owner.scope.Surface.Kind == "composer" {
		id := owner.draft
		if id == "" && owner.scope.Session != nil {
			id = owner.scope.Session.String()
		}
		if id != "" && !strings.HasPrefix(id, pluginDemoPresentation) {
			if comp := root.App.DraftComposer(id); comp != nil {
				comp.Metrics = nil
				comp.SetPluginControls(nil)
				comp.SetPluginCommand(nil)
			}
		}
	}
	_ = owner.registry.Close()
	delete(root.pluginViews.registries, owner.key)
}

func (r *Runtime) pluginContribution(key desktopplugins.ContributionKey) (*pluginContributionOwner, *pluginMountedView) {
	root := r.localRuntime()
	if root.pluginViews == nil || root.pluginViews.closed {
		return nil, nil
	}
	for scope, owner := range root.pluginViews.registries {
		if scope.node != key.Node || scope.worktree != pluginWorktreeKey(key.Worktree) || scope.session != pluginSessionKey(key.Session) {
			continue
		}
		current, exists := owner.registry.Key(key.Package, key.ID)
		if !exists || current.Generation != key.Generation {
			continue
		}
		mounted := root.pluginViews.mounts[pluginMountKey{scope: scope, role: "contribution", name: key.Package.Name}]
		if mounted != nil && mounted.scope.Package == key.Package && root.pluginViewCurrent(mounted) {
			return owner, mounted
		}
	}
	return nil, nil
}

func pluginWorktreeKey(worktree *protocol.WorktreeID) string {
	if worktree == nil {
		return ""
	}
	return worktree.String()
}

func pluginSessionKey(session *protocol.SessionID) string {
	if session == nil {
		return ""
	}
	return session.String()
}

func (r *Runtime) registryOwner(registry *desktopplugins.Registry) *pluginContributionOwner {
	if r.pluginViews != nil {
		for _, owner := range r.pluginViews.registries {
			if owner.registry == registry {
				return owner
			}
		}
	}
	return nil
}

func (r *Runtime) holdPluginRegistry(registry *desktopplugins.Registry) {
	owner := r.registryOwner(registry)
	if owner == nil {
		return
	}
	owner.visits++
	if !owner.seen {
		owner.seen = true
		r.pluginViews.updateOverlays()
	}
	ui.OnCleanup(func() {
		owner.visits--
		if owner.visits == 0 {
			owner.seen = owner.menu
			r.pluginViews.updateOverlays()
		}
	})
}

func (r *Runtime) renderPluginContribution(view *ui.Context, key desktopplugins.ContributionKey) bool {
	owner, mounted := r.pluginContribution(key)
	if owner == nil {
		return false
	}
	root := r.localRuntime()
	root.holdPluginRegistry(owner.registry)
	ui.DynamicOn(func() pluginPresentation {
		root.App.Observe()
		_, current := r.pluginContribution(key)
		return pluginPresentationOf(current)
	}, func(p pluginPresentation) {
		if p.view != nil {
			root.renderMountedPlugin(view, p.view)
			root.pluginViews.updateOverlays()
		}
	})
	return mounted.mounted != nil
}

func (r *Runtime) retryPluginContribution(key desktopplugins.ContributionKey) bool {
	owner, mounted := r.pluginContribution(key)
	if owner == nil || mounted.failure == nil || !owner.owner.controller.Connected() {
		return false
	}
	root := r.localRuntime()
	root.enqueue(func(view *ui.Context) {
		current, captured := root.pluginContribution(key)
		if current != owner || captured != mounted {
			return
		}
		root.dropPluginView(mounted, true)
		delete(root.pluginViews.mounts, mounted.key)
		delete(root.pluginViews.failures, mounted.key)
		root.syncPluginRegistry(view, owner)
	})
	return true
}

func (state *pluginViewState) updateOverlays() {
	if state != nil && state.overlays != nil {
		state.overlays.Notify()
	}
}

func (r *Runtime) renderPluginOverlays(view *ui.Context) {
	if view == nil || r.pluginViews == nil || r.pluginViews.closed {
		return
	}
	if r.pluginViews.overlays == nil {
		// Registry and inline presenter mounts and cleanups change overlay
		// membership during tree construction, before the next model event.
		r.pluginViews.overlays = ui.NewSignal(struct{}{}).OwnedWrite()
	}
	ui.For(func() []*pluginMountedView {
		r.pluginViews.overlays.Get()
		r.App.Observe()
		var mountedViews []*pluginMountedView
		for _, mounted := range r.pluginViews.mounts {
			owner := r.pluginViews.registries[mounted.key.scope]
			if mounted.key.role != "contribution" || mounted.seen || owner == nil || !owner.seen ||
				mounted.info.Extension == nil || mounted.info.Extension.Desktop == nil || !mounted.info.Extension.Desktop.UiOverlay ||
				mounted.mounted == nil || !r.pluginViewCurrent(mounted) {
				continue
			}
			mountedViews = append(mountedViews, mounted)
		}
		slices.SortFunc(mountedViews, func(first, second *pluginMountedView) int {
			if order := cmp.Compare(first.key.scope.node.String(), second.key.scope.node.String()); order != 0 {
				return order
			}
			if order := cmp.Compare(first.key.scope.worktree, second.key.scope.worktree); order != 0 {
				return order
			}
			if order := cmp.Compare(first.key.scope.session, second.key.scope.session); order != 0 {
				return order
			}
			if order := cmp.Compare(first.key.scope.surface, second.key.scope.surface); order != 0 {
				return order
			}
			if order := cmp.Compare(first.key.scope.presentation, second.key.scope.presentation); order != 0 {
				return order
			}
			return cmp.Compare(first.key.name, second.key.name)
		})
		return mountedViews
	}, func(m *pluginMountedView) *pluginMountedView { return m }, func(mounted *pluginMountedView) {
		ui.Overlay(func() {
			ui.Box().Key([2]any{"plugin-overlay", mounted.generation}).Style(sty.Position(sty.Absolute), sty.Left(0), sty.Right(0), sty.Top(0), sty.Bottom(0)).PassThrough(true).Children(func() {
				// Overlays follow their registry. Do not count them as inline presenters.
				if mounted.prompts != nil {
					mounted.prompts(view)
				}
				if _, err := mounted.mounted.Render(view); err != nil {
					r.failPluginView(view, mounted, err, "plugin_callback_failed")
				}
			})
		})
	})
}
