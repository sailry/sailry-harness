package conversation

import (
	"strings"
	"testing"
	"time"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestTranscriptLayerIgnoresUnchangedDelivery(t *testing.T) {
	s, session := New(), &Session{}
	a := &resourceFeed{feedActions: feedActions{generation: 1}, revision: 1}
	turns := []Turn{{ID: "row", Reply: Reply{Blocks: []Block{{Text: "Still here"}}}}}
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		Docked(c, s, "chat", turns, session, a, func() { ui.Box().Style(st.Height(140)) })
	}, 810, 680, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	defer tt.Close()
	tt.Advance(time.Second)
	tt.Frame()
	tt.Frame()
	before := tt.Stats().Layers
	if before == 0 || !tt.HasText("Still here") {
		t.Fatalf("missing cached transcript: layers=%v", before)
	}
	for range 3 {
		s.UpdateSession("chat", turns, session, a)
		tt.Frame()
	}
	if delta := tt.Stats().Layers - before; delta != 0 {
		t.Errorf("unchanged notifications repainted %d layers", delta)
	}
	turns[0].Reply.Blocks[0].Text = "Changed here"
	s.UpdateSession("chat", turns, session, a)
	tt.Frame()
	if !tt.HasText("Changed here") || tt.Stats().Layers == before {
		t.Fatal("real change did not repaint")
	}
}

func TestTranscriptLayerFollowsDockVisibility(t *testing.T) {
	s, session := New(), &Session{}
	turns := []Turn{{ID: "row", User: "With dock", InputOnly: true}}
	height := ui.NewSignal(float32(140))
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		Docked(c, s, "chat", turns, session, still{}, func() { ui.Box().Style(st.Height(height.Get)) })
	}, 810, 680, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	defer tt.Close()
	tt.SetScale(2)
	tt.Frame()
	tt.Frame()
	if tt.Stats().Layers == 0 {
		t.Fatal("missing dock mask")
	}
	height.Set(0)
	tt.Frame()
	tt.Frame()
	before := tt.Stats().Layers
	turns[0].User = "Without dock"
	s.UpdateSession("chat", turns, session, still{})
	tt.Frame()
	if !tt.HasText("Without dock") || tt.Stats().Layers != before {
		t.Fatalf("expected direct painting without dock, got %d additional layers", tt.Stats().Layers-before)
	}
	height.Set(140)
	tt.Frame()
	tt.Frame()
	if tt.Stats().Layers == before || !tt.HasText("Without dock") {
		t.Fatal("restoring the dock did not restore the mask and transcript")
	}
}

func TestRunningTurnKeepsGuidanceAndToolHistory(t *testing.T) {
	for _, shape := range []string{"guidance", "tool table", "question", "retry", "citation"} {
		t.Run(shape, func(t *testing.T) {
			s, session := New(), &Session{}
			a := &resourceFeed{feedActions: feedActions{generation: 1}, revision: 1}
			turns := []Turn{{ID: "turn", User: "First input", Reply: Reply{Status: Running, Phase: Generating, Blocks: []Block{{Text: "Earlier answer"}, {Text: "Latest"}}}}}
			turn := &turns[0]
			r := &turn.Reply
			switch shape {
			case "guidance":
				turn.Segments = []Segment{{Inputs: []Input{{ID: turn.ID, User: turn.User}}}, {From: 1, Inputs: []Input{{ID: "guide", User: "Latest guidance"}}}}
			case "tool table":
				r.Blocks[0] = Block{Kind: ToolsBlock, Calls: []Call{{ID: "test", Label: "Inspect", Output: &Output{Table: &Table{Columns: []string{"Key"}, Rows: [][]string{{"Value"}}}}}}}
			case "question":
				r.Blocks[0] = Block{Kind: QuestionBlock, Question: &Question{Prompt: "Keep it?", Options: []string{"Yes", "No"}, Answers: []string{"Yes"}, State: QuestionAnswered}}
			case "retry":
				r.Blocks[0] = Block{Kind: RetryBlock, Retry: &Retry{Request: "request", Stopped: true}}
			case "citation":
				r.Citations = []Citation{{URI: "https://example.test", End: 3}}
			}
			tt := ui.NewTesterWith(func() { c := ui.Current(); theme.Apply(c, "", theme.Light); View(c, s, "chat", turns, session, a) }, 910, 890, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
			defer tt.Close()
			tt.Frame()
			tt.Frame()
			update := func() { a.generation++; s.UpdateSession("chat", turns, session, a) }
			for range 3 {
				r.Elapsed += time.Second
				r.Blocks[1].Text += " more"
				checkRowRefresh(t, tt, false, update)
				if !tt.HasText(r.Blocks[1].Text) || !tt.HasText(Elapsed(r.Elapsed)) {
					t.Fatalf("missing text or timer: %q", tt.Texts())
				}
			}
			switch shape {
			case "guidance":
				turn.Segments[1].Inputs[0].User = "Corrected guidance"
			case "tool table":
				r.Blocks[0].Calls[0].Output.Table.Rows[0][0] = "Other"
			case "question":
				r.Blocks[0].Question.Answers[0] = "No"
			case "retry":
				r.Blocks[0].Retry.Stopped = false
			case "citation":
				r.Citations[0].URI += "/changed"
			}
			checkRowRefresh(t, tt, true, update)
			if shape == "guidance" && !strings.Contains(strings.Join(tt.Texts(), " "), "Corrected guidance") {
				t.Fatal("stale guidance")
			}
		})
	}
}
