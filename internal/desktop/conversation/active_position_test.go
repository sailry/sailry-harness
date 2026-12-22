package conversation

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

type movingFeed struct {
	publishedFeed
	clockRow int
}

func (a *movingFeed) TranscriptPageRevision() uint64 { return a.generation }
func (a *movingFeed) TranscriptClock(row int) (time.Time, time.Time) {
	a.clockRow = row
	return time.Time{}, time.Time{}
}

func TestBoundToolStreamFollowsTurnAcrossHistoryPages(t *testing.T) {
	s, session, a := New(), &Session{}, &movingFeed{}
	a.generation, a.revision = 1, 1
	var blocks []Block
	for i := range 18 {
		blocks = append(blocks, Block{Text: fmt.Sprintf("Step %d", i)}, Block{Kind: ToolsBlock, Calls: []Call{{ID: fmt.Sprint(i), Name: "run_command", Label: "Run"}}})
	}
	turns := []Turn{{ID: "live", User: "Go", Reply: Reply{Status: Running, Phase: ExecutingTool, Blocks: blocks}}}
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		Docked(c, s, "chat", turns, session, a, func() {})
	}, 1020, 3000, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	for i := range 8 {
		if i < 4 {
			turns = append([]Turn{{ID: fmt.Sprintf("history-%d", i), Reply: Reply{Blocks: []Block{{Text: "Older"}}}}}, turns...)
		} else {
			turns = turns[1:]
		}
		r := &turns[len(turns)-1].Reply
		r.Elapsed = time.Duration(i+1) * time.Second
		text := fmt.Sprintf("Update %d", i)
		if i%2 == 0 {
			r.Phase = Generating
			r.Blocks = append(r.Blocks, Block{Text: text})
		} else {
			r.Phase = ExecutingTool
			r.Blocks = append(r.Blocks, Block{Kind: ToolsBlock, Calls: []Call{{ID: "more-" + text, Name: "read_file", Label: text, Running: true}}})
		}
		a.generation++
		checkRowRefresh(t, tt, false, func() { s.UpdateSession("chat", turns, session, a) })
		tt.Advance(time.Second)
		if a.clockRow != len(turns)-1 || !tt.HasText(text) || !tt.HasText(Elapsed(r.Elapsed)) || !tt.HasText("Step 0") {
			t.Fatalf("lost active row after page %d: clock row=%d texts=%q", i, a.clockRow, tt.Texts())
		}
	}
}

func TestBoundToolStreamRefreshesWithoutANewPublication(t *testing.T) {
	for _, mode := range []string{"notify", "opening", "offline"} {
		t.Run(mode, func(t *testing.T) {
			s, session, a := New(), &Session{}, &movingFeed{}
			status := Running
			if mode == "notify" {
				a.generation, a.revision = 1, 1
			}
			if mode == "offline" {
				status = Unsynced
			}
			load := func(version int) func(func(*Output)) func() {
				return func(apply func(*Output)) func() {
					apply(&Output{Text: fmt.Sprintf("Detail %d", version)})
					return nil
				}
			}
			turns := []Turn{{ID: "live", User: "Go", Reply: Reply{Status: status, Phase: AwaitingResponse, Blocks: []Block{
				{Kind: ToolsBlock, Calls: []Call{{ID: "command", Label: "Command", Output: &Output{}, Load: load(0)}}},
				{Text: "Previous answer"},
				{Kind: ToolsBlock, Calls: []Call{{ID: "later", Label: "Starting"}}},
				{Text: "First"},
			}}}}
			tt := uitest.Fast(func(c *ui.Context) { theme.Apply(c, "", theme.Light); View(c, s, "chat", turns, session, a) }, 980, 820, "en")
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			tt.Frame()
			r := &turns[0].Reply
			update := func() {
				if mode == "notify" {
					s.NotifySession("chat")
				} else {
					s.UpdateSession("chat", turns, session, a)
				}
			}
			for i := 1; i <= 4; i++ {
				if mode != "notify" {
					r.Blocks[0].Calls[0].Load = load(i)
				}
				call := &r.Blocks[2].Calls[0]
				call.Label = fmt.Sprintf("Action %d", i)
				r.Blocks[3].Text = fmt.Sprintf("Result %d", i)
				checkRowRefresh(t, tt, false, update)
				tt.Advance(time.Second)
				if !tt.HasText(call.Label) || !tt.HasText(r.Blocks[3].Text) || !tt.HasText("Previous answer") {
					t.Fatalf("stale content: %q", tt.Texts())
				}
			}
			if mode != "notify" {
				if err := tt.Click("Command"); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if !tt.HasText("Detail 4") {
					t.Fatalf("retained an obsolete loader: %q", tt.Texts())
				}
			}
			if status == Unsynced {
				label := i18n.In("en", "turn_waiting_controller")
				r.Phase = WaitingController
				checkRowRefresh(t, tt, false, update)
				if tt.HasText(label) {
					t.Fatal("offline snapshot advertised a live phase")
				}
				a.generation, a.revision, r.Status = 1, 1, Running
				checkRowRefresh(t, tt, true, update)
				if !tt.HasText(label) {
					t.Fatalf("live phase missing after reconnect: %q", tt.Texts())
				}
			}
			turns[0].User = "Edited input"
			checkRowRefresh(t, tt, true, update)
			if !tt.HasText("Edited input") {
				t.Fatal("input correction was missed")
			}
		})
	}
}
