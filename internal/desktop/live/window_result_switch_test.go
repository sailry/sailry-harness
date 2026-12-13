package live

import (
	"encoding/json"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestMountedSwitchFirstPaintIncludesResults(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		id := protocol.SessionID{1}
		session := protocol.DefaultSession()
		session.ID, session.Revision = id, 1
		node := protocol.DefaultSnapshot()
		node.Node, node.Sessions = protocol.NodeID{2}, []protocol.Session{session}
		snapshot := protocol.DefaultConversationSnapshot()
		snapshot.Node, snapshot.Sequence = node.Node, 10
		page := cacheTestPage(id, 1, "Previous turn")
		last := cacheTestPage(id, 2, "Latest turn")
		call := new("call")
		summary := &protocol.ToolDetailSummary{HasDetails: true, Revision: "r"}
		last.Entries[1].Parts = []protocol.ConversationPart{{Kind: "tool_call", Data: protocol.ConversationPartToolCallPayload{
			ID: call, Name: "illustrate", Summary: summary, Presentation: protocol.ToolPresentationHidden,
		}}}
		last.Entries = append(last.Entries, protocol.ConversationEntry{
			ID: "result", Turn: last.Runs[0].Turn, Sequence: 5, Author: "tool",
			Parts: []protocol.ConversationPart{{Kind: "tool_result", Data: protocol.ConversationPartToolResultPayload{
				ID: call, Name: "illustrate", Summary: summary,
			}}},
		})
		page.Runs = append(page.Runs, last.Runs...)
		page.Entries = append(page.Entries, last.Entries...)
		snapshot.Page = page
		source := &liveWorkspaceBenchmarkTransport{
			conversationTestTransport: conversationTestTransport{snapshot: node},
			conversations:             map[protocol.SessionID]protocol.ConversationSnapshot{id: snapshot},
		}
		payload, err := json.Marshal(protocol.ToolDetail{Arguments: json.RawMessage("{}"), Result: new(json.RawMessage("{}"))})
		if err != nil {
			t.Fatal(err)
		}
		source.handle = func(request protocol.Request) (link.Response, bool) {
			if request.Command.Kind != "read_tool_detail" {
				return link.Response{}, false
			}
			in := request.Command.Data.(protocol.CommandReadToolDetailPayload)
			return link.Response{Output: protocol.Output{Kind: "tool_detail", Data: protocol.ToolDetailPage{
				Reference:  protocol.ToolDetailReference{Session: in.Session, Turn: in.Turn, Entry: in.Entry, Index: in.Index, Call: in.Call, Revision: in.ExpectedRevision},
				TotalBytes: uint64(len(payload)), Text: string(payload),
			}}}, true
		}
		controller := client.New(source)
		if err := controller.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		defer controller.Close()
		r, err := NewWithPreferences(t.Context(), controller, preferences.Open(t.TempDir()+"/preferences.json"))
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()

		// Inspect each paint, including intermediate frames settled by the tester.
		var previous, results int
		present := func(view.ConversationToolCall) *view.ActionCard {
			return &view.ActionCard{Body: func(c *ui.Context) {
				ui.Box(c).Size(240, 360).Draw(func(*ui.Painter, ui.Rect) { results++ })
			}}
		}
		spec := view.ConversationSpec{
			Session: id, Tools: &view.ConversationToolObserver{Names: []string{"illustrate"}, Present: present},
			ReplyFooter: func(c *ui.Context, turn string, _ bool) {
				if turn == page.Runs[0].Turn.String() {
					ui.Box(c).Size(10, 10).Draw(func(*ui.Painter, ui.Rect) { previous++ })
				}
			},
		}
		m := (&windowViewHost{runtime: r}).mountConversation(spec)
		defer m.Close()
		show, observe := false, true
		tt := uitest.Fast(func(c *ui.Context) {
			theme.Apply(c, "", theme.Light)
			r.drain(c)
			ui.Column(c).Fill().Children(func() {
				if show {
					m.Render(c)
				} else {
					ui.Text(c, "Other conversation")
				}
			})
			r.App.Messages.FinishFrame()
			r.finishFrame()
			r.finishConversationFrame()
			if observe {
				r.finishNativeWindowResources()
			}
		}, 920, 600, "en")
		open := func() {
			show = true
			for range 8 {
				tt.Frame()
				synctest.Wait()
			}
		}
		for range 2 {
			previous, results = 0, 0
			open()
			if previous != 0 || results == 0 || !tt.HasText("Latest turn") {
				t.Fatalf("painted previous turn %d times, result %d times, texts %v", previous, results, tt.Texts())
			}
			show = false
			tt.Frame()
			synctest.Wait()
		}
		// A stalled observer must not block the transcript indefinitely.
		observe = false
		open()
		if tt.HasText("Latest turn") {
			t.Fatal("transcript visible before its results")
		}
		tt.Advance(time.Second)
		tt.Frame()
		if !tt.HasText("Latest turn") {
			t.Fatal("missing detail blocked the transcript")
		}
	})
}
