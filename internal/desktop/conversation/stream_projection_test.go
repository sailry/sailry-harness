package conversation

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestLongToolHistoryRetainsUnchangedRows(t *testing.T) {
	for _, kind := range []string{"diff", "table"} {
		t.Run(kind, func(t *testing.T) {
			const count = 1000
			out := &Output{}
			var edit func(int)
			if kind == "diff" {
				d := &Diff{Path: "file.go", Lines: make([]DiffLine, count)}
				for i := range d.Lines {
					d.Lines[i] = DiffLine{Op: '+', Text: "added"}
				}
				out.Diff = d
				edit = func(i int) { d.Lines[i].Text = "updated" }
			} else {
				table := &Table{Columns: []string{"Item", "Status"}, Rows: make([][]string, count)}
				for i := range table.Rows {
					table.Rows[i] = []string{"input", "ready"}
				}
				out.Table = table
				edit = func(i int) { table.Rows[i][1] = "updated" }
			}

			turns := transcriptHistory(2000)
			previous, current := &turns[len(turns)-2], &turns[len(turns)-1]
			previous.Reply = Reply{Status: Interrupted, Blocks: []Block{
				{Kind: ToolsBlock, Calls: []Call{{ID: "result", Label: "Inspect", Output: out}}},
				{Text: "| History | Result |\n| --- | --- |\n" + strings.Repeat("| Report | Passed |\n", 25)},
			}}
			current.Reply = Reply{Status: Running, Phase: Generating, Blocks: []Block{{Text: "Working"}}}
			s, sess := New(), &Session{}
			a := &publishedFeed{resourceFeed{feedActions: feedActions{generation: 1}, revision: 1}}
			tt := uitest.Fast(func(c *ui.Context) {
				theme.Apply(c, "", theme.Dark)
				View(c, s, "chat", turns, sess, a)
			}, 1040, 1600, "en")
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			tt.Frame()
			tt.Frame()
			if !tt.HasText("History") || !tt.HasText("Working") {
				t.Fatal("history and live tail must both be mounted")
			}
			notify := func() { s.NotifySession("chat") }
			update := func() {
				a.generation++
				s.UpdateSession("chat", turns, sess, a)
			}
			for range 8 {
				tt.Advance(100 * time.Millisecond)
				checkRowRefresh(t, tt, false, notify)
				current.Reply.Blocks[0].Text += "!"
				checkRowRefresh(t, tt, false, update)
			}
			checkTool := func(changed bool, publish func()) {
				t.Helper()
				before := len(tt.Remakes())
				checkRowRefresh(t, tt, false, publish)
				refreshed := false
				for _, rec := range tt.Remakes()[before:] {
					if rec.Remade() && strings.Contains(rec.At, "tool_update.go:") {
						refreshed = true
					}
				}
				if refreshed != changed || !tt.HasText("History") || !tt.HasText("Working") {
					t.Fatalf("tool refreshed=%v, want %v with history and live tail mounted", refreshed, changed)
				}
			}
			edit(0)
			checkTool(true, notify)
			checkTool(false, notify)
			edit(count - 1)
			checkTool(true, update)
			checkTool(false, update)
		})
	}
}

func TestToolSnapshotSharesDetailLimit(t *testing.T) {
	rows := [][]string{{"one", "two"}, {}, {"three"}}
	table := &Table{Columns: []string{"A", "B"}, Rows: rows}
	diff := &Diff{Lines: make([]DiffLine, maxProjectedDetails-len(rows)-len(table.Columns)-3)}
	blocks := []Block{
		{Kind: ToolsBlock, Calls: []Call{{Output: &Output{Diff: diff}}}},
		{Kind: ToolsBlock, Calls: []Call{{Output: &Output{Table: table}}}},
	}
	var snapshot []Block
	if !captureBlocks(&snapshot, blocks, 1) || !matchesBlocks(snapshot, blocks) {
		t.Fatal("a ragged table must fit the remaining budget")
	}
	rows[2] = append(rows[2], "four")
	if captureBlocks(&snapshot, blocks, 1) || matchesBlocks(snapshot, blocks) {
		t.Fatal("combined tool details exceeded the snapshot budget")
	}
}
