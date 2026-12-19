//go:build mygo1

package shell

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/panes"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
)

func TestSplitChoiceFocus(t *testing.T) {
	for _, focus := range []string{"composer", "message", "message with draft"} {
		t.Run(focus, func(t *testing.T) {
			a, tt := newTester(t)
			tt.Resize(1580, 930)
			a.Panel.TerminalActions = &panel.TerminalActions{Beside: func(id string) func() (string, bool) {
				return func() (string, bool) {
					t.Fatal("chooser started a terminal")
					return "", false
				}
			}}
			a.Notify()
			settle(tt)
			if focus == "composer" || focus == "message with draft" {
				click(t, tt, i18n.In("en", "composer"))
			}
			if focus == "message with draft" {
				tt.Type("unsent")
				tt.Frame()
			}
			if focus != "composer" {
				turns := a.Data.Find(preview.Big).Turns
				click(t, tt, turns[len(turns)-1].User)
			}
			tt.Key(ui.Cmd|ui.Shift, ui.KeyRight)
			settle(tt)
			if !tt.HasText(i18n.In("en", "workspace_new_session")) || !tt.HasText(i18n.In("en", "workspace_new_terminal")) {
				t.Fatal("focused conversation did not open the split chooser")
			}
			tt.Key(0, ui.KeyEscape)
			settle(tt)
			if a.panes.Displayed() != nil || tt.HasText(i18n.In("en", "workspace_new_terminal")) {
				t.Fatal("split chooser did not dismiss cleanly")
			}
			if tt.HasText(i18n.In("en", "message_quote")) {
				t.Fatal("split shortcut left the message selection toolbar open")
			}
			if focus == "composer" {
				tt.Type("after cancel")
				tt.Frame()
				if a.Composer(preview.Big).Draft != "after cancel" {
					t.Fatal("Escape did not return focus to the composer")
				}
			}
			if focus == "message with draft" && a.Composer(preview.Big).Draft != "unsent" {
				t.Fatal("split shortcut changed the draft")
			}
		})
	}
}

func TestSplitChoice(t *testing.T) {
	for _, tc := range []struct {
		name   string
		key    ui.Key
		action string
	}{
		{"left", ui.KeyLeft, "terminal"}, {"right", ui.KeyRight, "terminal"},
		{"above", ui.KeyUp, "terminal"}, {"below", ui.KeyDown, "terminal"},
		{"conversation", ui.KeyDown, "session"}, {"cancel", ui.KeyDown, "cancel"},
		{"keyboard", ui.KeyDown, "keyboard"}, {"filtered", ui.KeyRight, "filtered"},
		{"lost worktree", ui.KeyDown, "offline"}, {"projects disabled", ui.KeyDown, "disabled"},
		{"no module", ui.KeyDown, "none"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, tt := newTester(t)
			tt.Resize(1800, 1024)
			tt.Frame()
			calls, online := 0, true
			a.Panel.TerminalActions = &panel.TerminalActions{Beside: func(id string) func() (string, bool) {
				if id != preview.Big || !online {
					return nil
				}
				return func() (string, bool) {
					calls++
					a.OpenWorkspaceTerminal("split-test", "term")
					return "split-test", true
				}
			}}
			if tc.action == "none" {
				a.workspacePanes = nil
			}
			r := splitTwo(t, a, tt)
			switch tc.name {
			case "left", "above", "no module":
				a.Composer(preview.Big).Focus()
				settle(tt)
			case "below":
				turns := a.Data.Find(preview.Big).Turns
				click(t, tt, turns[len(turns)-1].User)
			default:
				focusPaneHeader(tt, r)
			}
			before := conversationCount(a)
			tt.Key(ui.Cmd|ui.Shift, tc.key)
			settle(tt)
			terminal, conversation := i18n.In("en", "workspace_new_terminal"), i18n.In("en", "workspace_new_session")
			if tc.action == "none" {
				if calls != 0 || conversationCount(a) != before+1 || len(a.panes.Displayed().Targets()) != 3 {
					t.Fatal("expected direct session split")
				}
				return
			}
			if !tt.HasText(terminal) || !tt.HasText(conversation) || calls != 0 || conversationCount(a) != before {
				t.Fatalf("missing chooser, active %v, created %d", a.panes.Active, calls)
			}
			switch tc.action {
			case "cancel", "offline", "disabled":
				switch tc.action {
				case "cancel":
					tt.Type("no matching command")
					settle(tt)
					if !tt.HasText(i18n.In("en", "connection_search_empty")) || tt.HasText(terminal) || tt.HasText(conversation) {
						t.Fatal("expected an empty command list")
					}
					tt.Key(0, ui.KeyEscape)
					settle(tt)
					if !tt.HasText(terminal) || !tt.HasText(conversation) {
						t.Fatal("Escape did not clear the query")
					}
					tt.Key(0, ui.KeyEscape)
				case "offline":
					online = false
					a.Notify()
				case "disabled":
					a.projectsEnabled = false
					a.Notify()
				}
				settle(tt)
				if tt.HasText(terminal) || calls != 0 || conversationCount(a) != before || len(a.panes.Displayed().Targets()) != 2 {
					t.Fatal("cancel created a pane or left the command dialog open")
				}
				return
			case "session":
				click(t, tt, conversation)
				settle(tt)
				if calls != 0 || conversationCount(a) != before+1 || len(a.panes.Displayed().Targets()) != 3 {
					t.Fatal("session choice")
				}
				return
			case "keyboard":
				tt.Key(0, ui.KeyDown)
				tt.Frame()
				tt.Key(0, ui.KeyEnter)
			case "filtered":
				tt.Type("TERM")
				settle(tt)
				if !tt.HasText(terminal) || tt.HasText(conversation) {
					t.Fatal("query did not narrow the commands to the terminal")
				}
				tt.Key(0, ui.KeyEnter)
			default:
				click(t, tt, terminal)
			}
			settle(tt)
			term := panes.Target{Kind: panes.Terminal, ID: "split-test"}
			want := []panes.Target{session(preview.Big), term, session(themeChat)}
			if tc.key == ui.KeyLeft || tc.key == ui.KeyUp {
				want[0], want[1] = want[1], want[0]
			}
			if calls != 1 || a.panes.Active != term || !slices.Equal(a.panes.Displayed().Targets(), want) || conversationCount(a) != before {
				t.Fatalf("created %d active=%v got %v want %v", calls, a.panes.Active, a.panes.Displayed(), want)
			}
		})
	}
}
