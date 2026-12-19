package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
	"github.com/sailry/sailry-harness/sdk/desktop/native"
	"github.com/sailry/sailry-harness/sdk/desktop/view"
)

const testProject = "12345678-1234-4234-8234-123456789012"

func fixture(t *testing.T) (*projectState, *canvasTab) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	w := &workspace{ctx: ctx, cancel: cancel, app: &native.App{Panel: &native.PanelState{}}, projects: make(map[scope]*projectState)}
	windows.Store(w.app.Panel, w)
	t.Cleanup(w.close)
	canvas := model.Canvas{ID: "launch", Name: "Launch", Revision: 2, Nodes: []model.Node{
		{ID: "cover", Name: "Cover", Kind: "frame", W: 500, H: 300},
		{ID: "hero", Name: "Hero", Kind: "image", Path: "art/hero.png", Parent: "cover", W: 240, H: 156},
	}, Edges: []model.Edge{{From: "cover", To: "hero", Kind: "reference"}}}
	tab := &canvasTab{canvas: canvas, committed: canvas.Clone(), selected: "cover"}
	p := &projectState{workspace: w, scope: scope{node: protocol.NodeID{5}, project: testProject}, name: "Design", loaded: true, active: tab, tabs: []*canvasTab{tab}, summaries: []model.Summary{{ID: "launch", Name: "Launch", Revision: 2, Count: 2}}}
	tab.owner = p
	w.projects[p.scope] = p
	w.current = p
	return p, tab
}

func TestCreativeWorkspaceUI(t *testing.T) {
	uitest.Parallel(t)
	var a native.Assembly
	Register(&a)
	if len(a.WorkspacePages) != 1 || a.WorkspacePages[0].Page != PageID || a.WorkspacePages[0].BindWindow == nil {
		t.Fatal("page not registered")
	}
	catalog := i18n.New(a.Locales...)
	for _, language := range i18n.Languages {
		if _, err := Locales.ReadFile("locales/" + language + ".yml"); err != nil {
			t.Fatal(err)
		}
	}
	p, tab := fixture(t)
	tt := uitest.New(func(c *ui.Context) {
		i18n.Bind(c, catalog)
		theme.Apply(c, "", theme.Light)
		s := p.slots()
		ui.Row(c).Fill().Children(func() {
			ui.Column(c.Key("main")).Grow(1).MinWidth(0).FillHeight().Children(func() {
				ui.Row(c.Key("header")).FillWidth().Height(44).Children(func() { s.Tabs(c); s.Header(c) })
				p.render(c)
			})
			ui.Column(c.Key("details")).Width(280).FillHeight().Children(func() {
				ui.Row(c.Key("list")).FillWidth().Height(44).Children(func() { s.DetailsHeader(c) })
				s.Details(c)
			})
		})
	}, 1060, 720, 1, "", ui.TesterOptions{})
	tt.SetLocale("en")
	tt.Frame()
	if !tt.HasText("Canvases") || !tt.HasText("Launch") || !tt.HasText("2") {
		t.Fatal("missing sidebar or tab")
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click("Text")
	if p.dialog != nil || tab.inline == nil || tab.inline.node.Parent != "cover" {
		t.Fatal("missing frame-aware inline editor")
	}
	tt.Frame()
	tt.Type("Scene 1")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if tab.inline != nil || len(tab.canvas.Nodes) != 3 || tab.canvas.Nodes[2].Text != "Scene 1" || tab.canvas.Nodes[2].Name != "Scene 1" {
		t.Fatalf("input did not commit: %+v %+v", tab.inline, tab.canvas)
	}
	if len(tab.canvas.Nodes) != 3 || !tab.dirty() || tab.selected != tab.canvas.Nodes[2].ID {
		t.Fatalf("add: %+v", tab.canvas)
	}
	click("Undo")
	if tab.dirty() || len(tab.canvas.Nodes) != 2 {
		t.Fatal("undo did not restore clean tab")
	}
	click("Redo")
	if !tab.dirty() || len(tab.canvas.Nodes) != 3 {
		t.Fatal("redo did not restore added card")
	}
	remote := tab.committed.Clone()
	remote.Revision++
	tab.recovery.remote = &remote
	tt.Frame()
	click("Save a copy")
	if p.dialog == nil || p.dialog.action != "copy" || p.dialog.name != tab.canvas.Name {
		t.Fatal("missing recovery copy form")
	}
	click("Cancel")
	if p.dialog != nil || !tab.dirty() || tab.recovery.remote == nil {
		t.Fatal("cancel discarded conflicted draft")
	}
}

func TestCreativeWorkspaceSelectionAndDraft(t *testing.T) {
	p, tab := fixture(t)
	tab.removeNode("cover")
	if tab.selected != "" || tab.canvas.Nodes[0].Parent != "" || len(tab.canvas.Edges) != 0 || !tab.dirty() {
		t.Fatal("dangling selection, membership or edges")
	}
	tab.undoLast()
	if tab.dirty() || tab.canvas.Nodes[1].Parent != "cover" || len(tab.canvas.Edges) != 1 {
		t.Fatal("undo lost graph")
	}
	if tab.addImports(importPoint{}, []importedFile{{"bad", "../bad.png"}}) || tab.dirty() {
		t.Fatal("unsafe path committed")
	}
	p.editNode(tab, "hero")
	if p.dialog != nil || tab.inline == nil {
		t.Fatal("media name must be inline")
	}
	tab.inline.value = "Draft"
	tab.finishInline(nil, true)
	tab.setParent("hero", "")
	if tab.node("hero").Path != "art/hero.png" {
		t.Fatal("editing changed the project reference")
	}
	copy, selected, dirty := currentSelection(p.app, p.node.String(), testProject)
	if copy == nil || selected != "hero" || !dirty || copy.Nodes[1].Parent != "" {
		t.Fatal("selection not scoped to draft")
	}
	copy.Nodes[1].Name = "changed"
	if tab.canvas.Nodes[1].Name != "Hero" {
		t.Fatal("reference aliases draft")
	}
	if other, _, _ := currentSelection(p.app, protocol.NodeID{4}.String(), testProject); other != nil {
		t.Fatal("foreign node leaked")
	}
	p.deleteCanvas(tab)
	p.closeTab(tab)
	if tab.deleting || p.dialog == nil || p.dialog.action != "discard" || len(p.tabs) != 1 {
		t.Fatal("draft closed or deleted without confirmation")
	}
	p.apply(nil, p.dialog)
	if p.active != nil || len(p.tabs) != 0 {
		t.Fatal("discard did not close tab")
	}
}

// Dispatch to a remote Node with a controlled split between execution and UI
// completion. The test owns only the UI state; the transport owns its request.
func TestCreativeWorkspaceRemoteRevision(t *testing.T) {
	p, tab := fixture(t)
	posts := make(chan func(*ui.Context), 1)
	requests := make(chan model.Request, 1)
	replies := make(chan model.Result, 1)
	transport := func(write bool) func(context.Context, protocol.NodeID, protocol.Request) (protocol.Output, error) {
		return func(ctx context.Context, node protocol.NodeID, r protocol.Request) (protocol.Output, error) {
			call := r.Command.Data.(*protocol.NativeModuleCall)
			var req model.Request
			if node != p.node || r.Target != node || call.ReadOnly == write || json.Unmarshal(call.Input, &req) != nil || req.Project != testProject {
				t.Error("wrong route or mutability")
			}
			requests <- req
			select {
			case result := <-replies:
				if result.Canvas == nil && write && req.Action != "delete" {
					return protocol.Output{}, errors.New("conflict")
				}
				data, err := json.Marshal(result)
				return protocol.Output{Kind: "native_module_result", Data: protocol.NativeModuleResult{Output: data}}, err
			case <-ctx.Done():
				return protocol.Output{}, ctx.Err()
			}
		}
	}
	p.services = view.Services{Node: protocol.NodeID{8}, Post: func(fn func(*ui.Context)) bool { posts <- fn; return true },
		PrepareOn: func(node protocol.NodeID, cmd protocol.Command) (protocol.Request, error) {
			return protocol.Request{Target: node, Command: cmd}, nil
		},
		ExecuteOn: transport(false), SettleOn: transport(true)}
	want := func(action string) model.Request {
		t.Helper()
		select {
		case req := <-requests:
			if req.Action != action {
				t.Fatalf("got %s, want %s", req.Action, action)
			}
			return req
		case <-time.After(2 * time.Second):
			t.Fatalf("missing %s", action)
			return model.Request{}
		}
	}
	finish := func(reply model.Result) {
		t.Helper()
		replies <- reply
		select {
		case post := <-posts:
			post(nil)
		case <-time.After(2 * time.Second):
			t.Fatal("missing completion")
		}
	}
	refresh := func(rev uint64) {
		t.Helper()
		want("list")
		finish(model.Result{Canvases: []model.Summary{{ID: "launch", Name: "Launch", Revision: rev}}})
	}
	p.refresh()
	refresh(3)
	want("read")
	remote := tab.canvas.Clone()
	remote.Revision = 3
	remote.Name = "AI revision"
	finish(model.Result{Canvas: &remote})
	if tab.canvas.Name != remote.Name || tab.dirty() {
		t.Fatal("clean draft did not refresh")
	}
	p.refresh()
	refresh(4)
	want("read")
	tab.canvas.Name = "My draft"
	remote.Revision = 4
	remote.Name = "Conflicting edit"
	finish(model.Result{Canvas: &remote})
	if !tab.dirty() || tab.canvas.Name != "My draft" || tab.canvas.Revision != 3 {
		t.Fatal("in-flight read overwrote draft")
	}
	if tab.recovery.remote == nil {
		t.Fatal("overlap must require confirmation")
	}
	p.save(nil, tab)
	if tab.saving {
		t.Fatal("conflicted draft allowed ordinary save")
	}
	p.confirmReplace(tab)
	want("read")
	finish(model.Result{Canvas: &remote})
	if p.dialog == nil || p.dialog.revision != 4 {
		t.Fatal("no fresh revision confirmation")
	}
	p.apply(nil, p.dialog)
	req := want("save")
	if req.Expected != 4 || req.Canvas != nil || req.Patch == nil || req.Patch.Name == nil || *req.Patch.Name != "My draft" {
		t.Fatal("write not guarded by base revision")
	}
	finish(model.Result{})
	refresh(4)
	if !tab.dirty() || tab.loading || tab.canvas.Revision != 4 {
		t.Fatal("conflict lost draft or changed base")
	}
	tab.canvas = tab.committed.Clone()
	tab.canvas.Name = "Rebased"
	p.save(nil, tab)
	req = want("save")
	tab.canvas.Nodes[0].Name = "Late edit"
	acked, err := req.Patch.Apply(tab.committed)
	if err != nil {
		t.Fatal(err)
	}
	acked.Revision = 5
	finish(model.Result{Canvas: &acked})
	refresh(5)
	if !tab.dirty() || tab.canvas.Revision != 5 || tab.canvas.Nodes[0].Name != "Late edit" {
		t.Fatal("ack overwrote later edits")
	}
	tab.canvas = tab.committed.Clone()
	p.deleteCanvas(tab)
	if tab.deleting {
		t.Fatal("last canvas was deleted")
	}
	p.summaries = append(p.summaries, model.Summary{ID: "other", Name: "Other", Revision: 1})
	p.deleteCanvas(tab)
	req = want("delete")
	if req.Expected != 5 || req.CanvasID != "launch" {
		t.Fatal("delete lacked revision")
	}
	finish(model.Result{})
	want("list")
	finish(model.Result{})
	if len(p.tabs) != 0 || p.active != nil {
		t.Fatal("deleted canvas still open")
	}
	p.createCanvas(nil, model.Canvas{ID: model.NewID(), Name: "Storyboard"})
	req = want("create")
	if req.Expected != 0 || req.CanvasID == "" || req.Canvas.ID != req.CanvasID || req.Canvas.Name != "Storyboard" {
		t.Fatal("create lacked client ID or normalized name")
	}
	req.Canvas.Revision = 1
	finish(model.Result{Canvas: req.Canvas})
	want("list")
	finish(model.Result{Canvases: []model.Summary{{ID: req.CanvasID, Name: req.Canvas.Name, Revision: 1}}})
	if p.active == nil || p.active.dirty() || p.active.canvas.Revision != 1 {
		t.Fatal("create did not commit")
	}
	p.active.beginInline("", false)
	p.active.inline.value = "  New name  "
	p.active.finishInline(nil, false)
	if !p.active.dirty() || p.active.canvas.Name != "New name" {
		t.Fatal("rename did not stage draft")
	}
}

func TestCreativeWorkspaceMediaEdges(t *testing.T) {
	_, tab := fixture(t)
	for kind, ext := range map[string]string{"file": "txt", "image": "png", "video": "mp4", "audio": "mp3", "model": "glb"} {
		if !tab.addImports(importPoint{}, []importedFile{{"asset-" + kind, "media/asset." + ext}}) {
			t.Fatal(kind)
		}
		last := tab.canvas.Nodes[len(tab.canvas.Nodes)-1]
		if last.Kind != kind || last.Name != "asset-"+kind || last.ID != tab.selected {
			t.Fatalf("wrong media card: %+v", last)
		}
	}
	edge := model.Edge{From: tab.selected, To: "hero", Kind: "derived"}
	tab.toggleEdge(edge)
	if len(tab.canvas.Edges) != 2 || tab.canvas.Edges[1] != edge {
		t.Fatal("edge edit lost")
	}
	tab.undoLast()
	if len(tab.canvas.Edges) != 1 || tab.canvas.Edges[0].Kind != "reference" {
		t.Fatal("edge undo failed")
	}
}
