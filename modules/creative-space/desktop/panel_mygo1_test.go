//go:build mygo1

package desktop

import (
	"context"
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

func TestCreativePanelFirstClick(t *testing.T) { testCreativePanel(t, "escape") }

func TestCreativePanelComposerFocus(t *testing.T) {
	for _, entry := range []string{"toolbar", "edge"} {
		t.Run(entry, func(t *testing.T) { testCreativePanel(t, entry) })
	}
}

type panelCall struct {
	*protocol.NativeModuleCall
	reply chan model.Result
	fail  chan error
}

type panelFixture struct {
	*shell.App
	posts chan func(*ui.Context)
	calls chan panelCall
}

func newPanelApp(t *testing.T, node protocol.NodeID, projects ...*viewmodel.Project) *panelFixture {
	return newPanelAppWithProfile(t, node, "", projects...)
}

func newPanelAppWithProfile(t *testing.T, node protocol.NodeID, dir string, projects ...*viewmodel.Project) *panelFixture {
	var assembly shell.Assembly
	assembly.EnableProjects = true
	Register(&assembly)
	app := shell.NewLiveWithAssembly(&viewmodel.Data{Projects: projects, Workspace: &viewmodel.Workspace{}}, assembly)
	posts := make(chan func(*ui.Context), 16)
	calls := make(chan panelCall, 16)
	app.BindWindow(viewapi.WithServices(t.Context(), viewapi.Services{Node: node, ProfileDir: dir, Post: func(fn func(*ui.Context)) bool { posts <- fn; return true }, Prepare: func(cmd protocol.Command) protocol.Request { return protocol.Request{Command: cmd} }, Execute: func(ctx context.Context, r protocol.Request) (protocol.Output, error) {
		call := panelCall{r.Command.Data.(*protocol.NativeModuleCall), make(chan model.Result, 1), make(chan error, 1)}
		calls <- call
		select {
		case out := <-call.reply:
			data, err := json.Marshal(out)
			return protocol.Output{Kind: protocol.NativeModuleResultKind, Data: &protocol.NativeModuleResult{Output: data}}, err
		case err := <-call.fail:
			return protocol.Output{}, err
		case <-ctx.Done():
			return protocol.Output{}, ctx.Err()
		}
	}}))
	t.Cleanup(app.CloseWindowBindings)
	app.Hooks.Conversation = func(*ui.Context, *viewmodel.Conversation, *composer.State) (*composer.Context, shell.ConversationActions) {
		return &composer.Context{}, struct{ shell.ConversationActions }{}
	}
	return &panelFixture{app, posts, calls}
}

func (f *panelFixture) next(t *testing.T, project, action string) panelCall {
	t.Helper()
	select {
	case req := <-f.calls:
		if req.ProjectID.String() != project || req.Action != action {
			t.Fatalf("got %s for %s, want %s for %s", req.Action, req.ProjectID, action, project)
		}
		return req
	case <-time.After(2 * time.Second):
		t.Fatal("missing", action, project)
		return panelCall{}
	}
}

func (f *panelFixture) post(t *testing.T) {
	t.Helper()
	select {
	case fn := <-f.posts:
		fn(nil)
	case <-time.After(3 * time.Second):
		t.Fatal("missing panel callback")
	}
}

func testCreativePanel(t *testing.T, entry string) {
	node := protocol.NodeID{5}
	cv := &viewmodel.Conversation{ID: protocol.NewSessionID().String(), Node: node.String(), Title: "Design"}
	project := &viewmodel.Project{ID: testProject, Name: "Studio", Host: cv.Node, Conversations: []*viewmodel.Conversation{cv}}
	f := newPanelApp(t, node, project)
	app, calls := f.App, f.calls
	app.OpenConversation(cv.ID)
	app.Notify()
	app.PanelOpen = true
	app.Notify()
	app.PanelWidth = 440
	app.Notify()
	app.Mode = theme.Dark
	app.Notify()
	dir := os.Getenv("SAILRY_UI_SHOTS")
	scale := uitest.Scale
	if dir != "" {
		scale = 1
	}
	tt := uitest.New(app.View, 1536, 810, scale, "zh-CN", uitest.Quiet)
	t.Cleanup(tt.Close)
	tt.Frame()
	tt.Frame()
	shot := func(name string) {
		if dir == "" {
			return
		}
		f, err := os.Create(filepath.Join(dir, "canvas-"+name+".png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Frame()
		tt.Frame()
	}
	var pending panelCall
	next := func(action string) panelCall {
		t.Helper()
		pending = f.next(t, testProject, action)
		return pending
	}
	reply := func(r model.Result) {
		t.Helper()
		pending.reply <- r
		f.post(t)
		tt.Frame()
		tt.Frame()
	}
	w := workspaceFor(app)
	if w.current != nil || len(calls) != 0 {
		t.Fatal("opening a conversation touched a canvas")
	}
	click("画布")
	next("list")
	reply(model.Result{})
	if w.current.project != testProject || len(calls) != 0 || w.current.active != nil {
		t.Fatal("opening the panel created a board without explicit intent")
	}
	click("新建画布")
	create := next("create")
	var req model.Request
	if err := json.Unmarshal(create.Input, &req); err != nil || req.Canvas == nil || len(req.Canvas.Nodes) != 0 || req.Canvas.Name != "画布 1" {
		t.Fatalf("not a blank canvas: %+v %v", req, err)
	}
	req.Canvas.Revision = 1
	app.Panel.Open(panelKind)
	app.Notify()
	reply(model.Result{Canvas: req.Canvas})
	next("list")
	reply(model.Result{Canvases: []model.Summary{req.Canvas.Summary()}})
	if w.current.active == nil || w.current.active.canvas.ID != req.Canvas.ID || w.current.dialog != nil || len(w.current.tabs) != 1 {
		t.Fatal("not editing a single blank canvas")
	}
	projectID, err := protocol.ParseProjectID(testProject)
	if err != nil {
		t.Fatal(err)
	}
	route := app.ProjectOutputRoute(node, projectID)
	if route == nil || route.ID != req.Canvas.ID || route.Revision != 1 || app.OutputDestinations(shell.OutputContext{}) != nil {
		t.Fatalf("unexpected project routing: %+v", route)
	}
	for _, mode := range []theme.Mode{theme.Dark, theme.Light} {
		app.Mode = mode
		app.Notify()
		tt.Frame()
		tt.Frame()
		if mode == theme.Dark {
			shot("dark")
		} else {
			shot("light")
		}
		if !tt.HasText("画布 1") || w.current.active.editor.height < 500 {
			t.Fatal("editor not visible", tt.Texts())
		}
	}
	app.PanelWidth = 280
	app.Notify()
	tt.Frame()
	tt.Frame()
	shot("compact")
	if !tt.HasText("双击空白处输入文字，或拖入图片和文件") {
		t.Fatal("missing empty editor guidance")
	}
	tab := w.current.active
	if entry == "edge" {
		// Leave less room than the first glyph at the edge of the viewport.
		var stage ui.Rect
		for _, info := range tt.AccessAll() {
			if info.Name == tab.canvas.Name && info.Bounds.H > 500 {
				stage = info.Bounds
			}
		}
		if stage.W == 0 {
			t.Fatal("missing canvas stage")
		}
		for i := range 2 {
			tt.PressButton(ui.Point{X: stage.X + stage.W - 6, Y: stage.Y + stage.H - 6}, 0, i+1)
			tt.ReleaseButton(ui.Point{X: stage.X + stage.W - 6, Y: stage.Y + stage.H - 6}, 0)
			tt.Frame()
		}
	} else {
		click("文本")
	}
	if w.current.dialog != nil || tab.inline == nil || tab.inline.node.Kind != "text" {
		t.Fatal("expected a focused annotation, not a modal")
	}
	tt.Type("封面设计")
	tt.Frame()
	shot("typing-" + entry)
	if entry != "escape" {
		draft := tab.inline.node
		before, ok := tt.AccessByRole(ui.RoleTextField, "文本")
		if !ok || before.Value != "封面设计" {
			t.Fatal("missing draft text before blur")
		}
		field, ok := tt.AccessByRole(ui.RoleTextField, i18n.In("zh-CN", "composer"))
		if !ok || field.Disabled || field.Bounds.W <= 0 {
			t.Fatal("missing composer", field, tt.Texts())
		}
		b := field.Bounds
		tt.ClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
		tt.Frame()
		tt.Type("聊天草稿")
		tt.Frame()
		shot("blur-" + entry)
		if chat, ok := tt.AccessByRole(ui.RoleTextField, field.Name); !ok || chat.Value != "聊天草稿" {
			t.Fatal("composer did not receive its own text", chat.Value)
		}
		if w.current == nil || w.current.active != tab || tab.inline != nil || len(tab.canvas.Nodes) != 1 || tab.canvas.Nodes[0].Text != "封面设计" || !tab.dirty() || !tt.HasText("封面设计") {
			t.Fatal("missing annotation after focus transfer", tt.Texts())
		}
		n := tab.canvas.Nodes[0]
		if n.ID != draft.ID || n.X != draft.X || n.Y != draft.Y || len(tab.undo) != 1 {
			t.Fatal("blur moved or duplicated the annotation", n)
		}
		r := tab.editor.rect(n)
		if r.X < 0 || r.Y < 0 || r.X+r.W > float32(tab.editor.width) || r.Y+r.H > float32(tab.editor.height) {
			t.Errorf("committed card clipped: %+v in %vx%v", r, tab.editor.width, tab.editor.height)
		}
		f.post(t)
		var save model.Request
		if err := json.Unmarshal(next("save").Input, &save); err != nil || save.Patch == nil || save.Expected != req.Canvas.Revision || save.CanvasID != tab.canvas.ID {
			t.Fatal("invalid save", save, err)
		}
		saved, err := save.Patch.Apply(*req.Canvas)
		if err != nil || !sameContents(saved, tab.canvas) {
			t.Fatal("save did not contain the annotation", saved, err)
		}
		saved.Revision++
		reply(model.Result{Canvas: &saved})
		next("list")
		reply(model.Result{Canvases: []model.Summary{saved.Summary()}})
		if tab.dirty() || !tt.HasText("封面设计") {
			t.Fatal("annotation lost after save")
		}
		w.current.closeTab(tab)
		app.Panel.Open(panelKind)
		app.Notify()
		next("list")
		reply(model.Result{Canvases: []model.Summary{saved.Summary()}})
		next("read")
		reply(model.Result{Canvas: &saved})
		if reopened := w.current.active; reopened == nil || reopened == tab || !sameContents(reopened.canvas, saved) || !tt.HasText("封面设计") {
			t.Fatal("annotation lost on reopen")
		}
		return
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if tab.inline != nil || tab.dirty() {
		t.Fatal("escape committed an annotation")
	}
	app.PanelWidth = 440
	app.Notify()
	app.PanelOpen = false
	app.Notify()
	tt.Frame()
	app.PanelOpen = true
	app.Notify()
	app.Panel.Open(panelKind)
	app.Notify()
	tt.Frame()
	next("list")
	reply(model.Result{Canvases: []model.Summary{req.Canvas.Summary()}})
	if w.current.active == nil || w.current.active.canvas.ID != req.Canvas.ID || len(calls) != 0 {
		t.Fatal("reopen did not reuse existing canvas")
	}
	p := w.current
	p.drop(p.active)
	app.Panel.Open(panelKind)
	app.Notify()
	next("list")
	reply(model.Result{Canvases: []model.Summary{req.Canvas.Summary()}})
	next("read")
	reply(model.Result{Canvas: req.Canvas})
	if p.active == nil || p.active.canvas.ID != req.Canvas.ID {
		t.Fatal("existing canvas not opened")
	}
	p.drop(p.active)
	app.Panel.Open(panelKind)
	app.Notify()
	next("list")
	app.PanelOpen = false
	app.Notify()
	tt.Frame()
	reply(model.Result{})
	app.PanelOpen = true
	app.Notify()
	tt.Frame()
	next("list")
	reply(model.Result{})
	if len(p.tabs) != 0 || len(calls) != 0 {
		t.Fatal("passively restoring a panel created a canvas")
	}
}
