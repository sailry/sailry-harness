//go:build mygo1

package live

import (
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preferences"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestTurnContextPopulatesHiddenContextWithoutPollutingMessageText(t *testing.T) {
	snapshot := conversationDefaultsSnapshot()
	provider := &snapshot.Providers[1]
	provider.Models[0].Tools = true
	source := &conversationTestTransport{snapshot: snapshot}
	source.handle = func(req protocol.Request) (link.Response, bool) {
		if req.Command.Kind != "start_session" {
			return link.Response{}, false
		}
		out := source.admitStart(req)
		turn := out.Data.(protocol.QueuedTurn)
		session := source.sessions[turn.Session]
		session.Association = req.Command.Data.(*protocol.ConversationStart).Association
		source.sessions[session.ID] = session
		return link.Response{Output: out}, true
	}
	controller := client.New(source)
	if err := controller.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = controller.Close() })
	r, err := NewWithAssembly(t.Context(), controller, preferences.Open(filepath.Join(t.TempDir(), "prefs.json")), shell.Assembly{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { r.workers.Wait(); _ = r.Close() })
	host := &windowViewHost{runtime: r}
	modeCtx := "当前工作台设置：写作模式"
	mount := host.mountConversation(view.ConversationSpec{
		Association: &view.ConversationAssociation{Namespace: "studio", Kind: "docs", ID: "turn-ctx"},
		Profile:     &view.ComposerProfile{RequireTools: true, HideDevelopment: true},
		TurnContext: func() string { return modeCtx },
	})
	defer mount.Close()
	if !mount.FillPrompt("给我讲一个赚钱的故事") {
		t.Fatal("could not fill draft")
	}
	window := uitest.New(func(c *ui.Context) {
		r.drain(c)
		ui.OnCleanup(r.delivery.bind(c.Post, func(map[string]struct{}) { r.drain(c) }))
		mount.RenderComposer(c)
	}, 700, 460, 1, "en", ui.TesterOptions{})
	defer window.Close()
	window.Frame()
	window.Frame()
	click(t, window, ui.RoleButton, i18n.In("en", "send"))
	for range 3 {
		r.workers.Wait()
		window.Frame()
	}

	source.mu.Lock()
	var gotStart *protocol.ConversationStart
	for _, req := range source.requests {
		if req.Command.Kind == "start_session" {
			gotStart = req.Command.Data.(*protocol.ConversationStart)
		}
	}
	source.mu.Unlock()
	if gotStart == nil {
		t.Fatal("expected start_session request")
	}
	if gotStart.Message.Text != "给我讲一个赚钱的故事" {
		t.Fatalf("visible Message.Text polluted: got %q", gotStart.Message.Text)
	}
	if gotStart.Message.Context != modeCtx {
		t.Fatalf("hidden Message.Context = %q, want %q", gotStart.Message.Context, modeCtx)
	}
}
