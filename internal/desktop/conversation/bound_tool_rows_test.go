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

// A late tool's status must not close an earlier page or steal a pending
// press. Cover both a single group of calls and an expanded kind subgroup.
func TestPublishedToolPagesSurviveLaterUpdates(t *testing.T) {
	for _, mixed := range []bool{false, true} {
		t.Run(fmt.Sprintf("mixed=%t", mixed), func(t *testing.T) {
			s, session := New(), &Session{}
			a := &publishedFeed{resourceFeed{feedActions: feedActions{generation: 1}, revision: 1}}
			var calls []Call
			read := func(i int) Call {
				id := fmt.Sprintf("read-%02d", i)
				return Call{ID: id, Name: "read_file", Label: "Read", Detail: id + ".go", Output: &Output{Text: "Result " + id}}
			}
			for i := range 32 {
				calls = append(calls, read(i))
			}
			if mixed {
				calls = append(calls, Call{ID: "command", Name: "run_command", Label: "Command", Detail: "pwd"})
			}
			s.setOpen("chat", "tool-run-read-00", true)
			if mixed {
				s.setOpen("chat", "tool-kind-read-00", true)
			}
			turns := []Turn{{ID: "active", Reply: Reply{Status: Running, Phase: ExecutingTool, Blocks: []Block{{Kind: ToolsBlock, Calls: calls}}}}}
			tt := uitest.Fast(func(c *ui.Context) { theme.Apply(c, "", theme.Light); View(c, s, "chat", turns, session, a) }, 950, 1950, "en")
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			tt.Frame()
			earlier := i18n.In("en", "tool_rows_earlier", "count", 32-shownRows)
			if err := tt.Click(earlier); err != nil {
				t.Fatalf("show earlier: %v; %q", err, tt.Texts())
			}
			tt.Frame()
			tt.Advance(time.Second)
			first, ok := tt.Find("read-00.go")
			if !ok {
				t.Fatalf("first call hidden: %q", tt.Texts())
			}
			point := first.Center()
			tt.Press(point, 0)
			update := func() {
				t.Helper()
				start := len(tt.Remakes())
				a.generation++
				turns[0].Reply.Blocks[0].Calls = calls
				s.UpdateSession("chat", turns, session, a)
				tt.Frame()
				for _, rec := range tt.Remakes()[start:] {
					if rec.Remade() && (rec.Made > 40 || rec.Retired > 40) {
						t.Fatalf("tool update replaced other calls: %+v", rec)
					}
				}
				if !tt.HasText("read-00.go") {
					t.Fatalf("lost visible page: %q", tt.Texts())
				}
			}
			calls[31].Running = true
			calls[31].Detail = "changed.go"
			update()
			tt.Release(point)
			tt.Frame()
			if !tt.HasText("Result read-00") || !tt.HasText("changed.go") {
				t.Fatalf("lost press or update: %q", tt.Texts())
			}
			calls = append(calls, read(32))
			update()
			if !tt.HasText("read-32.go") || !tt.HasText("Result read-00") {
				t.Fatalf("lost appended or expanded content: %q", tt.Texts())
			}
		})
	}
}

func TestApprovalRegroupKeepsFollowingTools(t *testing.T) {
	s, session := New(), &Session{}
	a := &publishedFeed{resourceFeed: resourceFeed{feedActions: feedActions{generation: 1}, revision: 1}}
	calls := []Call{
		{ID: "a", Name: "read", Label: "Read file", Detail: "first.go"},
		{ID: "b", Name: "read", Label: "Read file", Detail: "pending.go", Pending: true},
		{ID: "c", Name: "read", Label: "Read file", Detail: "third.go"},
	}
	for i := range 40 {
		calls = append(calls, Call{ID: fmt.Sprintf("standalone-%d", i), Standalone: true, Label: "Run", Detail: fmt.Sprintf("following-%d", i), Output: &Output{Text: "content"}})
	}
	turns := []Turn{{ID: "active", Reply: Reply{Status: Running, Phase: ExecutingTool, Blocks: []Block{{Kind: ToolsBlock, Calls: calls}}}}}
	tt := uitest.Fast(func(c *ui.Context) { theme.Apply(c, "", theme.Light); View(c, s, "chat", turns, session, a) }, 980, 1950, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	for i := range 6 {
		start := len(tt.Remakes())
		calls[1].Pending = i%2 != 0
		a.generation++
		s.UpdateSession("chat", turns, session, a)
		tt.Frame()
		total := 0
		for _, rec := range tt.Remakes()[start:] {
			total += rec.Made
		}
		if total > 60 {
			t.Fatalf("approval replaced unrelated tools (%d new nodes)", total)
		}
		if tt.HasText("pending.go") != calls[1].Pending || !tt.HasText("following-39") {
			t.Fatalf("approval grouping is stale: %q", tt.Texts())
		}
	}
}
