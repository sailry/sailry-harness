package live

import (
	"cmp"
	"slices"

	sty "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/protocol"
)

const pluginPanelPrefix = "plugin-panel:"

type pluginPanelEntry struct {
	kind    panel.Kind
	owner   *Runtime
	info    protocol.PluginInfo
	options protocol.PluginDesktopNavigationOptions
	label   string
}

func (r *Runtime) activePluginPanelWorktree(entry pluginPanelEntry) (protocol.WorktreeID, bool) {
	root := r.localRuntime()
	if root == nil || root.App == nil {
		return protocol.WorktreeID{}, false
	}
	if entry.owner != nil && entry.owner.workspace != nil && entry.owner.workspace.selected != (protocol.WorktreeID{}) {
		return entry.owner.workspace.selected, true
	}
	return protocol.WorktreeID{}, false
}

func (r *Runtime) buildPluginPanelScope(entry pluginPanelEntry) (protocol.PluginContext, bool) {
	scope := protocol.DefaultPluginContext()
	scope.Package = packageReference(entry.info.Summary)
	scope.Surface = protocol.PluginDesktopSurface{Kind: "workspace"}
	if wt, ok := r.activePluginPanelWorktree(entry); ok {
		scope.Worktree = &wt
	} else if entry.options.Target == protocol.PluginDesktopNavigationTargetWorktree {
		return scope, false
	}
	if root := r.localRuntime(); root != nil && root.App != nil && root.App.Page == shell.ConversationPage && entry.owner != nil {
		if sid := root.App.FocusedConversation(); sid != "" {
			if sess, ok := entry.owner.session(sid); ok {
				id := sess.ID
				scope.Session = &id
				wt := sess.Worktree
				scope.Worktree = &wt
			}
		}
	}
	return scope, true
}

func (r *Runtime) syncPluginPanelResources(view *ui.Context) {
	root := r.localRuntime()
	if root == nil || root.App == nil || root.App.Panel == nil || root.pluginViews == nil {
		return
	}
	state := root.pluginViews
	workspace := root.selectedRuntime()
	locale := root.packageLocale()

	type panelSource struct {
		owner *Runtime
		scope protocol.PluginScope
	}
	sources := []panelSource{{root, protocol.PluginScopeHost}, {root, protocol.PluginScopeDesktop}}
	if workspace != root {
		sources = append(sources, panelSource{workspace, protocol.PluginScopeHost})
	}

	var entries []pluginPanelEntry
	seen := make(map[panel.Kind]bool)
	for _, source := range sources {
		for _, info := range root.pluginViewCatalog(source.owner) {
			ext := info.Extension
			if ext == nil || ext.Scope != source.scope || ext.Desktop == nil ||
				!info.Summary.Enabled || info.Summary.Compatibility.Kind != "compatible" {
				continue
			}
			desktop := ext.Desktop
			if desktop.Panel == nil || desktop.Entry == nil {
				continue
			}
			if source.scope == protocol.PluginScopeHost {
				owner := root
				if desktop.NavigationOptions.Target == protocol.PluginDesktopNavigationTargetWorktree {
					owner = workspace
				}
				if source.owner != owner {
					continue
				}
			}
			kind := panel.Kind(pluginPanelPrefix + source.owner.controller.Target().String() + "/" + info.Summary.Name)
			if seen[kind] {
				continue
			}
			seen[kind] = true
			entries = append(entries, pluginPanelEntry{
				kind:    kind,
				owner:   source.owner,
				info:    info,
				options: desktop.NavigationOptions,
				label:   pluginNavigation(*desktop.Panel, locale),
			})
		}
	}

	slices.SortFunc(entries, func(a, b pluginPanelEntry) int {
		if order := cmp.Compare(a.options.Order, b.options.Order); order != 0 {
			return order
		}
		return cmp.Compare(string(a.kind), string(b.kind))
	})

	state.panels = make(map[panel.Kind]pluginPanelEntry, len(entries))
	resources := make([]panel.Resource, 0, len(entries))
	for _, entry := range entries {
		entry := entry
		state.panels[entry.kind] = entry
		icon := icons.Plug
		if declared := entry.info.Extension.Desktop.Panel; declared != nil && declared.Icon != nil {
			if loaded := root.pluginNavigationIcon(view, declared.Icon); loaded != nil {
				icon = loaded
			}
		}
		resources = append(resources, panel.Resource{
			Kind:      entry.kind,
			Label:     entry.label,
			Icon:      icon,
			Order:     70,
			OwnsInset: true,
			Available: func(*panel.State) bool {
				live, ok := state.panels[entry.kind]
				if !ok {
					return false
				}
				if root.App.Page != shell.ConversationPage && !root.App.IsModulePanelPage() {
					return false
				}
				_, ready := root.buildPluginPanelScope(live)
				return ready
			},
			Title: func(*panel.State, panel.Tab) string {
				if live, ok := state.panels[entry.kind]; ok {
					return live.label
				}
				return entry.label
			},
			Render: func(c *ui.Context, _ *panel.State, _ panel.Tab) {
				live, ok := state.panels[entry.kind]
				if !ok {
					return
				}
				scope, ready := root.buildPluginPanelScope(live)
				if !ready {
					ui.Box().Style(sty.Size(sty.Fill))
					return
				}
				mounted := root.ensurePluginView(c, live.owner, live.info, scope, "panel", nil)
				ui.Column().Key("plugin-panel-"+string(live.kind)).Style(sty.Size(sty.Fill), sty.MinWidth(0), sty.MinHeight(0)).Children(func() {
					if !root.renderMountedPlugin(c, mounted) {
						ui.Box().Style(sty.Size(sty.Fill))
					}
				})
			},
			Release: func(*panel.State, panel.Tab, panel.TabRelease) {
				root.dropPluginPanelViews(entry.info.Summary.Name)
			},
		})
	}
	root.App.Panel.SetDynamicResources(resources)
}

func (r *Runtime) dropPluginPanelViews(pkgName string) {
	root := r.localRuntime()
	if root == nil || root.pluginViews == nil {
		return
	}
	for key, mounted := range root.pluginViews.mounts {
		if key.role == "panel" && key.name == pkgName {
			root.dropPluginView(mounted, true)
			delete(root.pluginViews.mounts, key)
		}
	}
}

func (r *Runtime) pluginPanelRetained(mounted *pluginMountedView) bool {
	root := r.localRuntime()
	if root == nil || root.App == nil || root.pluginViews == nil || mounted == nil {
		return false
	}
	for _, entry := range root.pluginViews.panels {
		if entry.info.Summary.Name == mounted.scope.Package.Name && entry.owner == mounted.owner {
			return root.App.HasPanelTab(panel.Tab{Kind: entry.kind})
		}
	}
	return false
}

func (r *Runtime) openPluginPanel(pkg protocol.PluginReference) bool {
	root := r.localRuntime()
	if root == nil || root.App == nil || root.App.Panel == nil || root.pluginViews == nil {
		return false
	}
	for _, entry := range root.pluginViews.panels {
		if entry.info.Summary.Name != pkg.Name {
			continue
		}
		if _, ready := root.buildPluginPanelScope(entry); !ready {
			return false
		}
		root.App.RevealPanel()
		root.App.Panel.Open(entry.kind)
		return true
	}
	return false
}
