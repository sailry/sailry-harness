//go:build integration && !mygo1

package live

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// auditSessionOverview opens the header's overview on a session of the real
// Node, which the header offers once the conversation has a turn: its
// inventory read is answered and accepted, a session whose turns used no
// tool lists nothing, and ⌘L then focuses the composer. It is a step of
// TestPluginUIIntegration.
func auditSessionOverview(t *testing.T, runtime *Runtime, tester *ui.Tester, session protocol.SessionID, wait func(string, func() bool)) {
	t.Helper()
	text := func(key string) string { return i18n.In("en", key) }
	toggleOverview := func() {
		var button ui.AccessInfo
		wait("the overview button", func() bool {
			for _, e := range tester.AccessAll() {
				if b := e.Bounds; e.Role == ui.RoleButton && e.Name == text("chat_assets_title") && b.X > shell.RailWidth && b.Y >= shell.HeaderHeight+1 && b.Y+b.H <= shell.HeaderHeight+1+52 && !e.Disabled {
					button = e
					return true
				}
			}
			return false
		})
		tester.ClickAt(button.Bounds.X+button.Bounds.W/2, button.Bounds.Y+button.Bounds.H/2)
	}
	toggleOverview()
	wait("the Node's conversation inventory", func() bool {
		read := runtime.overviews[session]
		if read != nil && read.failed {
			t.Fatalf("the real Node's inventory was refused: %q", tester.Texts())
		}
		return read != nil && read.open && read.loaded && !read.loading
	})
	// The docked inventory keeps the meter and hides empty sections. The small
	// popover uses one summary line instead.
	if _, docked := tester.AccessByRole(ui.RoleComplementary, text("chat_assets_title")); docked {
		if !tester.HasText(text("chat_assets_usage")) {
			t.Fatal("missing context usage")
		}
		for _, key := range []string{"chat_assets_progress", "chat_assets_activity", "chat_assets_output", "chat_assets_sources"} {
			if _, found := tester.AccessByRole(ui.RoleDisclosure, text(key)); found {
				t.Fatalf("unexpected empty section %s: %q", key, tester.Texts())
			}
		}
	} else if !tester.HasText(text("chat_assets_waiting")) {
		t.Fatalf("missing empty popover summary: %q", tester.Texts())
	}
	if tester.HasText(text("chat_assets_failed")) || tester.HasText(text("chat_assets_more")) {
		t.Fatalf("the overview of an untouched session: %q", tester.Texts())
	}
	toggleOverview()
	wait("the overview closes", func() bool { return !runtime.overviews[session].open })
	tester.Key(ui.Cmd, ui.KeyL)
	wait("⌘L focuses the composer", func() bool { return tester.Focused(text("composer")) })
	t.Log("overview: the real Node answered list_conversation_assets for the session; ⌘L focused the composer")
}
