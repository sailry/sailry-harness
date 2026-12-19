// Package desktop contributes the project canvas workspace to the native shell.
package desktop

import (
	"context"
	"embed"
	"encoding/hex"
	"sync"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
	"github.com/sailry/sailry-harness/sdk/desktop/icons"
	"github.com/sailry/sailry-harness/sdk/desktop/native"
	"github.com/sailry/sailry-harness/sdk/desktop/view"
)

const PageID native.Page = "page:creative-space"
const panelKind native.PanelKind = "creative-space"

//go:embed locales/*.yml
var Locales embed.FS

// Resolve panel callbacks in the owning window. Contents are UI-thread confined.
var windows sync.Map // *native.PanelState -> *workspace

func Register(assembly *native.Assembly) {
	assembly.Locales = append(assembly.Locales, Locales)
	assembly.WorkspacePages = append(assembly.WorkspacePages, native.NativePage{
		Page:        PageID,
		Feature:     native.Feature{ID: string(PageID), Icon: icons.Cards, Label: "creative_space", DefaultPinned: true},
		BindWindow:  bindWindow,
		OutputRoute: outputRoute,
	})
	assembly.RegisterPanelResource(native.PanelResource{
		Kind: panelKind, Label: "creative_canvases", Icon: icons.Cards, Order: 35, OwnsInset: true,
		Available: func(s *native.PanelState) bool { return s.HasProject },
		Open: func(s *native.PanelState) {
			if value, ok := windows.Load(s); ok {
				value.(*workspace).openPanel()
			}
		},
		Title: func(s *native.PanelState, tab native.PanelTab) string {
			if value, ok := windows.Load(s); ok {
				_, name := value.(*workspace).panelProject(tab)
				return name
			}
			return ""
		},
		Render: func(c *ui.Context, s *native.PanelState, tab native.PanelTab) {
			if value, ok := windows.Load(s); ok && tab == s.Active {
				w := value.(*workspace)
				// Tab switches can happen between window sync and the body render.
				if w.current != nil && tab.ID != "" && w.current.scope.panelTab().ID != tab.ID {
					return
				}
				w.renderPanel(c)
			}
		},
	})
	registerReferences(assembly)
	registerCanvasPane(assembly)
	registerArtifacts(assembly)
}

func outputRoute(app *native.App, node protocol.NodeID, project string) *protocol.ProjectOutputRoute {
	w := workspaceFor(app)
	if w == nil {
		return nil
	}
	p := w.projects[scope{node: node, project: project}]
	if p == nil || !referenceableTab(p.active) || p.active.recovery.blocked() {
		return nil
	}
	c := p.active.committed
	return &protocol.ProjectOutputRoute{Module: model.ModuleID, Project: project, ID: c.ID, Revision: c.Revision}
}

func bindWindow(binding native.WindowContext) native.WindowBinding {
	s, ok := view.WindowServices(binding.Context)
	if !ok || s.Post == nil || binding.App == nil || binding.App.Panel == nil {
		return native.WindowBinding{}
	}
	ctx, cancel := context.WithCancel(binding.Context)
	w := &workspace{ctx: ctx, cancel: cancel, app: binding.App, services: s, profileDir: s.ProfileDir, projects: make(map[scope]*projectState)}
	w.visible = func() bool {
		return (binding.Visible != nil && binding.Visible()) || (!w.app.DemoOn() && w.app.WorkspacePaneVisible(canvasPane, canvasPaneID))
	}
	windows.Store(w.app.Panel, w)
	return native.WindowBinding{Render: w.render, Slots: w.slots, Sync: w.sync, Close: w.close}
}

type scope struct {
	node    protocol.NodeID
	project string
}

func projectScope(host, project string, local protocol.NodeID) scope {
	if project == "" {
		return scope{}
	}
	if host != "" {
		bytes, err := hex.DecodeString(host)
		if err != nil || len(bytes) != len(local) {
			return scope{}
		}
		copy(local[:], bytes)
	}
	return scope{node: local, project: project}
}

// currentSelection is a draft snapshot for the workspace, not model input.
func currentSelection(app *native.App, node, project string) (*model.Canvas, string, bool) {
	if app == nil {
		return nil, "", false
	}
	value, ok := windows.Load(app.Panel)
	if !ok {
		return nil, "", false
	}
	w := value.(*workspace)
	p := w.projects[projectScope(node, project, w.services.Node)]
	if p == nil || p.active == nil || p.active.canvas.Revision == 0 || p.active.deleting {
		return nil, "", false
	}
	copy := p.active.canvas.Clone()
	return &copy, p.active.selected, p.active.dirty()
}
