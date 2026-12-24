package conversation

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestTranscriptNotificationReplay(t *testing.T) {
	for _, docked := range []bool{false, true} {
		owner := "chat"
		if docked {
			owner = "panel"
		}
		t.Run(owner, func(t *testing.T) {
			sender := &protocol.ConversationExternalSender{Name: "April", Channel: "Work chat"}
			for _, row := range []Turn{
				{ID: "external", User: "Hello", InputOnly: true, ExternalSender: sender, Reply: Reply{Notice: true}},
				{ID: "joined", User: "Hello", InputOnly: true, ExternalSender: sender,
					Segments: []Segment{
						{Inputs: []Input{{ID: "joined", User: "Hello", ExternalSender: sender}}},
						{Inputs: []Input{{ID: "next", User: "Follow up"}}},
					},
					Reply: Reply{Notice: true, Blocks: []Block{{Text: "Message"}}}},
				{ID: "compact", Compaction: &Compaction{State: Compacted, Summary: "Notes"}},
				{ID: "pending", User: "Sending", InputOnly: true, Delivery: Sending, Arriving: true},
				{ID: "marker", Marker: &Marker{Label: "Scheduled", Detail: "Report"}, Reply: Reply{Blocks: []Block{{Text: "Result"}}}},
				{ID: "child", Reply: Reply{Blocks: []Block{
					{Kind: ChildrenBlock, Children: []Child{{ID: "child", Turn: "first", Title: "Inspect", Model: "Review", Status: ChildCompleted}}},
					{Text: "Child result"},
				}}},
				{ID: "mixed", Reply: Reply{Blocks: []Block{
					{Text: "~~~card\n{}\n~~~\n\n| A | B |\n|---|---|\n| 1 | 2 |\n\n~~~mermaid\ngraph TD\n A --> B\n~~~"},
					{Kind: FilesBlock, Files: []File{{ID: "file", Path: "report.txt"}}},
				}}},
				{ID: "large-tool", Marker: &Marker{Label: "Report"}, Reply: Reply{Blocks: []Block{
					{Kind: ToolsBlock, Calls: []Call{{ID: "query", Output: &Output{Table: &Table{Rows: make([][]string, maxProjectedDetails+1)}}}}},
					{Text: "| Item | Value |\n|---|---|\n" + strings.Repeat("| Retained | Result |\n", 20)},
				}}},
				{ID: "plugin", Reply: Reply{Blocks: []Block{{Text: "Before\n\n~~~plugin\n{ }\n~~~\n\nAfter"}}}},
			} {
				t.Run(row.ID, func(t *testing.T) {
					s := New()
					render := func(value string) func(*ui.Context, string, string) bool {
						return func(*ui.Context, string, string) bool { ui.Text(value); return true }
					}
					session := Session{MarkdownBlocks: map[string]func(*ui.Context, string, string) bool{"plugin": render("Plugin result")}}
					turns := []Turn{row}
					chat := &movingFeed{}
					chat.generation, chat.revision = 1, 1
					panel := &dockedResourceActions{revision: 1, scope: "left"}
					panel.generation, panel.catalog = 1, 1
					if row.ID == "child" {
						s.setWork("chat", "work-child", true)
					}
					tt := uitest.Fast(func(c *ui.Context) {
						theme.Apply(c, "", theme.Light)
						if docked {
							DockedSlot(c, s, owner, "chat", turns, &session, panel, nil)
						} else {
							View(c, s, "chat", turns, &session, chat)
						}
					}, 1000, 1600, "en")
					defer tt.Close()
					defer uitest.CheckSignals(t, tt)
					tt.Frame()
					tt.Frame()
					update := func() {
						next := session
						if docked {
							panel.generation++
							s.UpdateSlot(owner, "chat", turns, &next, panel)
						} else {
							chat.generation++
							s.UpdateSession("chat", turns, &next, chat)
						}
					}
					for range 4 {
						for _, publish := range []func(){update, func() { s.NotifySession("chat") }} {
							before := len(tt.Remakes())
							publish()
							tt.Frame()
							for _, rec := range tt.Remakes()[before:] {
								if rec.Remade() && strings.Contains(rec.At, "/conversation/") {
									t.Fatalf("unchanged %s rebuilt %+v", row.ID, rec)
								}
							}
						}
					}
					// A background reply can advance while scrolling back through
					// older pages. Each row must retain its content and callbacks
					// as the list index moves, including the subsequent correction.
					turns = append(turns, Turn{ID: "stream", Reply: Reply{Status: Running, Phase: Generating, Blocks: []Block{{Text: "Streaming"}}}})
					checkRowRefresh(t, tt, false, update)
					for i := range 4 {
						older := fmt.Sprintf("Earlier %d", i)
						turns = append([]Turn{{ID: older, User: older}}, turns...)
						line := fmt.Sprintf("Streaming %d", i)
						turns[len(turns)-1].Reply.Blocks[0].Text = line
						checkRowRefresh(t, tt, false, update)
						if !tt.HasText(line) || !tt.HasText(older) {
							t.Fatalf("missing page or tail after %d: %q", i, tt.Texts())
						}
					}
					moved := &turns[len(turns)-2]
					switch row.ID {
					case "large-tool":
						calls := &moved.Reply.Blocks[0].Calls
						*calls = append(*calls, Call{ID: "finish", Label: "Finish report"})
						checkRowRefresh(t, tt, false, update)
						(*calls)[1].Terminal = true
						checkRowRefresh(t, tt, true, update)
						if !tt.HasText("Finish report") {
							t.Fatal("terminal action stayed hidden in folded work")
						}
					case "plugin":
						if !tt.HasText("Plugin result") {
							t.Fatal("plugin was not mounted")
						}
						session.MarkdownBlocks["plugin"] = render("Updated plugin")
						checkRowRefresh(t, tt, false, update)
						if !tt.HasText("Updated plugin") || tt.HasText("Plugin result") {
							t.Fatal("stale renderer")
						}
					case "joined":
						moved.Segments[1].Inputs[0].User = "Corrected follow up"
						checkRowRefresh(t, tt, true, update)
						if !tt.HasText("Corrected follow up") {
							t.Fatal("stale notice input")
						}
						moved.Reply.Blocks[0].Text = "Revised message"
						checkRowRefresh(t, tt, true, update)
						if !tt.HasText("Revised message") {
							t.Fatal("stale notice reply")
						}
					case "compact":
						moved.Compaction.State = CompactionFailed
						checkRowRefresh(t, tt, true, update)
					case "external":
						moved.ExternalSender = &protocol.ConversationExternalSender{Name: "May"}
						checkRowRefresh(t, tt, true, update)
						if !tt.HasText("May") {
							t.Fatal("stale sender")
						}
					}
				})
			}
		})
	}
}
