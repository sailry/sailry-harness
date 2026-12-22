package shell

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestComposerInputKeepsTranscript(t *testing.T) {
	a, tt := conversationLayoutFixture(t, 1540)
	cv := a.Data.Find(a.Sidebar.Selected)
	file := "report.go"
	a.Hooks.Overview = func(*ui.Context, *viewmodel.Conversation) *composer.Overview {
		return &composer.Overview{Session: true, Changes: []composer.OverviewChange{{Path: file, Added: 3}}}
	}
	feed := &splitFeedActions{generation: 1}
	a.Hooks.Conversation = func(c *ui.Context, cv *viewmodel.Conversation, comp *composer.State) (*composer.Context, ConversationActions) {
		if feed.actions == nil {
			feed.actions = &actions{a: a, c: c, cv: cv, comp: comp}
		}
		feed.projections++
		a.TrackSession(cv.Node, cv.ID, cv)
		return &composer.Context{}, feed
	}
	const answer = "Earlier answer\n\n```go\nvar ready = true\n```\n\n|Key|Value|\n|---|---|\n|History|Kept|"
	cv.Turns = []conversation.Turn{{ID: "old", User: "First question", Reply: conversation.Reply{Status: conversation.Completed, Blocks: []conversation.Block{{Text: answer}}}}}
	a.Notify()
	settle(tt)
	if !a.openOverview(cv.ID) {
		t.Fatal("could not open the session overview")
	}
	a.Notify()
	settle(tt)
	if !tt.HasText(file) {
		t.Fatalf("missing right sidebar file: %v", tt.Texts())
	}
	_, field := conversationLayoutRects(t, tt)
	tt.ClickAt(field.Center())
	settle(tt)
	if !tt.HasText("Earlier answer") || !tt.HasText("History") {
		t.Fatalf("missing history %q", tt.Texts())
	}
	checkTyping := func() {
		t.Helper()
		list, field := conversationLayoutRects(t, tt)
		img := tt.Image()
		before, projections := len(tt.Remakes()), feed.projections
		if !a.PanelOpen || list.X+list.W > 1540-a.PanelWidth {
			t.Fatalf("missing right panel beside %v", list)
		}
		for _, key := range []string{"n", "ni", "你", "a", "b"} {
			if key[0] == 'n' {
				tt.Compose(key, len(key))
			} else {
				tt.Type(key)
			}
			frame := tt.Image()
			for y := int(list.Y) + 1; y < int(field.Y)-28; y++ {
				lo, hi := img.PixOffset(int(list.X)+2, y), img.PixOffset(int(list.X+list.W)-18, y)
				if !bytes.Equal(img.Pix[lo:hi], frame.Pix[lo:hi]) {
					t.Fatalf("input %q changed transcript pixels at y=%d, log=%v field=%v remakes=%v", key, y, list, field, tt.Remakes()[before:])
				}
			}
		}
		for _, r := range tt.Remakes()[before:] {
			if r.Remade() && (strings.Contains(r.At, "/panel/") || strings.Contains(r.At, "/sidebar/") || strings.Contains(r.At, "/conversation/")) {
				t.Fatalf("input remade an unrelated view: %v", r)
			}
		}
		if feed.projections != projections {
			t.Fatalf("typing projected the transcript %d times", feed.projections-projections)
		}
	}
	checkTyping()
	if a.Composer(cv.ID).Draft != "你ab" {
		t.Fatalf("input did not reach composer: %q", a.Composer(cv.ID).Draft)
	}
	cv.Status = viewmodel.Running
	cv.Turns = append(cv.Turns, conversation.Turn{ID: "running", User: "Second question", Reply: conversation.Reply{Status: conversation.Running, Phase: conversation.Generating, Blocks: []conversation.Block{{Text: "Generating"}}}})
	feed.generation++
	a.NotifySession(cv.ID)
	settle(tt)
	checkTyping()
	before := len(tt.Remakes())
	for range 4 {
		cv.Turns = slices.Clone(cv.Turns)
		cv.Turns[1].Reply.Blocks = []conversation.Block{{Text: cv.Turns[1].Reply.Blocks[0].Text + " more"}}
		feed.generation++
		a.NotifySession(cv.ID)
		tt.Type("x")
		for _, r := range tt.Remakes()[before:] {
			if r.Remade() && (strings.Contains(r.At, "transcript_list.go:") || strings.Contains(r.At, "/composer/overview.go:")) {
				t.Fatalf("typing while streaming replaced a transcript row: %v", r)
			}
		}
	}
	settle(tt)
	file = "renamed.go"
	a.NotifySession(cv.ID)
	tt.Frame()
	if !tt.HasText(file) || tt.HasText("report.go") {
		t.Fatalf("real sidebar change was lost: %q", tt.Texts())
	}
	if !tt.HasText("Generating more more more more") || !tt.HasText("History") {
		t.Fatalf("lost visible content %q", tt.Texts())
	}
}

func TestFirstToolKeepsComposerControls(t *testing.T) {
	a, tt := conversationLayoutFixture(t, 1540)
	cv := a.Data.Find(a.Sidebar.Selected)
	feed := &splitFeedActions{generation: 1}
	version, clicked := 1, 0
	a.Hooks.Conversation = func(c *ui.Context, cv *viewmodel.Conversation, comp *composer.State) (*composer.Context, ConversationActions) {
		if feed.actions == nil {
			feed.actions = &actions{a: a, c: c, cv: cv, comp: comp}
		}
		a.TrackSession(cv.Node, cv.ID, cv)
		n := version
		return &composer.Context{Activity: composer.Activity{Connected: true, ResourceBadge: &composer.StatusBadge{ID: "files", Label: composer.Text{Label: "Changes"}, Activate: func() { clicked = n }}, Progress: []conversation.Step{{Text: "Read"}}}}, feed
	}
	cv.Status = viewmodel.Running
	cv.Turns = []conversation.Turn{{ID: "current", User: "Inspect", Reply: conversation.Reply{Status: conversation.Running, Phase: conversation.Thinking}}}
	a.Notify()
	settle(tt)
	btn, ok := tt.AccessByRole(ui.RoleButton, "Changes")
	if !ok {
		t.Fatalf("missing changes badge: %q", tt.Texts())
	}
	at := btn.Bounds.Center()
	tt.Press(at, 0)
	before := len(tt.Remakes())
	r := &cv.Turns[0].Reply
	r.Phase = conversation.ExecutingTool
	r.Blocks = []conversation.Block{{Kind: conversation.ToolsBlock, Calls: []conversation.Call{{ID: "read", Label: "Reading", Running: true}}}}
	version++
	feed.generation++
	a.NotifySession(cv.ID)
	tt.Frame()
	tt.Release(at)
	settle(tt)
	if clicked != version || !tt.HasText("Reading") {
		t.Fatalf("lost press or tool: clicked=%d, text=%q", clicked, tt.Texts())
	}
	for _, rec := range tt.Remakes()[before:] {
		if rec.Remade() && strings.Contains(rec.At, "/composer/") && rec.Made > 0 {
			t.Fatalf("tool replaced composer controls: %+v", rec)
		}
	}
}
