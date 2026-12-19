//go:build mygo1

package desktop

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

type artifactActions struct {
	shell.ConversationActions
	shell.ArtifactContext
}

func (a *artifactActions) ProjectArtifacts() shell.ArtifactContext {
	a.App.Observe()
	return a.ArtifactContext
}

func TestCreativeArtifactFromChatAssetsPanel(t *testing.T) {
	uitest.Parallel(t)
	_, tab := fixture(t)
	assembly := shell.Assembly{EnableProjects: true}
	Register(&assembly)
	catalog := i18n.New(assembly.Locales...)
	cv := &viewmodel.Conversation{ID: protocol.NewSessionID().String(), Node: protocol.NodeID{4}.String(), Title: "Design", Turns: []conversation.Turn{{ID: "turn", User: "Generate cover", Reply: conversation.Reply{Status: conversation.Completed}}}}
	app := shell.NewLiveWithAssembly(&viewmodel.Data{Unassigned: []*viewmodel.Conversation{cv}, Workspace: &viewmodel.Workspace{}}, assembly)
	app.Sidebar.Selected, app.NavOpen = cv.ID, false
	act := &artifactActions{ArtifactContext: shell.ArtifactContext{Node: cv.Node, OutputContext: shell.OutputContext{App: app, Session: cv.ID, Project: testProject}, Paths: []string{"generated/poster.png", "docs/spec.pdf", "../outside.mp4", "/tmp/bad.obj", "https://example.org/clip.mov"}}}
	app.Hooks.Conversation = func(*ui.Context, *viewmodel.Conversation, *composer.State) (*composer.Context, shell.ConversationActions) {
		return &composer.Context{Readonly: true}, act
	}
	app.Hooks.Overview = func(*ui.Context, *viewmodel.Conversation) *composer.Overview {
		return &composer.Overview{Session: true, Output: []composer.OverviewAsset{{ID: "art", Name: "poster.png"}, {ID: "doc", Name: "spec.pdf"}}}
	}
	var requests []string
	var saved []model.Node
	act.Report = func(_ *ui.Context, err error) { t.Fatal(err) }
	act.Execute = func(cmd protocol.Command, done func(*ui.Context, protocol.Output, error)) {
		call := cmd.Data.(*protocol.NativeModuleCall)
		var req model.Request
		if err := json.Unmarshal(call.Input, &req); err != nil || req.Project != testProject || call.ProjectID.String() != testProject || req.Session != cv.ID || req.Action != call.Action || call.ReadOnly != req.ReadOnly() {
			t.Fatal(err, req)
		}
		requests = append(requests, req.Action)
		var out model.Result
		switch req.Action {
		case "list":
			out.Canvases = []model.Summary{tab.canvas.Summary()}
		case "read":
			if req.CanvasID != tab.canvas.ID {
				t.Fatal(req)
			}
			out.Canvas = &tab.canvas
		case "save":
			if req.Expected != tab.canvas.Revision || req.CanvasID != tab.canvas.ID || req.Canvas == nil || req.Canvas.Validate() != nil || len(req.Canvas.Nodes) != len(tab.canvas.Nodes)+1 || !slices.Equal(req.Canvas.Edges, tab.canvas.Edges) {
				t.Fatal(req)
			}
			added := req.Canvas.Nodes[len(tab.canvas.Nodes)]
			want := added
			want.X, want.Y, want.W, want.H = 0, 0, 0, 0
			before := tab.canvas.Clone()
			model.Place(&before, &want)
			if added != want || !slices.Equal(before.Nodes, req.Canvas.Nodes[:len(before.Nodes)]) {
				t.Fatal("incorrect placement", req.Canvas.Nodes)
			}
			saved = append(saved, added)
			tab.canvas = req.Canvas.Clone()
			tab.canvas.Revision++
			out.Canvas = &tab.canvas
		default:
			t.Fatal("manual add must not require or update a destination", req)
		}
		data, err := json.Marshal(out)
		if err != nil {
			t.Fatal(err)
		}
		done(nil, protocol.Output{Kind: protocol.NativeModuleResultKind, Data: &protocol.NativeModuleResult{Output: data}}, nil)
	}
	tt := uitest.New(app.View, 1380, 820, 1, "en", ui.TesterOptions{})
	t.Cleanup(tt.Close)
	settle := func() {
		for range 3 {
			tt.Frame()
			tt.Advance(200 * time.Millisecond)
		}
	}
	click := func(label string) {
		t.Helper()
		// Click the actual control, not another occurrence of its text (such as
		// the gallery filename or a tooltip left under the pointer).
		button, ok := tt.AccessByRole(ui.RoleButton, label)
		if !ok || button.Disabled || button.Bounds.W <= 0 || button.Bounds.H <= 0 {
			t.Fatalf("missing actionable button %q after %v: %v", label, requests, tt.Texts())
		}
		b := button.Bounds
		tt.ClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
		settle()
	}
	settle()
	trigger := catalog.In("en", "creative_artifact_add")
	if tt.HasText(trigger) {
		t.Fatal("action outside the gallery")
	}
	click(catalog.In("en", "chat_assets_title"))
	click(trigger)
	if len(requests) != 0 || tt.HasText("../outside.mp4") || tt.HasText("/tmp/bad.obj") || tt.HasText("https://example.org/clip.mov") {
		t.Fatal(requests, tt.Texts())
	}
	click("generated/poster.png")
	click("Launch")
	if len(saved) != 0 || tt.HasText("Hero") {
		t.Fatal("browsing must not write or offer non-frames")
	}
	click("Cover")
	click(trigger)
	click("docs/spec.pdf")
	click("Launch")
	click(catalog.In("en", "creative_destination_canvas"))
	if !slices.Equal(requests, []string{"list", "read", "save", "list", "read", "save"}) || len(saved) != 2 || saved[0].Kind != "image" || saved[0].Path != "generated/poster.png" || saved[0].Parent != "cover" || saved[1].Kind != "file" || saved[1].Path != "docs/spec.pdf" || saved[1].Parent != "" {
		t.Fatal(requests, saved)
	}
	click(trigger)
	click("docs/spec.pdf")
	click("Launch")
	act.Node = protocol.NodeID{9}.String()
	app.Notify()
	settle()
	if tt.HasText("Cover") {
		t.Fatal("stale target on different node", tt.Texts())
	}
	click(trigger)
	click("docs/spec.pdf")
	click("Launch")
	act.Project = protocol.ProjectID{8}.String()
	app.Notify()
	settle()
	if tt.HasText("Cover") {
		t.Fatal("stale target in different project", tt.Texts())
	}
	// A late response from the previous owner must not populate a new picker,
	// even after navigating back to that owner.
	var pending func(*ui.Context, protocol.Output, error)
	act.Execute = func(_ protocol.Command, done func(*ui.Context, protocol.Output, error)) { pending = done }
	app.Notify()
	settle()
	click(trigger)
	click("docs/spec.pdf")
	if pending == nil {
		t.Fatal("no asynchronous list request")
	}
	act.Project = testProject
	app.Notify()
	settle()
	act.Project = protocol.ProjectID{8}.String()
	app.Notify()
	settle()
	pending(nil, protocol.Output{}, nil) // A stale response must not even be decoded.
	click(trigger)
	if !tt.HasText("generated/poster.png") || tt.HasText("Launch") {
		t.Fatal("picker retained old owner state", tt.Texts())
	}
	act.Paths = nil
	app.Notify()
	settle()
	if tt.HasText(trigger) {
		t.Fatal("no project files")
	}
}
