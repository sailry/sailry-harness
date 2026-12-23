package conversation

import (
	"fmt"
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestRunningToolUpdatesStayInToolRow(t *testing.T) {
	for _, compact := range []bool{false, true} {
		t.Run(fmt.Sprint(compact), func(t *testing.T) {
			s := New()
			s.CompactDisplay = compact
			session := &Session{}
			a := &resourceFeed{feedActions: feedActions{generation: 1}, revision: 1}
			const text = "Keep the selection above the tools"
			calls := []Call{{ID: "first", Name: "read_file", Label: "Read file", Detail: "a.go"}, {ID: "second", Name: "run_command", Label: "Command", Running: true}}
			turns := []Turn{{ID: "tail", User: "Run tests", Reply: Reply{Status: Running, Phase: ExecutingTool, Blocks: []Block{{Text: text}, {Kind: ToolsBlock, Calls: calls}}}}}
			tt := ui.NewTesterWith(func() {
				c := ui.Current()
				theme.Apply(c, "", theme.Light)
				kit.SetPreferences(c, kit.Preferences{MessageTextSize: 1})
				View(c, s, "chat", turns, session, a)
			}, 980, 740, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
			defer tt.Close()
			tt.SetLocale("en")
			tt.Frame()
			tt.Frame()
			if !tt.HasText(text) {
				t.Fatalf("missing preface %q", tt.Texts())
			}
			update := func() { a.generation++; s.UpdateSession("chat", turns, session, a) }
			r := &turns[0].Reply
			for i := 0; i < 6; i++ {
				calls[len(calls)-1].Running = false
				calls = append(calls, Call{ID: fmt.Sprint(i), Name: "run_command", Label: "Command", Running: true})
				r.Blocks[1].Calls = calls
				r.Elapsed += time.Second
				checkRowRefresh(t, tt, false, update)
				if !tt.HasText(text) || !tt.HasText(Elapsed(r.Elapsed)) {
					t.Fatalf("lost header or timer: %v", tt.Texts())
				}
			}
			if !tt.HasText("Read files: 1, Commands run: 7") {
				t.Fatalf("tool totals were not updated: %q", tt.Texts())
			}
			if reads := tt.Untracked(); len(reads) > 0 {
				t.Fatalf("untracked tool summary: %v", reads)
			}
			measure := func() uint64 {
				runtime.GC()
				runtime.GC()
				var m runtime.MemStats
				runtime.ReadMemStats(&m)
				return m.HeapAlloc
			}
			start := measure()
			for i := range 120 {
				calls[len(calls)-1].Running = i%2 == 0
				checkRowRefresh(t, tt, false, update)
			}
			end := measure()
			t.Logf("120 updates, live Go heap: %d to %d KiB", start>>10, end>>10)
			if end > start+8<<20 {
				t.Fatalf("retained heap increased by %d bytes", end-start)
			}
			r.Blocks[0].Text = "Corrected preface"
			update()
			tt.Frame()
			if !tt.HasText("Corrected preface") {
				t.Fatal("lost concurrent correction")
			}
		})
	}
}

func TestConfigureMCPFromConversation(t *testing.T) {
	for _, compact := range []bool{false, true} {
		s := New()
		s.CompactDisplay = compact
		var opened string
		s.OpenMCP = func(_ *ui.Context, session, name string) { opened = session + "/" + name }
		calls := []Call{{ID: "other", Name: "read_file", Label: "Read file"}, {ID: "configured", Name: "manage_mcp", Label: "MCP", Detail: "mcp-fixture", ConfigureMCP: true, Standalone: true, Output: &Output{Text: "mcp-fixture"}}}
		turns := []Turn{{ID: "tail", User: "Install server", Reply: Reply{Status: Running, Phase: ExecutingTool, Blocks: []Block{{Kind: ToolsBlock, Calls: calls}}}}}
		tt := ui.NewTesterWith(func() {
			c := ui.Current()
			theme.Apply(c, "", theme.Light)
			View(c, s, "chat", turns, &Session{}, still{})
		}, 670, 520, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
		defer tt.Close()
		tt.SetLocale("en")
		tt.Frame()
		tt.Frame()
		button, ok := tt.AccessByRole(ui.RoleButton, "Configure mcp-fixture")
		if !ok {
			t.Fatalf("missing MCP action in compact=%v: %q", compact, tt.Texts())
		}
		tt.ClickAt(button.Bounds.Center())
		tt.Frame()
		if opened != "chat/mcp-fixture" {
			t.Fatalf("opened %q", opened)
		}
	}
}
