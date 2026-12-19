//go:build mygo1

package conversation

import (
	"testing"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestReplyFooterHideTurnMenus(t *testing.T) {
	uitest.Parallel(t)
	turn := Turn{
		ID:   "turn-1",
		User: "hello",
		Reply: Reply{
			Status: Completed,
			Blocks: []Block{{Kind: TextBlock, Text: "hi there"}},
		},
	}
	render := func(hide bool) *ui.Tester {
		state := New()
		sess := &Session{Connection: Connected, HideTurnMenus: hide}
		return uitest.Fast(func(c *ui.Context) {
			theme.Apply(c, "", theme.Dark)
			ui.Column().Style(st.Size(st.Fill)).Children(func() {
				View(c, state, "s1", []Turn{turn}, sess, still{})
			})
		}, 640, 320, "en")
	}

	normal := render(false)
	if _, ok := normal.AccessNamed(i18n.In("en", "chat_fork")); !ok {
		t.Fatalf("normal session missing fork menu: %q", normal.Texts())
	}
	if _, ok := normal.AccessNamed(i18n.In("en", "more")); !ok {
		t.Fatalf("normal session missing more/export menu: %q", normal.Texts())
	}

	bot := render(true)
	if _, ok := bot.AccessNamed(i18n.In("en", "chat_fork")); ok {
		t.Fatalf("bot session should hide fork menu")
	}
	if _, ok := bot.AccessNamed(i18n.In("en", "more")); ok {
		t.Fatalf("bot session should hide more/export menu")
	}
	if _, ok := bot.AccessNamed(i18n.In("en", "turn_copy")); !ok {
		t.Fatalf("bot session should keep copy button")
	}
}
