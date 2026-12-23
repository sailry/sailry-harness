package conversation

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestLongAnswerKeepsMarkdownUntilRunFinishes(t *testing.T) {
	turns := transcriptHistory(1000)
	r := &turns[len(turns)-1].Reply
	r.Status, r.Phase = Running, Generating
	r.Blocks[0].Text = "Table\n\n| Path | State |\n|---|---|\n" + strings.Repeat("| a long file name | Verified |\n", 48)
	s, session, a := New(), &Session{}, &publishedFeed{}
	a.generation, a.revision = 1, 1
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		View(c, s, "chat", turns, session, a)
	}, 1024, 1024, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Verified") {
		t.Fatal("answer table did not mount")
	}
	update := func() { a.generation++; s.UpdateSession("chat", turns, session, a) }
	before := len(tt.Remakes())
	for i := range 4 {
		r.Phase = Generating
		r.Blocks[0].Text += fmt.Sprintf("| publish-%d | Verified |\n", i)
		checkRowRefresh(t, tt, false, update)
		r.Phase = AwaitingResponse
		checkRowRefresh(t, tt, false, update)
		if !tt.HasText(fmt.Sprintf("publish-%d", i)) {
			t.Fatal("leaving the generating phase must flush the latest text")
		}
	}
	for _, rec := range tt.Remakes()[before:] {
		if rec.Remade() && strings.Contains(rec.At, "bound_reply.go:") && rec.Retired > 100 {
			t.Fatalf("phase change replaced the existing table: %+v", rec)
		}
	}
	r.Status, r.Phase = Completed, PhaseNone
	update()
	tt.Frame()
	if !tt.HasText("publish-3") {
		t.Fatal("missing final text")
	}
}

func TestPublishedToolPhasesKeepTranscriptAndEarlierBlocks(t *testing.T) {
	s, session := New(), &Session{}
	a := &publishedFeed{resourceFeed{feedActions: feedActions{generation: 1}, revision: 1}}
	var blocks []Block
	for i := range 12 {
		blocks = append(blocks, Block{Text: fmt.Sprintf("Step %d", i)}, Block{Kind: ToolsBlock, Calls: []Call{{ID: fmt.Sprint(i), Label: "Read", Detail: fmt.Sprintf("file-%d", i)}}})
	}
	blocks = append(blocks, Block{Kind: ProgressBlock, Steps: []Step{{Text: "Check"}}})
	turns := []Turn{{ID: "current", User: "Run", Reply: Reply{Status: Running, Phase: ExecutingTool, Blocks: blocks}}}
	tt := uitest.Fast(func(c *ui.Context) { theme.Apply(c, "", theme.Light); View(c, s, "chat", turns, session, a) }, 1050, 1900, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	if !tt.HasText("Step 0") {
		t.Fatalf("missing initial content: %q", tt.Texts())
	}
	notify := func() { a.generation++; s.UpdateSession("chat", turns, session, a) }
	r := &turns[0].Reply
	for j := range 8 {
		before := len(tt.Remakes())
		r.Phase = AwaitingResponse
		if j%2 == 0 {
			r.Phase = ExecutingTool
		}
		call := &blocks[len(blocks)-2].Calls[0]
		call.Running = j%2 == 0
		call.AwaitingModel = !call.Running
		call.Label = fmt.Sprintf("Action %d", j)
		r.Elapsed += time.Second
		checkRowRefresh(t, tt, false, notify)
		for _, rec := range tt.Remakes()[before:] {
			if rec.Remade() && rec.Made > 50 {
				t.Fatalf("tool delivery rebuilt other blocks: %+v", rec)
			}
		}
		if !tt.HasText(call.Label) || !tt.HasText("Step 0") || !tt.HasText(Elapsed(r.Elapsed)) {
			t.Fatalf("lost update: %q", tt.Texts())
		}
	}
	r.Phase = Generating
	r.Blocks = append(r.Blocks, Block{Text: "Answer"})
	checkRowRefresh(t, tt, false, notify)
	r.Blocks[len(r.Blocks)-1].Text += " grows"
	checkRowRefresh(t, tt, false, notify)
	tt.Advance(time.Second)
	if !tt.HasText("Answer grows") {
		t.Fatalf("stale answer: %q", tt.Texts())
	}
}

func TestPublishedHistoryIgnoresLiveSibling(t *testing.T) {
	s, session := New(), &Session{}
	s.setWork("chat", "work-review", true)
	a := &publishedFeed{resourceFeed{feedActions: feedActions{generation: 1}, revision: 1}}
	turns := []Turn{reviewTurn(), {ID: "live", Reply: Reply{Status: Running, Phase: Generating, Blocks: []Block{{Text: "Working"}}}}}
	tt := uitest.Fast(func(c *ui.Context) { theme.Apply(c, "", theme.Light); View(c, s, "chat", turns, session, a) }, 1000, 1400, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	update := func() { a.generation++; s.UpdateSession("chat", turns, session, a) }
	for range 5 {
		turns[0] = reviewTurn()
		turns[1].Reply.Blocks[0].Text += "!"
		checkRowRefresh(t, tt, false, update)
	}
	turns[0].Reply.Blocks[0].Calls[0].Label = "Changed operation"
	checkRowRefresh(t, tt, false, update)
	tt.Advance(time.Second)
	if !tt.HasText("Changed operation") || !tt.HasText("Working!!!!!") {
		t.Fatalf("stale history or tail: %q", tt.Texts())
	}
}

func TestBoundGuidanceRetainsEarlierPartsAndFoldsOnCompletion(t *testing.T) {
	s, session := New(), &Session{}
	a := &publishedFeed{resourceFeed{feedActions: feedActions{generation: 1}, revision: 1}}
	turns := []Turn{{ID: "guided", Segments: []Segment{
		{Inputs: []Input{{ID: "guided", User: "First"}}},
		{From: 2, Inputs: []Input{{ID: "follow", User: "Continue"}}},
	}, Reply: Reply{Status: Running, Phase: Generating, Blocks: []Block{
		{Text: "Prior output"}, {Kind: ToolsBlock, Calls: []Call{{ID: "first", Label: "Read file"}}}, {Text: "New output"},
	}}}}
	tt := uitest.Fast(func(c *ui.Context) { theme.Apply(c, "", theme.Light); View(c, s, "chat", turns, session, a) }, 1000, 1350, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	update := func() { a.generation++; s.UpdateSession("chat", turns, session, a) }
	r := &turns[0].Reply
	r.Blocks[2].Text += " continues"
	checkRowRefresh(t, tt, false, update)
	tt.Advance(time.Second)
	if !tt.HasText("Prior output") || !tt.HasText("Continue") || !tt.HasText("New output continues") {
		t.Fatalf("lost guided reply: %q", tt.Texts())
	}
	r.Status, r.Phase = Completed, PhaseNone
	checkRowRefresh(t, tt, true, update)
	if tt.HasText("Prior output") || !tt.HasText("New output continues") {
		t.Fatalf("failed to fold work on completion: %q", tt.Texts())
	}
}

func TestPublishedIndependentToolsOnlyReplaceChangedCall(t *testing.T) {
	for _, compact := range []bool{false, true} {
		t.Run(fmt.Sprint(compact), func(t *testing.T) {
			s, session := New(), &Session{}
			s.CompactDisplay = compact
			a := &publishedFeed{resourceFeed{feedActions: feedActions{generation: 1}, revision: 1}}
			var blocks []Block
			for i := range 28 {
				blocks = append(blocks, Block{Kind: ToolsBlock, Calls: []Call{{ID: fmt.Sprint(i), Label: fmt.Sprintf("Operation %d", i), Standalone: true, Terminal: compact}}})
			}
			turns := []Turn{{ID: "many", Reply: Reply{Status: Running, Phase: ExecutingTool, Blocks: blocks}}}
			tt := uitest.Fast(func(c *ui.Context) { theme.Apply(c, "", theme.Light); View(c, s, "chat", turns, session, a) }, 980, 1500, "en")
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			tt.Frame()
			for n := range 5 {
				before := len(tt.Remakes())
				label := fmt.Sprintf("Current %d", n)
				blocks[len(blocks)-1].Calls[0].Label = label
				a.generation++
				s.UpdateSession("chat", turns, session, a)
				tt.Frame()
				for _, rec := range tt.Remakes()[before:] {
					if rec.Remade() && rec.Made > 40 {
						t.Fatalf("sibling tools remounted: %+v", rec)
					}
				}
				if !tt.HasText("Operation 0") || !tt.HasText(label) {
					t.Fatalf("tool update missing: %q", tt.Texts())
				}
			}
		})
	}
}

func TestPublishedReferencesFollowLatestTarget(t *testing.T) {
	for _, guided := range []bool{false, true} {
		t.Run(fmt.Sprint(guided), func(t *testing.T) {
			s, session := New(), &Session{}
			a := &publishedFeed{resourceFeed{feedActions: feedActions{generation: 1}, revision: 1}}
			turns := []Turn{{ID: "read", User: "Open @Research", Reply: Reply{Status: Running, Phase: Generating, Blocks: []Block{{Text: "Reading"}}}}}
			input := "read"
			if guided {
				input = "second"
				turns[0].Segments = []Segment{{Inputs: []Input{{ID: "read", User: "First"}}}, {Inputs: []Input{{ID: input, User: turns[0].User}}}}
			}
			clicked := 0
			publish := func(n int) {
				session.References = map[string][]Reference{input: {{ID: "file", Label: "Research", TypeKey: "directory_file_kind", Open: func() { clicked = n }}}}
				a.generation++
				turns[0].Reply.Blocks[0].Text = fmt.Sprintf("Reading %d", n)
				s.UpdateSession("chat", turns, session, a)
			}
			publish(1)
			tt := uitest.Fast(func(c *ui.Context) { theme.Apply(c, "", theme.Light); View(c, s, "chat", turns, session, a) }, 980, 950, "en")
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			tt.Frame()
			checkRowRefresh(t, tt, false, func() { publish(2) })
			tt.Advance(time.Second)
			for _, item := range tt.AccessAll() {
				if item.Role == ui.RoleLink {
					tt.ClickAt(item.Bounds.Center())
					break
				}
			}
			tt.Frame()
			if clicked != 2 || !tt.HasText("Reading 2") {
				t.Fatalf("stale reference %d, texts %q", clicked, tt.Texts())
			}
			session.References[input][0].Label = "Renamed"
			checkRowRefresh(t, tt, true, func() { s.UpdateSession("chat", turns, session, a) })
		})
	}
}
