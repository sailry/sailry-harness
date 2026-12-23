package live

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestDockedHistoryBindings(t *testing.T) {
	catalog := i18n.New()
	var history dockedSessionHistory
	mounts, moves := 0, 0
	blocked := ui.NewSignal(false)
	tt := uitest.Fast(func(c *ui.Context) {
		i18n.Bind(c, catalog)
		ui.DynamicOn(blocked.Get, func(disabled bool) {
			mounts++
			dockedSessionControls(c, &history, disabled, false, false, false, protocol.SessionID{},
				func() []protocol.Session { return nil }, func(*protocol.Session) { moves++ }, dockedHistoryOptions{})
		})
	}, 700, 460, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	button := func(lang, key string) ui.AccessInfo {
		t.Helper()
		b, ok := tt.AccessByRole(ui.RoleButton, catalog.In(lang, key))
		if !ok {
			t.Fatalf("missing %s %s: %q", lang, key, tt.Texts())
		}
		return b
	}
	button("en", "chat_new")
	tt.ClickAt(button("en", "chat_connection_history").Bounds.Center())
	tt.Frame()
	tt.Type("abc")
	tt.Frame()
	if history.query != "abc" || !history.open {
		t.Fatalf("history lost search: %+v", history)
	}
	tt.SetLocale("zh-CN")
	tt.Frame()
	tt.Frame()
	if mounts != 1 || !tt.HasText(catalog.In("zh-CN", "connection_search_empty")) || history.query != "abc" {
		t.Fatalf("locale replaced the session or lost search: mounts=%d history=%+v labels=%q", mounts, history, tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.ClickAt(button("zh-CN", "chat_new").Bounds.Center())
	tt.Frame()
	if moves != 1 {
		t.Fatalf("new session action called %d times", moves)
	}
}
