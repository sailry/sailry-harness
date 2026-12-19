//go:build mygo1

package desktop

import (
	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/sdk/desktop/i18n"
	"github.com/sailry/sailry-harness/sdk/desktop/icons"
	"github.com/sailry/sailry-harness/sdk/desktop/native"
)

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
			ui.Column().Key("docked-canvas").Style(st.Size(st.Fill), st.MinHeight(0), st.MinWidth(0)).Children(func() {
				ui.DynamicOn(func() [2]bool { w.watch(); s := w.slots(); return [2]bool{s.Tabs != nil, s.Header != nil} }, func(_ [2]bool) {
					s := w.slots()
					ui.Row().Key("tabs").Style(st.Width(st.Fill), st.MinWidth(0), st.Align(st.Center)).Children(func() {
						if s.Tabs != nil {
							ui.Box().Key("list").Style(st.Grow(1), st.MinWidth(0), st.Overflow(st.Clip)).Children(func() { s.Tabs(c) })
						}
						if s.Header != nil {
							s.Header(c)
						}
					})
				})
				ui.Box().Key("surface").Style(st.Width(st.Fill), st.Grow(1), st.MinHeight(0)).Children(func() { w.render(c) })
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
