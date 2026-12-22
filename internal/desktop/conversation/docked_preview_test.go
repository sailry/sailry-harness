package conversation

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

type dockedBotPreview struct {
	dockedResourceActions
	preview uint64
}

func (a *dockedBotPreview) DockedPreviewRevision() (uint64, string) { return a.preview, a.scope }
func (a *dockedBotPreview) ObserveDockedDetails()                   {}

func TestDockedBotPreviewHandoff(t *testing.T) {
	const id, slot = "bot", "sidebar/bot"
	for _, kind := range []string{"default", "named", "owner", "menu", "resource", "edit", "file", "card"} {
		t.Run(kind, func(t *testing.T) {
			s, a := New(), &dockedBotPreview{preview: 1}
			a.scope = "bot/left"
			turn := reviewTurn()
			turn.Reply.Changes = nil
			work := turn.Reply.Blocks[0]
			turn.Reply.Blocks = []Block{{SourceTurn: turn.ID, Text: "[Report](report.html)\n\n| Check | Result |\n| --- | --- |\n" + strings.Repeat("| Build | Passed |\n", 15)}}
			turn.Controls.ReadOnly = true
			if kind == "file" {
				turn.Files = []File{{ID: "asset", Path: "report.txt"}}
			}
			if kind == "card" {
				turn.Reply.Blocks[0].Text += "\n~~~card\n{}\n~~~"
			}
			if kind == "named" {
				turn.Reply.Blocks[0].Label, turn.Reply.Blocks[0].SpeakerRole = "Reviewer", "qa"
			}
			turns := []Turn{turn}
			session := Session{DefaultSpeaker: "Assistant", DefaultSpeakerAvatarKey: "bot", ReadOnly: true, HideTurnMenus: true, HideTurnChanges: true}
			session.DefaultSpeakerAvatar = func(*ui.Context, float32) { ui.Text("Default avatar") }
			session.ReplyFooter = func(*ui.Context, string, bool) { ui.Text("Bot footer") }
			s.SpeakerRoleAvatar = func(_ *ui.Context, _, role string, _ float32) bool {
				if a.generation == 0 {
					ui.Text("Preview " + role)
				} else if a.catalog == 4 {
					ui.Text("Changed " + role)
				} else {
					ui.Text("Live " + role)
				}
				return true
			}
			tt := uitest.Fast(func(c *ui.Context) {
				theme.Apply(c, "", theme.Dark)
				DockedSlot(c, s, slot, id, turns, &session, a, nil)
			}, 1080, 1200, "en")
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			tt.Frame()
			tt.Frame()
			update := func() { next := session; s.UpdateSlot(slot, id, turns, &next, a) }
			for range 6 {
				checkRowRefresh(t, tt, false, update)
				checkRowRefresh(t, tt, false, func() { s.NotifySession(id) })
			}
			if !tt.HasText("Passed") {
				t.Fatal("preview is missing the table")
			}
			switch kind {
			case "owner":
				a.scope = "bot/right"
			case "menu":
				session.HideTurnMenus = false
			case "resource":
				a.preview++
				checkRowRefresh(t, tt, true, update)
			case "edit":
				turns[0].Reply.Blocks[0].Text = "Updated preview"
				checkRowRefresh(t, tt, true, update)
				if !tt.HasText("Updated preview") {
					t.Fatal("stale preview")
				}
				turns[0].Reply.Blocks[0].Text = "Updated"
			case "default":
				turns[0].Reply.Blocks = append([]Block{work}, turns[0].Reply.Blocks...)
			}
			session.ReadOnly, turns[0].Controls.ReadOnly = false, false
			session.Embed = func(_, _, dest, _ string, _ bool) (Embed, bool) {
				return Embed{File: &File{ID: dest, Path: "Live report.html"}}, true
			}
			a.preview, a.generation, a.catalog, a.revision = 0, 1, 3, 1
			replace := kind == "owner" || kind == "menu" || kind == "edit" || kind == "file" || kind == "card"
			checkRowRefresh(t, tt, replace, update)
			for range 5 {
				a.generation++
				checkRowRefresh(t, tt, false, update)
			}
			if kind == "named" && (!tt.HasText("Live qa") || tt.HasText("Preview qa")) {
				t.Fatalf("stale speaker: %q", tt.Texts())
			}
			if kind == "named" {
				a.catalog++
				checkRowRefresh(t, tt, false, update)
				if !tt.HasText("Changed qa") || tt.HasText("Live qa") {
					t.Fatal("speaker avatar did not follow the catalog")
				}
			}
			if kind == "default" {
				if !tt.HasText("Live report.html") || !tt.HasText("Default avatar") {
					t.Fatalf("missing new resolver or avatar: %q", tt.Texts())
				}
				if _, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "message_edit")); !ok {
					t.Fatal("edit action not enabled on live handoff")
				}
				if err := tt.Click(i18n.In("en", StatusKey(Completed))); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if !tt.HasText("Inspect sources") {
					t.Fatal("published work missing")
				}
			}
		})
	}
}

func TestDockedBotHistoryNotification(t *testing.T) {
	const id, slot = "conversation", "sidebar/history"
	s, a := New(), &dockedBotPreview{}
	a.generation, a.catalog, a.revision, a.scope = 1, 3, 1, "sidebar"
	session := Session{DefaultSpeaker: "Assistant", HideTurnChanges: true, HideTurnMenus: true, ReadOnly: true}
	text := "| Name | Status |\n| --- | --- |\n" + strings.Repeat("| Report | Ready |\n", 24)
	turns := []Turn{{ID: "review", User: "Review", Reply: Reply{Status: Completed, Blocks: []Block{{Text: text}}}}}
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		DockedSlot(c, s, slot, id, turns, &session, a, nil)
	}, 1000, 1200, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	tt.Frame()
	notify := func() { s.NotifySession(id) }
	for range 6 {
		checkRowRefresh(t, tt, false, notify)
	}
	a.catalog++
	checkRowRefresh(t, tt, false, notify)
	turns[0].Reply.Blocks[0].Text = "Updated review"
	checkRowRefresh(t, tt, true, notify)
	if !tt.HasText("Updated review") {
		t.Fatal("stale report")
	}
	next := *a
	checkRowRefresh(t, tt, true, func() { s.UpdateSlot(slot, id, turns, &session, &next) })
	checkRowRefresh(t, tt, false, notify)
	turns[0].Reply.Blocks[0].Text = "~~~bot-widget\nfixture\n~~~"
	checkRowRefresh(t, tt, true, notify)
	checkRowRefresh(t, tt, false, notify)
	session.MarkdownBlocks = map[string]func(*ui.Context, string, string) bool{"bot-widget": func(*ui.Context, string, string) bool {
		ui.Text("New renderer")
		return true
	}}
	checkRowRefresh(t, tt, true, notify)
}
