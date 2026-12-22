package conversation

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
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
