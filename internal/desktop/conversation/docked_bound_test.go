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

func TestDockedToolsAndGuidanceStayMounted(t *testing.T) {
	const id, slot = "session", "desk/session"
	for _, guided := range []bool{false, true} {
		t.Run(fmt.Sprintf("guided=%t", guided), func(t *testing.T) {
			s, a := New(), &dockedResourceActions{revision: 1, scope: "first"}
			a.generation, a.catalog = 1, 1
			sess := Session{DefaultSpeaker: "Group", HideTurnMenus: true, HideTurnChanges: true}
			sess.DefaultSpeakerAvatar = func(*ui.Context, float32) { ui.Text("Default avatar") }
			s.SpeakerRoleAvatar = func(_ *ui.Context, _, role string, _ float32) bool {
				ui.Text(fmt.Sprintf("%s-%d", role, a.catalog))
				return true
			}
			turns := []Turn{{ID: "live", User: "Start", Reply: Reply{Status: Running, Phase: ExecutingTool}}}
			turn := &turns[0]
			r := &turn.Reply
			for i := range 14 {
				key := fmt.Sprintf("call%d", i)
				if guided && i%5 == 0 {
					turn.Segments = append(turn.Segments, Segment{Inputs: []Input{{ID: key, User: "Prompt " + key}}, From: len(r.Blocks)})
				}
				r.Blocks = append(r.Blocks,
					Block{Text: "Inspect " + key, Label: "Agent", SpeakerRole: "helper"},
					Block{Kind: ToolsBlock, Calls: []Call{{ID: key, Name: "run_command", Label: "Run", Detail: "echo " + key, Output: &Output{Text: "done"}}}})
			}
			tt := uitest.Fast(func(c *ui.Context) { theme.Apply(c, "", theme.Light); DockedSlot(c, s, slot, id, turns, &sess, a, nil) }, 1000, 2200, "en")
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			tt.Frame()
			tt.Frame()
			update := func(remake bool) {
				t.Helper()
				a.generation++
				next := sess
				checkRowRefresh(t, tt, remake, func() { s.UpdateSlot(slot, id, turns, &next, a) })
			}
			require := func(text string) {
				t.Helper()
				if !tt.HasText(text) {
					t.Fatalf("missing %q: %q", text, tt.Texts())
				}
			}
			require("helper-1")
			if guided {
				require("Prompt call10")
			}
			start := len(tt.Remakes())
			r.Phase = Generating
			r.Blocks = append(r.Blocks, Block{Text: "Ready", Label: "Agent", SpeakerRole: "helper"})
			update(false)
			a.catalog++
			for range 3 {
				r.Blocks[len(r.Blocks)-1].Text += " now"
				update(false)
			}
			tt.Advance(time.Second)
			require("Ready now now now")
			require("helper-2")
			if tt.HasText("helper-1") || tt.HasText("Default avatar") {
				t.Fatal("retained a stale avatar")
			}
			r.Phase = ExecutingTool
			r.Blocks = append(r.Blocks, Block{Kind: ToolsBlock, Calls: []Call{{Name: "read_file", Label: "Read", ID: "read", Detail: "start.go", Running: true}}})
			update(false)
			call := &r.Blocks[len(r.Blocks)-1].Calls[0]
			call.Detail = "later.go"
			update(false)
			call.Running = false
			r.Phase = AwaitingResponse
			update(false)
			require("later.go")
			if tt.HasText("start.go") {
				t.Fatal("retained stale tool detail")
			}
			r.Phase = Generating
			r.Blocks = append(r.Blocks, Block{Text: "Complete", Label: "Agent", SpeakerRole: "helper"})
			update(false)
			require("Agent")
			if strings.Count(strings.Join(tt.Texts(), "\n"), "Agent") != max(1, len(turn.Segments)) {
				t.Fatalf("incorrect speaker count: %q", tt.Texts())
			}
			for _, rec := range tt.Remakes()[start:] {
				if rec.Remade() && rec.Made > 100 && rec.Retired > 100 {
					t.Fatalf("replaced a large subtree: %+v", rec)
				}
			}
			// A different speaker in one segment must update the label and avatar.
			from := 0
			if guided {
				from = turn.Segments[len(turn.Segments)-1].From
			}
			for i := from; i < len(r.Blocks); i++ {
				if r.Blocks[i].Kind == TextBlock {
					r.Blocks[i].Label, r.Blocks[i].SpeakerRole = "Reviewer", "review"
				}
			}
			update(false)
			require("Reviewer")
			require("review-2")
			if tt.HasText("Agent") != guided || tt.HasText("helper-2") != guided {
				t.Fatal("an earlier segment lost its speaker or the last segment retained it")
			}
			// A press begun in the old panel cannot activate a replacement resource.
			first, ok := tt.Find("echo call0")
			if !ok {
				t.Fatal(tt.Texts())
			}
			tt.Press(first.Center(), 0)
			tt.Frame()
			r.Blocks[1].Calls[0].Output = &Output{Text: "Replacement"}
			a.scope = "other"
			update(true)
			tt.Release(first.Center())
			tt.Frame()
			if tt.HasText("Replacement") {
				t.Fatal("press crossed panel scope")
			}
			if err := tt.Click("echo call0"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			require("Replacement")
			a.revision++
			update(true)
			sess.ReadOnly = true
			update(true)
		})
	}
}
