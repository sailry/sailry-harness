package desktop

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
	"github.com/sailry/sailry-harness/sdk/desktop/i18n"
	"github.com/sailry/sailry-harness/sdk/desktop/icons"
	"github.com/sailry/sailry-harness/sdk/desktop/native"
)

// Each window docks its existing editor; the split and full page never own
// separate copies of a draft. The project stays pinned while the split lives.
const canvasPane = "creative-space"
const canvasPaneID = "creative-editor"

func workspaceFor(a *native.App) *workspace {
	value, _ := windows.Load(a.Panel)
	w, _ := value.(*workspace)
	return w
}

func (w *workspace) dock(c *ui.Context, p *projectState) {
	w.chosen = p.scope
	if !w.app.OpenBesideConversation(c, canvasPane, canvasPaneID) {
		w.app.Navigate(PageID)
	}
}

func registerCanvasPane(a *native.Assembly) {
	a.RegisterWorkspacePane(shell.WorkspacePane{
		Kind: canvasPane, Icon: icons.Cards,
		Exists: func(a *native.App, id string) bool { return id == canvasPaneID && workspaceFor(a) != nil },
		Title: func(a *native.App, c *ui.Context, _ string) string {
			if w := workspaceFor(a); w != nil && w.current != nil && w.current.active != nil {
				return w.current.active.canvas.Name
			}
			return i18n.T(c, "creative_space")
		},
		Render: func(a *native.App, c *ui.Context, _ string) {
			w := workspaceFor(a)
			if w == nil {
				return
			}
			ui.Column(c.Key("docked-canvas")).Fill().MinHeight(0).MinWidth(0).Children(func() {
				s := w.slots()
				ui.Row(c.Key("tabs")).FillWidth().MinWidth(0).AlignItems(ui.Center).Children(func() {
					if s.Tabs != nil {
						ui.Box(c.Key("list")).Grow(1).MinWidth(0).Clip().Children(func() { s.Tabs(c) })
					}
					if s.Header != nil {
						s.Header(c)
					}
				})
				ui.Box(c.Key("surface")).FillWidth().Grow(1).MinHeight(0).Children(func() { w.render(c) })
			})
		},
		Project: func(a *native.App, _ string) *native.Project {
			if w := workspaceFor(a); w != nil && w.current != nil && a.Data != nil {
				for _, pr := range a.Data.Projects {
					if projectScope(pr.Host, pr.ID, w.services.Node) == w.current.scope {
						return a.Projects.Of(pr.ID)
					}
				}
			}
			return nil
		},
		Close: func(a *native.App, _ string) {
			if w := workspaceFor(a); w != nil {
				w.chosen = scope{}
				w.locate = nil
				w.previews.close()
			}
		},
	})
}

func (t *canvasTab) arrange() {
	if t.deleting || t.loading || t.importing || t.recovery.blocked() || t.editor.drag != nil || !t.finishInline(nil, false) {
		return
	}
	ids := t.editor.selectedIDs(&t.canvas, t.selected)
	if t.selected != "" && len(ids) == 0 {
		return
	}
	before := t.canvas.Clone()
	model.ArrangeSelection(&t.canvas, ids)
	if t.canvas.Validate() != nil {
		t.canvas = before
		return
	}
	t.checkpoint(before)
	if len(ids) == 0 {
		t.editor.fit()
	}
}
