package shell

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

type streamingWindowFeed struct {
	*splitFeedActions
	page uint64
}

func (f *streamingWindowFeed) TranscriptPageRevision() uint64 { return f.page }

// Exercise the real session watch with the Code long-task feature available.
// A new feed projection can carry both a reply delta and changed picker data.
func TestShellReplayStreamingPickersAndPanels(t *testing.T) {
	cv := &viewmodel.Conversation{ID: "chat", Title: "Review", Status: viewmodel.Running}
	cv.Session.Connection = conversation.Connected
	for i := range 1000 {
		id := fmt.Sprintf("question-%d", i)
		cv.Turns = append(cv.Turns, conversation.Turn{
			ID: id, User: id, Reply: conversation.Reply{Blocks: []conversation.Block{{Text: "A **finished** answer."}}},
		})
	}
	table := "| Review | Result |\n|---|---|\n" + strings.Repeat("| Chart | Pass |\n", 15)
	cv.Turns = append(cv.Turns,
		conversation.Turn{ID: "table", User: "Check report", Reply: conversation.Reply{Blocks: []conversation.Block{{Text: table}}}},
		conversation.Turn{ID: "tail", User: "Keep going", Reply: conversation.Reply{
			Status: conversation.Running, Phase: conversation.Generating, Blocks: []conversation.Block{{Text: "Answer"}},
		}},
	)
	data := &viewmodel.Data{Unassigned: []*viewmodel.Conversation{cv}, Workspace: &viewmodel.Workspace{}}
	for i := range 32 {
		id := fmt.Sprintf("Model-%02d", i)
		data.Models = append(data.Models, composer.Model{ID: id, Name: id, Provider: "Studio", Reasoning: true})
	}
	a := NewLiveWithAssembly(data, TestHarnessAssembly())
	a.LongTasks = true
	a.focusPane(session(cv.ID))
	feed := &streamingWindowFeed{splitFeedActions: &splitFeedActions{generation: 1}, page: 1}
	var commands []composer.Reference
	for i := range 36 {
		name := fmt.Sprintf("build-%02d", i)
		commands = append(commands, composer.Reference{ID: "suite:" + name, Kind: composer.Skill, Label: "/" + name})
	}
	a.Hooks.Conversation = func(c *ui.Context, cv *viewmodel.Conversation, comp *composer.State) (*composer.Context, ConversationActions) {
		if feed.actions == nil {
			feed.actions = &actions{a: a, c: c, cv: cv, comp: comp}
		}
		a.TrackSession(cv.Node, cv.ID, cv)
		return &composer.Context{Models: slices.Clone(data.Models), Commands: slices.Clone(commands)}, feed
	}
	tt := uitest.New(a.View, 1480, 1050, 1, "en", opaque)
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	settle(tt)
	comp := a.Composer(cv.ID)
	running := cv.Running()
	deliver := func(general bool) {
		t.Helper()
		transition := cv.Running() != running
		running = cv.Running()
		start := len(tt.Remakes())
		feed.generation++
		answer := fmt.Sprintf("Answer %d", feed.generation)
		cv.Turns = slices.Clone(cv.Turns)
		cv.Turns[len(cv.Turns)-1].Reply.Blocks = []conversation.Block{{Text: answer}}
		a.NotifySession(cv.ID)
		if general {
			a.Notify()
		}
		tt.Advance(50 * time.Millisecond)
		if !tt.HasText(answer) || !tt.HasText("Chart") {
			t.Fatalf("lost answer or table at %d", feed.generation)
		}
		// Only the tail can switch between a live and a finished row.
		for _, r := range tt.Remakes()[start:] {
			if r.Remade() && strings.Contains(r.At, "transcript_list.go:") {
				if !transition || r.Made > 100 {
					t.Fatalf("delivery %d rebuilt the transcript: %+v", feed.generation, r)
				}
				transition = false
			}
		}
	}
	for i := range 5 {
		deliver(i%2 == 1)
	}
	input, ok := tt.AccessByRole(ui.RoleTextField, i18n.In("en", "composer"))
	if !ok {
		t.Fatal("missing input")
	}
	tt.ClickAt(input.Bounds.Center())
	tt.Type("draft /b")
	settle(tt)
	if !tt.HasText("/build-00") {
		t.Fatalf("missing skill %s", comp.Draft)
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	start := len(tt.Remakes())
	for i := range 8 {
		deliver(i%2 == 1)
		choice, ok := tt.AccessByRole(ui.RoleListItem, "/build-01")
		if !ok || !choice.Selected {
			t.Fatalf("lost choice on %d", i)
		}
	}
	for _, r := range tt.Remakes()[start:] {
		if r.Remade() && strings.Contains(r.At, "/composer/references.go:") {
			t.Fatalf("stream replaced the slash picker: %+v", r)
		}
	}
	commands[1].Label = "/build-live"
	deliver(false)
	if !tt.HasText("/build-live") || tt.HasText("/build-01") {
		t.Error("stale skills on session notification")
	}
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	if len(comp.References) != 1 || comp.References[0].Label != "/build-live" {
		t.Errorf("wrong choice: %v", comp.References)
	}
	for _, key := range []string{"details", "sidebar_toggle", "details", "sidebar_toggle"} {
		button, ok := headerButton(tt, i18n.In("en", key))
		if !ok {
			t.Fatalf("missing %s", key)
		}
		nav, panel := a.NavOpen, a.PanelOpen
		tt.ClickAt(button.Bounds.Center())
		for i := range 6 {
			deliver(i%2 == 1)
		}
		if key == "sidebar_toggle" && nav == a.NavOpen || key == "details" && panel == a.PanelOpen {
			t.Fatalf("%s did not toggle its panel", key)
		}
	}
	comp.OpenModelList()
	settle(tt)
	option, ok := tt.AccessNamed("Model-01")
	if !comp.ModelPickerOpen() || !ok {
		t.Fatal("missing model picker")
	}
	tt.Press(option.Bounds.Center(), 0)
	tt.Frame()
	start = len(tt.Remakes())
	for i := range 8 {
		deliver(i%2 == 1)
	}
	for i := range 4 {
		r := &cv.Turns[len(cv.Turns)-1].Reply
		if i%2 == 0 {
			r.Status, r.Phase = conversation.Completed, conversation.PhaseNone
		} else {
			r.Status, r.Phase = conversation.Running, conversation.Generating
		}
		deliver(false)
	}
	for _, r := range tt.Remakes()[start:] {
		if r.Remade() && strings.Contains(r.At, "/composer/models.go:") {
			t.Fatalf("run state replaced the model picker: %+v", r)
		}
	}
	tt.Release(option.Bounds.Center())
	tt.Frame()
	if comp.Model != "Model-01" || !comp.ModelPickerOpen() {
		t.Fatalf("delivery lost the model press, selected %q", comp.Model)
	}
	data.Models[1].Name = "Current-01"
	deliver(false)
	if !tt.HasText("Current-01") || tt.HasText("Model-01") {
		t.Error("stale models on session notification")
	}
	deliver(true)
	if !tt.HasText("Current-01") || tt.HasText("Model-01") {
		t.Error("stale models on general notification")
	}
}
