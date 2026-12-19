//go:build mygo1

package desktop

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

func TestCreativePanelRestart(t *testing.T) {
	dir := t.TempDir()
	node := protocol.NodeID{5}
	cv := &viewmodel.Conversation{ID: protocol.NewSessionID().String(), Node: node.String(), Title: "Design"}
	project := &viewmodel.Project{ID: testProject, Host: cv.Node, Name: "Studio", Conversations: []*viewmodel.Conversation{cv}}
	first := model.Canvas{ID: "first", Name: "First board", Revision: 7}
	last := model.Canvas{ID: "last", Name: "Last board", Revision: 3}
	list := model.Result{Canvases: []model.Summary{first.Summary(), last.Summary()}}
	view := func(f *panelFixture) *ui.Tester {
		return uitest.New(f.View, 1536, 810, uitest.Scale, "en", uitest.Quiet)
	}
	answer := func(t *testing.T, f *panelFixture, tt *ui.Tester, action string, result model.Result) {
		t.Helper()
		req := f.next(t, project.ID, action)
		if action == "read" {
			var input model.Request
			if err := json.Unmarshal(req.Input, &input); err != nil || input.CanvasID != result.Canvas.ID {
				t.Fatal("wrong canvas", input.CanvasID, err)
			}
		}
		req.reply <- result
		f.post(t)
		tt.Frame()
		tt.Frame()
	}
	t.Run("save selection", func(t *testing.T) {
		f := newPanelAppWithProfile(t, node, dir, project)
		w := workspaceFor(f.App)
		f.OpenConversation(cv.ID)
		f.Notify()
		f.PanelOpen, f.PanelWidth = true, 440
		f.Notify()
		tt := view(f)
		t.Cleanup(tt.Close)
		tt.Frame()
		tt.Frame()
		f.Panel.Open(panelKind)
		f.Notify()
		tt.Frame()
		f.post(t) // local recovery
		answer(t, f, tt, "list", list)
		answer(t, f, tt, "read", model.Result{Canvas: &first})
		w.current.open(last.Summary())
		answer(t, f, tt, "read", model.Result{Canvas: &last})
		prefs := f.Prefs()
		if prefs.PanelTab.Kind != panelKind || !prefs.PanelOpen || !tt.HasText(last.Name) {
			t.Fatal("missing panel before shutdown", prefs.PanelTab, tt.Texts())
		}
		if err := shell.SavePrefs(dir, prefs); err != nil {
			t.Fatal(err)
		}
	})
	for _, legacy := range []bool{false, true} {
		name := "scoped"
		if legacy {
			name = "legacy"
		}
		t.Run(name, func(t *testing.T) {
			f := newPanelAppWithProfile(t, node, dir)
			w := workspaceFor(f.App)
			prefs := shell.LoadPrefs(dir)
			if legacy {
				prefs.PanelTab = panel.Tab{Kind: panelKind}
				prefs.PanelTabs = []panel.Tab{prefs.PanelTab}
			}
			f.SetPrefs(prefs)
			tt := view(f)
			t.Cleanup(tt.Close)
			tt.Frame()
			tt.Frame()
			if len(f.calls) != 0 || tt.HasText("New canvas") {
				t.Fatal("started without a project", tt.Texts())
			}
			otherHost := *project
			otherHost.Host = (protocol.NodeID{6}).String()
			otherHost.Conversations = nil
			f.Data.Projects = []*viewmodel.Project{&otherHost}
			f.Notify()
			tt.Frame()
			if w.current != nil || len(f.calls) != 0 {
				t.Fatal("restored this project's board on the wrong host")
			}
			f.Data.Projects = append(f.Data.Projects, project)
			f.Notify()
			f.OpenConversation(cv.ID)
			f.Notify()
			tt.Frame()
			tt.Frame()
			if w.current == nil || f.Panel.Active.Kind != panelKind {
				t.Fatal("lost panel while waiting for project", prefs.PanelTab, f.Panel.Tabs, tt.Texts())
			}
			f.post(t)
			tt.Frame()
			if tt.HasText("New canvas") {
				t.Fatal("offered to create before listing")
			}
			if !legacy {
				answer(t, f, tt, "list", model.Result{})
				if w.current.active != nil || len(f.calls) != 0 || tt.HasText("New canvas") {
					t.Fatal("offered creation or selected a board from an empty list", tt.Texts())
				}
				if err := tt.Click("Refresh"); err != nil {
					t.Fatal(err, tt.Texts())
				}
				tt.Frame()
			}
			answer(t, f, tt, "list", list)
			answer(t, f, tt, "read", model.Result{Canvas: &last})
			if !tt.HasText(last.Name) || w.current.active.canvas.ID != last.ID || len(f.calls) != 0 {
				t.Fatal("wrong board after restart", tt.Texts())
			}
		})
	}
}

func TestCreativePanelRestoreOffline(t *testing.T) {
	node := protocol.NodeID{5}
	cv := &viewmodel.Conversation{ID: protocol.NewSessionID().String(), Node: node.String(), Title: "Design"}
	project := &viewmodel.Project{ID: testProject, Host: cv.Node, Name: "Studio", Conversations: []*viewmodel.Conversation{cv}, Offline: true}
	board := model.Canvas{ID: "restored", Name: "Storyboard", Revision: 1}
	f := newPanelApp(t, node, project)
	legacy := panel.Tab{Kind: panelKind}
	f.SetPrefs(shell.Prefs{PanelOpen: true, PanelWidth: 440, PanelOf: cv.ID, PanelTab: legacy, PanelTabs: []panel.Tab{legacy}})
	f.OpenConversation(cv.ID)
	f.Notify()
	tt := uitest.New(f.View, 1536, 810, uitest.Scale, "en", uitest.Quiet)
	t.Cleanup(tt.Close)
	frames := func() { tt.Frame(); tt.Frame() }
	failed := func() {
		t.Helper()
		frames()
		if !tt.HasText("Could not update canvases") || tt.HasText("New canvas") || len(f.calls) != 0 {
			t.Fatal("failed restore offered creation or retried automatically", tt.Texts())
		}
	}
	retry := func() {
		t.Helper()
		if err := tt.Click("Refresh"); err != nil {
			t.Fatal(err, tt.Texts())
		}
		frames()
	}
	failed()
	project.Offline = false
	f.Notify()
	frames()
	f.next(t, testProject, "list").fail <- errors.New("disconnected")
	f.post(t)
	failed()
	retry()
	for attempt := range 2 {
		f.next(t, testProject, "list").reply <- model.Result{Canvases: []model.Summary{board.Summary()}}
		f.post(t)
		frames()
		read := f.next(t, testProject, "read")
		if attempt == 0 {
			read.fail <- errors.New("read failed")
			f.post(t)
			failed()
			retry()
		} else {
			read.reply <- model.Result{Canvas: &board}
			f.post(t)
			frames()
		}
	}
	if !tt.HasText(board.Name) || len(f.calls) != 0 {
		t.Fatal("did not resume the board after reconnect", tt.Texts())
	}
}
