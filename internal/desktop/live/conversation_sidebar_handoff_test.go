package live

import (
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Exercise the real sidebar and the opening preview timer. Each of the three
// recent answers is expensive enough to trigger MyGo's replacement diagnostic.
func TestSidebarOpeningHandoff(t *testing.T) {
	synctestWithRaster(t, func(t *testing.T) {
		source := &slowOpeningTransport{resume: make(chan struct{})}
		project, worktree, provider := protocol.ProjectID{1}, protocol.WorktreeID{1}, protocol.ProviderID{1}
		first, target := protocol.SessionID{1}, protocol.SessionID{2}
		node := protocol.DefaultSnapshot()
		node.Node = protocol.NodeID{1}
		node.Projects = []protocol.Project{{ID: project, Name: "Fixture", Path: "/fixture"}}
		node.Worktrees = []protocol.Worktree{{ID: worktree, Project: &project, Path: "/fixture", Main: true}}
		node.Providers = []protocol.ConversationProvider{{ID: provider, Revision: 1, Enabled: true, Models: []protocol.ConversationModel{{ID: "fixture"}}}}
		config := protocol.DefaultSessionConfig()
		config.Provider, config.Model = provider, "fixture"
		for i, title := range []string{"Other", "Workspace report"} {
			node.Sessions = append(node.Sessions, protocol.Session{ID: protocol.SessionID{byte(i + 1)}, Revision: 1, Activity: protocol.ActivitySummary{Title: title}, Project: &project, Worktree: worktree, Config: config, Roles: protocol.DefaultRoleSnapshot()})
		}
		source.snapshot = node
		page := protocol.DefaultConversationPage()
		page.Session, page.Revision = target, 1
		table := "|Name|Value|\n|---|---|\n" + strings.Repeat("|Hello|test|\n", 6)
		for i := 1; i <= 100; i++ {
			one := cacheTestPage(target, byte(i), fmt.Sprintf("Question %d", i))
			one.Runs[0].Worktree = worktree
			one.Entries[0].TimestampMs = *one.Runs[0].StartedMs
			one.Entries[1].TimestampMs = *one.Runs[0].FinishedMs
			switch i {
			case 98:
				one.Entries[1].Parts[0].Data = "File report\n\n" + strings.ReplaceAll(table, "Hello", "[File](file.go)")
			case 99:
				one.Entries[1].Parts[0].Data = "## Heading\n\n> **Bold** and *italic* [link](https://example.org/)\n\n" + table
			case 100:
				one.Entries[1].Parts[0].Data = "~~~mermaid\nflowchart TD\nA --> B\n~~~\n\n" + table
			default:
				one.Entries[1].Parts = append(one.Entries[1].Parts, transcriptTool(fmt.Sprintf("call%d", i), "read_file"))
			}
			page.Runs = append(page.Runs, one.Runs...)
			page.Entries = append(page.Entries, one.Entries...)
		}
		accepted := protocol.DefaultConversationSnapshot()
		accepted.Node, accepted.Sequence, accepted.Page = node.Node, 1, page
		source.conversations = map[protocol.SessionID]protocol.ConversationSnapshot{target: accepted}
		source.handle = func(req protocol.Request) (link.Response, bool) {
			if req.Command.Kind != "read_conversation" {
				return link.Response{}, false
			}
			q, ok := detail[protocol.CommandReadConversationPayload](req.Command.Data)
			if !ok || !q.OpeningPreview || q.Session != target {
				return link.Response{}, false
			}
			h := protocol.DefaultConversationHistory()
			h.Page = page
			h.Page.Runs = page.Runs[len(page.Runs)-3:]
			h.Page.Entries = page.Entries[len(page.Entries)-6:]
			return link.Response{Output: protocol.Output{Kind: "conversation", Data: h}}, true
		}
		controller := client.New(source)
		if err := controller.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		defer controller.Close()
		r, err := NewWithPreferences(t.Context(), controller, preferences.Open(t.TempDir()+"/prefs.json"))
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		app := r.App
		app.SetWelcome(true)
		app.Sidebar.Selected = first.String()
		app.Effects = false
		prefs := app.Prefs()
		prefs.NavOpen, prefs.PanelOpen, prefs.OverviewHidden = true, false, true
		app.SetPrefs(prefs)
		tt := uitest.Fast(app.View, 1380, 1210, "en")
		defer tt.Close()
		settle := func() {
			for range 5 {
				synctest.Wait()
				tt.Frame()
			}
		}
		settle()
		for _, item := range tt.AccessAll() {
			b := item.Bounds
			if item.Role == ui.RoleButton && strings.Contains(item.Name, "Workspace report") && b.X < shell.RailWidth+shell.NavMax && b.Y >= shell.HeaderHeight {
				runtimeTestClick(tt, b.X+b.W/2, b.Y+b.H/2)
				break
			}
		}
		settle()
		if app.Sidebar.Selected != target.String() {
			t.Fatal("sidebar did not select the report")
		}
		time.Sleep(150 * time.Millisecond)
		settle()
		cv := app.Data.Find(target.String())
		if !r.conversationPresentations[cv].preview || len(cv.Turns) != 3 || !cv.Session.ReadOnly || !tt.HasText("Question 100") {
			t.Fatalf("missing read-only preview with all recent turns: turns=%d readOnly=%t", len(cv.Turns), cv.Session.ReadOnly)
		}
		before := len(tt.Remakes())
		close(source.resume)
		settle()
		cv = app.Data.Find(target.String())
		if r.conversationPresentations[cv].preview || len(cv.Turns) != 100 || cv.Session.ReadOnly {
			t.Fatalf("live conversation did not replace preview: turns=%d readOnly=%t", len(cv.Turns), cv.Session.ReadOnly)
		}
		for _, rec := range tt.Remakes()[before:] {
			if rec.Remade() && strings.Contains(rec.At, "transcript_list.go:") {
				t.Errorf("unchanged preview row remade at %s: %d made, %d retired", rec.At, rec.Made, rec.Retired)
			}
		}
	})
}
