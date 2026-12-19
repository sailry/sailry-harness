//go:build mygo1

package desktop

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

func clickPlacedFile(t *testing.T, app *shell.App, cv *viewmodel.Conversation, canvas model.Canvas) {
	t.Helper()
	catalog := i18n.New(shell.Assemble(Register).Locales...)
	s := shell.OutputContext{Project: testProject, Session: cv.ID, OwnerNode: cv.Node}
	s.Report = func(_ *ui.Context, err error) { t.Fatal(err) }
	s.Execute = func(cmd protocol.Command, done func(*ui.Context, protocol.Output, error)) {
		call := cmd.Data.(*protocol.NativeModuleCall)
		var result model.Result
		switch call.Action {
		case "get_destination":
			result.Destination = &model.Destination{CanvasID: canvas.ID, FrameID: "cover"}
			result.DestinationName = "Launch / Cover"
			result.DestinationRevision = canvas.Revision
			result.Receipt = &model.OutputReceipt{ID: "receipt", Status: "placed", CanvasID: canvas.ID, FrameID: "cover", Paths: []string{"art/spec.pdf"}}
		case "list":
			result.Canvases = []model.Summary{canvas.Summary()}
		default:
			t.Fatalf("locating must not write or request a full canvas for a name: %s", call.Action)
		}
		b, _ := json.Marshal(result)
		done(nil, protocol.Output{Kind: protocol.NativeModuleResultKind, Data: &protocol.NativeModuleResult{Output: b}}, nil)
	}
	s.App = app
	render := func(c *ui.Context) {
		renderOutputReceipt(c, shell.ArtifactContext{OutputContext: s, Node: cv.Node, Paths: []string{"art/spec.pdf"}})
	}
	tt := uitest.New(func(c *ui.Context) {
		i18n.Bind(c, catalog)
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(st.Size(st.Fill)).Children(func() { ui.Box().Key("spacer").Style(st.Height(450)); render(c) })
	}, 700, 560, 1, "en", ui.TesterOptions{})
	t.Cleanup(tt.Close)
	tt.Frame()
	tt.Frame()
	for _, label := range []string{"art/spec.pdf"} {
		button, ok := tt.AccessByRole(ui.RoleButton, label)
		if !ok || button.Disabled {
			t.Fatal(label, tt.Texts())
		}
		b := button.Bounds
		tt.ClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
		tt.Frame()
		tt.Frame()
	}
}

// Exercise the registered window binding, not a separately constructed editor.
// The transport only accepts reads: opening a page must never run a model.
func TestCreativePaneAndProfileRecovery(t *testing.T) {
	for _, width := range []int{1600, 610} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			profile := filepath.Join(t.TempDir(), "desktop")
			node := protocol.NodeID{5}
			cv := &viewmodel.Conversation{ID: protocol.NewSessionID().String(), Node: node.String(), Title: "Design"}
			project := &viewmodel.Project{ID: testProject, Name: "Studio", Host: cv.Node, Conversations: []*viewmodel.Conversation{cv}}
			canvas := model.Canvas{ID: "board", Name: "Launch", Revision: 1, Nodes: []model.Node{
				{ID: "notes", Kind: "text", Name: "Direction", Text: "Pan left", W: 210, H: 150},
				{ID: "other", Kind: "file", Name: "Original", Path: "art/spec.pdf", X: 400, W: 180, H: 100},
				{ID: "cover", Kind: "frame", Name: "Cover", X: 1900, Y: 200, W: 400, H: 400},
				{ID: "result", Kind: "file", Name: "Result", Path: "art/spec.pdf", Parent: "cover", X: 2000, Y: 300, W: 180, H: 100},
			}}
			var assembly shell.Assembly
			assembly.EnableProjects = true
			Register(&assembly)
			for attempt := 0; attempt < 2; attempt++ {
				app := shell.NewLiveWithAssembly(&viewmodel.Data{Projects: []*viewmodel.Project{project}, Workspace: &viewmodel.Workspace{}}, assembly)
				posts := make(chan func(*ui.Context), 16)
				app.BindWindow(viewapi.WithServices(t.Context(), viewapi.Services{Node: node, ProfileDir: profile,
					Post:    func(fn func(*ui.Context)) bool { posts <- fn; return true },
					Prepare: func(cmd protocol.Command) protocol.Request { return protocol.Request{Command: cmd} },
					Execute: func(_ context.Context, r protocol.Request) (protocol.Output, error) {
						call, ok := r.Command.Data.(*protocol.NativeModuleCall)
						if !ok || !call.ReadOnly || call.ProjectID.String() != testProject {
							t.Error("unexpected request", r.Command.Kind)
							return protocol.Output{}, fmt.Errorf("unexpected command")
						}
						var out model.Result
						switch call.Action {
						case "list":
							out.Canvases = []model.Summary{canvas.Summary()}
						case "read":
							out.Canvas = &canvas
						default:
							t.Error(call.Action)
						}
						data, err := json.Marshal(out)
						return protocol.Output{Kind: protocol.NativeModuleResultKind, Data: &protocol.NativeModuleResult{Output: data}}, err
					},
				}))
				t.Cleanup(app.CloseWindowBindings)
				app.NavOpen = false
				app.OpenConversation(cv.ID)
				app.Notify()
				app.Navigate(PageID)
				app.SyncNativePages()
				w := workspaceFor(app)
				if w == nil || w.current == nil || w.profileDir != profile {
					t.Fatal("missing project or private profile")
				}
				p := w.current
				drain := func(done func() bool) {
					t.Helper()
					timeout := time.After(3 * time.Second)
					for !done() {
						select {
						case fn := <-posts:
							fn(nil)
						case <-timeout:
							t.Fatal("missing window callback")
						}
					}
				}
				drain(func() bool { return p.loaded })
				if attempt == 0 {
					p.open(p.summaries[0])
				}
				drain(func() bool { return p.active != nil && !p.active.loading })
				tab := p.active
				if attempt == 1 {
					if !tab.dirty() || tab.canvas.Nodes[0].Text != "Pan right" || tab.committed.Nodes[0].Text != "Pan left" || tab.recovery.blocked() {
						t.Fatal("lost the local edit or its base after restarting the window")
					}
					app.CloseWindowBindings()
					break
				}
				tt := uitest.New(app.View, width, 820, 1, "en", ui.TesterOptions{})
				t.Cleanup(tt.Close)
				tt.Frame()
				tt.Frame()
				if err := tt.Click("Open beside chat"); err != nil {
					t.Fatal(err, tt.Texts())
				}
				tt.Frame()
				tt.Frame()
				if !app.WorkspacePaneVisible(canvasPane, canvasPaneID) || !tt.HasText("Arrange items") || w.current != p || p.active != tab {
					t.Fatal("docked editor not mounted", tt.Texts())
				}
				app.OpenConversation(cv.ID)
				app.Notify()
				tt.Frame()
				clickPlacedFile(t, app, cv, canvas)
				tt.Frame()
				drain(func() bool { return !p.listing })
				tt.Frame()
				tt.Frame()
				if w.locate != nil || tab.selected != "result" || tab.editor.x != 2090 || tab.editor.y != 350 || tab.dirty() {
					t.Fatalf("receipt did not center the exact file in its frame: %v %s (%f,%f)", w.locate, tab.selected, tab.editor.x, tab.editor.y)
				}
				before := tab.canvas.Clone()
				tab.canvas.Nodes[0].Text = "Pan right"
				tab.checkpoint(before)
				app.OpenConversation(cv.ID)
				app.Notify()
				tt.Frame()
				tt.Frame()
				if want := width > 1000; app.WorkspacePaneVisible(canvasPane, canvasPaneID) != want || tt.HasText("Arrange items") != want {
					t.Fatal("unexpected layout after focusing chat", tt.Texts())
				}
				app.CloseWindowBindings()
			}
		})
	}
}
