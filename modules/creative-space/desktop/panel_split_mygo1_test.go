//go:build mygo1

package desktop

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

func splitPanel(t *testing.T, sameProject bool) (*panelFixture, *viewmodel.Project, *viewmodel.Project) {
	t.Helper()
	node := protocol.NodeID{5}
	left := &viewmodel.Conversation{ID: protocol.NewSessionID().String(), Node: node.String(), Title: "Left chat"}
	right := &viewmodel.Conversation{ID: protocol.NewSessionID().String(), Node: node.String(), Title: "Right chat"}
	a := &viewmodel.Project{ID: testProject, Name: "Alpha", Host: left.Node, Conversations: []*viewmodel.Conversation{left}}
	b := &viewmodel.Project{ID: "12345678-1234-4234-8234-123456789013", Name: "Beta", Host: right.Node, Conversations: []*viewmodel.Conversation{right}}
	projects := []*viewmodel.Project{a, b}
	if sameProject {
		a.Conversations = append(a.Conversations, right)
		projects, b = projects[:1], a
	}
	f := newPanelApp(t, node, projects...)
	app := f.App
	app.SetPrefs(shell.Prefs{Panes: []*panes.Node{{Children: []*panes.Node{
		{Target: panes.Target{Kind: panes.Session, ID: left.ID}},
		{Target: panes.Target{Kind: panes.Session, ID: right.ID}},
	}, Sizes: []float32{0.5, 0.5}}}})
	app.OpenConversation(left.ID)
	app.Notify()
	app.PanelWidth = 460
	app.Notify()
	return f, a, b
}

func TestCreativePanelSplitReuse(t *testing.T) {
	f, project, _ := splitPanel(t, true)
	app := f.App
	tt := uitest.New(app.View, 1820, 840, uitest.Scale, "en", uitest.Quiet)
	t.Cleanup(tt.Close)
	tt.Frame()
	app.RevealPanel()
	tt.Frame()
	app.Panel.Open(panelKind)
	app.Notify()
	first := app.Panel.Active
	right := project.Conversations[1].ID
	tt.Advance(time.Second)
	tt.Frame()
	tt.Frame()
	field := rightComposer(t, tt.AccessAll())
	tt.ClickAt(ui.Point{X: field.X + field.W/2, Y: field.Y + field.H/2})
	tt.Frame()
	tt.Frame()
	app.Panel.Open(panelKind)
	app.Notify()
	if first.ID == "" || app.Panel.Active != first || len(app.Panel.Tabs) != 1 || app.FocusedConversation() != right {
		t.Fatal("same-project conversations should share a single tab", first, app.Panel.Tabs)
	}
	if key, _ := workspaceFor(app).panelProject(first); key.project != project.ID {
		t.Fatal("same-project tab lost its project", key)
	}
}

func rightComposer(t *testing.T, entries []ui.AccessInfo) ui.Rect {
	t.Helper()
	var fields []ui.Rect
	for _, entry := range entries {
		if entry.Role == ui.RoleTextField && entry.Name == i18n.In("en", "composer") && entry.Bounds.W > 0 {
			fields = append(fields, entry.Bounds)
		}
	}
	if len(fields) != 2 {
		t.Fatal("expected two conversation panes", fields)
	}
	if fields[0].X > fields[1].X {
		return fields[0]
	}
	return fields[1]
}

func TestCreativePanelLegacyOwner(t *testing.T) {
	f, a, b := splitPanel(t, false)
	app := f.App
	tt := uitest.New(app.View, 1820, 840, uitest.Scale, "en", uitest.Quiet)
	t.Cleanup(tt.Close)
	tt.Frame()
	legacy := panel.Tab{Kind: panelKind}
	app.ShowConversationTab(a.Conversations[0].ID, legacy)
	app.Notify()
	tt.Advance(time.Second)
	tt.Frame()
	tt.Frame()
	field := rightComposer(t, tt.AccessAll())
	tt.ClickAt(ui.Point{X: field.X + field.W/2, Y: field.Y + field.H/2})
	tt.Frame()
	tt.Frame()
	w := workspaceFor(app)
	if key, _ := w.panelProject(legacy); key.project != a.ID || app.FocusedConversation() != b.Conversations[0].ID {
		t.Fatal("legacy project followed split focus", key)
	}
	app.Panel.Open(panelKind)
	app.Notify()
	if key, _ := w.panelProject(legacy); key.project != a.ID || len(app.Panel.Tabs) != 2 {
		t.Fatal("legacy project was replaced when opening a second tab", key, app.Panel.Tabs)
	}
}

func TestCreativePanelSplitProjects(t *testing.T) {
	f, a, b := splitPanel(t, false)
	app := f.App
	left, right := a.Conversations[0], b.Conversations[0]
	w := workspaceFor(app)
	tt := uitest.New(app.View, 1820, 840, uitest.Scale, "en", uitest.Quiet)
	t.Cleanup(tt.Close)
	frames := func() { tt.Frame(); tt.Frame() }
	click := func(name string) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatal(err, tt.Texts())
		}
		frames()
	}
	reply := func(call panelCall, result model.Result) {
		t.Helper()
		call.reply <- result
		f.post(t)
		frames()
	}
	list := func(pr *viewmodel.Project, board model.Canvas) {
		t.Helper()
		reply(f.next(t, pr.ID, "list"), model.Result{Canvases: []model.Summary{board.Summary()}})
	}
	load := func(pr *viewmodel.Project, board model.Canvas) {
		t.Helper()
		list(pr, board)
		reply(f.next(t, pr.ID, "read"), model.Result{Canvas: &board})
		if !tt.HasText(board.Name) || w.current == nil || w.current.project != pr.ID || w.current.active == nil {
			t.Fatal("wrong board", tt.Texts())
		}
	}
	frames()
	app.Notify()
	frames()
	click("Details")
	tt.Advance(time.Second)
	frames()
	click("Canvases")
	first := model.Canvas{ID: "alpha-board", Name: "Design", Revision: 1}
	second := model.Canvas{ID: "beta-board", Name: "Sketch", Revision: 7}
	load(a, first)
	alpha, editor := app.Panel.Active, w.current.active
	field := rightComposer(t, tt.AccessAll())
	tt.ClickAt(ui.Point{X: field.X + field.W/2, Y: field.Y + field.H/2})
	frames()
	if app.FocusedConversation() != right.ID || app.PanelTarget().ID != left.ID || w.current != editor.owner || !tt.HasText(first.Name) || len(f.calls) != 0 {
		t.Fatal("changing split focus replaced the open board", app.FocusedConversation(), app.PanelTarget(), tt.Texts())
	}
	click("Text")
	tt.Type("Left note")
	frames()
	tt.ClickAt(ui.Point{X: field.X + field.W/2, Y: field.Y + field.H/2})
	frames()
	if app.FocusedConversation() != right.ID || editor.inline != nil || !tt.HasText("Left note") || !editor.dirty() {
		t.Fatal("editing the shared panel stole conversation focus or lost text", tt.Texts())
	}
	f.post(t) // Debounced save; switch tabs before the acknowledgement arrives.
	pending := f.next(t, a.ID, "save")
	var save model.Request
	if err := json.Unmarshal(pending.Input, &save); err != nil || save.CanvasID != first.ID || save.Patch == nil {
		t.Fatal("wrong save", save, err)
	}
	saved, err := save.Patch.Apply(first)
	if err != nil || len(saved.Nodes) != 1 || saved.Nodes[0].Text != "Left note" {
		t.Fatal("wrong patch", saved, err)
	}
	saved.Revision++
	click("Details")
	click("Canvases")
	beta := app.Panel.Active
	if beta == alpha || len(app.Panel.Tabs) != 2 || app.PanelTabOwner(alpha) != left.ID || app.PanelTabOwner(beta) != right.ID {
		t.Fatal("canvas tabs were not scoped to their owners", app.Panel.Tabs)
	}
	load(b, second)
	reply(pending, model.Result{Canvas: &saved})
	list(a, saved)
	if !tt.HasText(second.Name) || tt.HasText("Left note") || editor.dirty() || w.current.project != b.ID {
		t.Fatal("save acknowledgement retargeted the editor", tt.Texts())
	}
	app.Panel.Open(panelKind)
	app.Notify()
	frames()
	if len(app.Panel.Tabs) != 2 || app.Panel.Active != beta || len(f.calls) != 0 {
		t.Fatal("reopening a project duplicated the tab or reloaded the editor")
	}
	app.Panel.ShowChild("child", "Other")
	app.Notify()
	frames()
	other := app.Panel.Active
	click(a.Name)
	list(a, saved)
	if app.FocusedConversation() != right.ID || w.current.active != editor || !tt.HasText("Left note") {
		t.Fatal("reselecting Alpha changed conversation or draft", tt.Texts())
	}
	for pr, board := range map[*viewmodel.Project]model.Canvas{a: saved, b: second} {
		id, err := protocol.ParseProjectID(pr.ID)
		route := app.ProjectOutputRoute(w.services.Node, id)
		if err != nil || route == nil || route.Project != pr.ID || route.ID != board.ID || route.Revision != board.Revision {
			t.Fatal("wrong project output route", pr.ID, route, err)
		}
	}
	click(b.Name)
	list(b, second)
	app.Panel.Close(alpha)
	app.Notify()
	frames()
	if !slices.Equal(app.Panel.Tabs, []panel.Tab{beta, other}) || app.Panel.Active != beta || !tt.HasText(second.Name) || app.PanelTabOwner(beta) != right.ID {
		t.Fatal("closing Alpha disturbed unrelated tabs", app.Panel.Tabs, tt.Texts())
	}
	app.Panel.Close(beta)
	app.Notify()
	frames()
	if app.Panel.Active != other || w.current != nil || len(f.calls) != 0 {
		t.Fatal("closing the active canvas disturbed the non-canvas tab", app.Panel.Tabs)
	}
}
