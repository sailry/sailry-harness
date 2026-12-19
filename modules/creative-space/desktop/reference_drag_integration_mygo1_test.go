//go:build mygo1

package desktop

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/live"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

func TestCreativeReferenceDragIntegration(t *testing.T) {
	uitest.Parallel(t)
	assembly := shell.Assemble(Register)
	app := shell.NewLiveWithAssembly(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, assembly)
	catalog := i18n.New(assembly.Locales...)
	p, tab := fixture(t)
	windows.Delete(p.app.Panel)
	p.app = app
	windows.Store(app.Panel, p.workspace)
	tab.canvas.Nodes[1].Name = "Private rename"
	tab.canvas.Nodes = append(tab.canvas.Nodes, model.Node{ID: "draft", Name: "Private note", Kind: "text", Text: "Private text"})
	tab.selected = "draft"
	tab.editor.canvasID, tab.editor.primary = tab.canvas.ID, tab.selected
	tab.editor.selected = map[string]bool{"cover": true, "hero": true, "draft": true}
	state := composer.New("")
	state.Draft = "Use"
	target := ui.NewSignal(protocol.ProjectID{9}.String())
	tt := uitest.New(func(c *ui.Context) {
		i18n.Bind(c, catalog)
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(st.Size(st.Fill)).Children(func() {
			p.toolbar(c, tab)
			ui.Column().Key("composer").Style(st.Width(st.Fill)).Children(func() {
				ui.DynamicOn(target.Get, func(project string) {
					ctx := &composer.Context{EntityDrop: live.ProjectEntityDrop(app, p.node, project)}
					composer.View(c, state, ctx, struct{ composer.Actions }{})
				})
			})
		})
	}, 1180, 500, 1, "en", ui.TesterOptions{})
	t.Cleanup(tt.Close)
	tt.Frame()
	tt.Frame()
	drag := func() {
		t.Helper()
		handle, ok := tt.AccessByRole(ui.RoleButton, "Drag canvas to composer")
		if !ok {
			t.Fatal("missing drag handle")
		}
		field, ok := tt.AccessByRole(ui.RoleTextField, i18n.In("en", "composer"))
		if !ok {
			t.Fatal("missing composer input")
		}
		start, end := handle.Bounds, field.Bounds
		sx, sy := start.X+start.W/2, start.Y+start.H/2
		x, y := end.X+end.W/2, end.Y+end.H/2
		tt.PressButton(ui.Point{X: sx, Y: sy}, 0, 1)
		for step := 1; step <= 12; step++ {
			f := float32(step) / 12
			tt.MoveTo(ui.Point{X: sx + f*(x-sx), Y: sy + f*(y-sy)})
			tt.Frame()
		}
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
		tt.ReleaseButton(ui.Point{X: x, Y: y}, 0)
		tt.Frame()
		tt.Frame()
	}
	tt.Frame()
	drag()
	if len(state.References) != 0 || state.Draft != "Use" {
		t.Fatal("selection escaped the source project")
	}
	target.Set(p.project)
	tt.Frame()
	drag()
	if len(state.References) != 2 || state.Draft != "Use @Launch / Cover @Launch / Cover / Hero " {
		t.Fatalf("missing committed chips: %q %+v", state.Draft, state.References)
	}
	for i, want := range []string{"launch/cover", "launch/hero"} {
		row := state.References[i]
		var data protocol.ConversationReferenceTargetEntityPayload
		if row.Kind != composer.Entity || json.Unmarshal([]byte(row.Insert), &data) != nil || data.ID != want || data.Project != p.project || strings.Contains(row.Insert, "Private") {
			t.Fatalf("unexpected chip: %+v", row)
		}
	}
	tab.editor.selected = map[string]bool{"draft": true}
	p.publish()
	tt.Frame()
	draft := state.Draft
	drag()
	if state.Draft != draft || len(state.References) != 2 {
		t.Fatal("unsaved-only selection produced a drop")
	}
	tab.selected = ""
	p.publish()
	tt.Frame()
	drag()
	if len(state.References) != 3 || state.References[2].ID != "creative_canvas:launch" || state.Draft != draft+"@Launch " {
		t.Fatalf("no selection should reference the committed canvas: %q %+v", state.Draft, state.References)
	}
}
