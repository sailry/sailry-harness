package botdesktop

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
	bot "github.com/sailry/sailry-harness/modules/bot/service"
)

const askFixture = `{"question":"Pick a plan","options":["Alpha","Beta"]}`

func askTestApp(t *testing.T) *shell.App {
	t.Helper()
	a := shell.Assemble(Register(), Register(WithAssociationNamespace("custom-product")))
	a.RegisterMarkdownBlock("probe", func(*ui.Context, protocol.NodeID, string) bool { return true })
	app := shell.NewLiveWithAssembly(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, a)
	if app.ReplyBlocks()["sailry-ask"] == nil || app.MarkdownBlock("sailry-ask") == nil {
		t.Fatal("missing reply block or read-only fallback")
	}
	if app.ReplyBlocks()["probe"] != nil || app.MarkdownBlock("probe") == nil {
		t.Fatal("unrelated markdown registration changed")
	}
	return app
}

func TestReadOnlyAskBlockDisplaysWithoutActions(t *testing.T) {
	app := askTestApp(t)
	readOnly := app.MarkdownBlock("sailry-ask")
	tt := ui.NewTester(func() {
		c := ui.Current()
		i18n.Bind(c, i18n.New(Locales))
		if readOnly(c, protocol.NodeID{1}, "invalid") || !readOnly(c, protocol.NodeID{1}, askFixture) {
			t.Fatal("invalid code should fall back and valid questions should render")
		}
	}, 520, 420)
	t.Cleanup(tt.Close)
	defer uitest.CheckSignals(t, tt)
	tt.SetLocale("en")
	tt.Frame()
	if !tt.HasText("Pick a plan") {
		t.Fatalf("missing read-only question: %q", tt.Texts())
	}
	for _, name := range []string{"Alpha", "Beta", "Other", "Confirm", "Cancel"} {
		button, ok := tt.AccessByRole(ui.RoleButton, name)
		if !ok || !button.Disabled {
			t.Fatalf("expected disabled %q: %+v", name, button)
		}
		tt.ClickAt(button.Bounds.Center())
	}
	tt.Frame()
	if _, found := tt.AccessByRole(ui.RoleTextField, "Enter your reply"); found || !tt.HasText("Beta") {
		t.Fatal("read-only question accepted edits")
	}
}

func TestDefaultAssistantAskWaitsForSettlementAndAllowsRetry(t *testing.T) {
	render := askTestApp(t).ReplyBlocks()["sailry-ask"]
	var callbacks []func(bool)
	tt := ui.NewTester(func() {
		c := ui.Current()
		i18n.Bind(c, i18n.New(Locales))
		if !render(c, askFixture, func(text string, settled func(bool)) bool {
			if text != "Alpha" || settled == nil {
				t.Fatalf("unexpected answer %q or missing settlement", text)
			}
			callbacks = append(callbacks, settled)
			return true
		}) {
			t.Fatal("missing default assistant question")
		}
	}, 520, 520)
	t.Cleanup(tt.Close)
	defer uitest.CheckSignals(t, tt)
	tt.SetLocale("en")
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click("Alpha")
	click("Confirm")
	if len(callbacks) != 1 {
		t.Fatalf("sent %d answers", len(callbacks))
	}
	for _, name := range []string{"Confirm", "Cancel", "Beta", "Other"} {
		control, ok := tt.AccessByRole(ui.RoleButton, name)
		if !ok || !control.Disabled {
			t.Fatalf("pending %q: %+v", name, control)
		}
		tt.ClickAt(control.Bounds.Center())
	}
	if len(callbacks) != 1 || tt.HasText("Selected: Alpha") {
		t.Fatal("pending answer duplicated or shown as delivered")
	}
	callbacks[0](false)
	tt.Frame()
	if b, ok := tt.AccessByRole(ui.RoleButton, "Alpha"); !ok || b.Disabled || !b.Selected {
		t.Fatalf("failure did not restore the selection: %+v", b)
	}
	click("Confirm")
	if len(callbacks) != 2 {
		t.Fatalf("retry sent %d total answers", len(callbacks))
	}
	callbacks[0](true)
	tt.Frame()
	if b, ok := tt.AccessByRole(ui.RoleButton, "Confirm"); !ok || !b.Disabled {
		t.Fatal("an obsolete completion settled the retry")
	}
	callbacks[1](true)
	tt.Frame()
	if !tt.HasText("Selected: Alpha") || tt.HasText("Beta") {
		t.Fatalf("successful answer not resolved: %q", tt.Texts())
	}
}

func TestAskRejectedSendKeepsCustomDraft(t *testing.T) {
	render := askTestApp(t).ReplyBlocks()["sailry-ask"]
	var attempted string
	tt := ui.NewTester(func() {
		c := ui.Current()
		i18n.Bind(c, i18n.New(Locales))
		render(c, askFixture, func(text string, _ func(bool)) bool {
			attempted = text
			return false
		})
	}, 520, 520)
	t.Cleanup(tt.Close)
	defer uitest.CheckSignals(t, tt)
	tt.SetLocale("en")
	tt.Frame()
	if err := tt.Click("Other"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	field, ok := tt.AccessByRole(ui.RoleTextField, "Enter your reply")
	if !ok {
		t.Fatal("missing custom reply field")
	}
	tt.ClickAt(field.Bounds.Center())
	tt.Type("Try again")
	tt.Frame()
	if err := tt.Click("Confirm"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	field, ok = tt.AccessByRole(ui.RoleTextField, "Enter your reply")
	if !ok || field.Disabled || field.Value != "Try again" || attempted != field.Value {
		t.Fatalf("rejected send lost custom answer: attempted=%q field=%+v", attempted, field)
	}
	if b, ok := tt.AccessByRole(ui.RoleButton, "Confirm"); !ok || b.Disabled {
		t.Fatal("rejected send did not allow retry")
	}
}

func TestAskIgnoresSettlementAfterUnmount(t *testing.T) {
	render := askTestApp(t).ReplyBlocks()["sailry-ask"]
	version := ui.NewSignal(0)
	var settle func(bool)
	tt := ui.NewTester(func() {
		c := ui.Current()
		i18n.Bind(c, i18n.New(Locales))
		ui.DynamicOn(version.Get, func(int) {
			render(c, askFixture, func(_ string, done func(bool)) bool {
				settle = done
				return true
			})
		})
	}, 520, 420)
	t.Cleanup(tt.Close)
	defer uitest.CheckSignals(t, tt)
	tt.SetLocale("en")
	tt.Frame()
	for _, label := range []string{"Alpha", "Confirm"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	if settle == nil {
		t.Fatal("missing settlement")
	}
	version.Set(1)
	tt.Frame()
	settle(false)
	tt.Frame()
	if tt.HasText("Unable to send reply to this Bot right now") || tt.HasText("Selected: Alpha") || !tt.HasText("Beta") {
		t.Fatalf("obsolete send changed the replacement question: %q", tt.Texts())
	}
}

func TestBotAskMarkdownBlockRoutesToOwningWindow(t *testing.T) {
	node := protocol.NodeID{9}
	sid := protocol.NewSessionID()
	role := protocol.RoleProfile{ID: protocol.NewRoleID(), Name: "Alpha", Model: &protocol.RoleModel{Model: "provider/model"}}
	other := protocol.RoleProfile{ID: protocol.NewRoleID(), Name: "Beta"}
	key, otherKey := "role:"+role.ID.String(), "role:"+other.ID.String()
	original := protocol.Session{
		ID: sid, CreationOrder: 1,
		Association: &protocol.ConversationAssociation{Namespace: bot.DefaultAssociationNamespace, Kind: bot.BotDeskAssociation, ID: role.ID.String()},
		Roles:       protocol.RoleSnapshot{Profiles: []protocol.RoleProfile{role}},
	}
	for _, tc := range []struct {
		name           string
		pane, wantSend bool
	}{
		{"same node and session", false, true},
		{"contact changed", false, false},
		{"contact no longer ready", false, false},
		{"split no longer ready", true, false},
		{"split retains its own contact", true, true},
		{"session changed", false, false},
		{"archived", false, false},
		{"ambiguous session", false, false},
		{"newer discussion", false, false},
		{"wrong node", false, false},
		{"mount closed", false, false},
		{"window closed", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snap := &protocol.Snapshot{Node: node, Roles: []protocol.RoleProfile{role, other}, Sessions: []protocol.Session{original}}
			selected := sid
			var sent []string
			makeWindow := func(window string) (*controller, viewapi.Conversation, func(*ui.Context, string, string) bool) {
				var render func(*ui.Context, string, string) bool
				services := viewapi.Services{
					Node: node, Connected: func() bool { return true },
					Snapshot: func(protocol.NodeID) (*protocol.Snapshot, bool) { return snap, true },
					MountConversation: func(spec viewapi.ConversationSpec) viewapi.Conversation {
						render = spec.MarkdownBlocks["sailry-ask"]
						return viewapi.Conversation{
							Render: func(*ui.Context) {}, Close: func() {},
							SelectedSession: func() protocol.SessionID { return selected },
							SendMessage: func(req viewapi.SendMessageRequest) bool {
								sent = append(sent, window+":"+req.Text)
								if req.OnSettled == nil {
									t.Fatal("missing send settlement callback")
								}
								req.OnSettled(true)
								return true
							},
						}
					},
				}
				p := newController(t.Context(), services, func() bool { return true }, defaultConfig(), nil)
				t.Cleanup(p.close)
				p.sync()
				p.selectedKey = key
				ct := p.contactByKey[key]
				var conv viewapi.Conversation
				if tc.pane {
					conv = p.mountPaneConversation(encodeBotPaneID(node, key, sid), ct, sid)
				} else {
					conv = p.mountConversation(ct)
				}
				if render == nil {
					t.Fatal("missing ask renderer on conversation")
				}
				return p, conv, render
			}
			owner, conv, render := makeWindow("first")
			makeWindow("second")
			cat := i18n.New(Locales)
			tt := ui.NewTester(func() {
				c := ui.Current()
				i18n.Bind(c, cat)
				const code = `{"question":"Which?","options":["Choose"]}`
				if render(c, "", code) || !render(c, sid.String(), code) {
					t.Fatal("missing or invalid transcript identity")
				}
			}, 520, 420)
			t.Cleanup(tt.Close)
			defer uitest.CheckSignals(t, tt)
			tt.SetLocale("en")
			tt.Frame()
			if err := tt.Click("Choose"); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			confirm, ok := tt.AccessByRole(ui.RoleButton, "Confirm")
			if !ok || confirm.Disabled {
				t.Fatalf("expected enabled confirm button, got %+v", confirm)
			}
			// Change identity after layout but before dispatch. The handler must
			// guard the send even if a stale enabled button is still on screen.
			switch tc.name {
			case "contact no longer ready", "split no longer ready":
				meta := owner.roleDetails[key]
				meta.Model = ""
				owner.roleDetails[key] = meta
			case "contact changed", "split retains its own contact":
				owner.selectedKey = otherKey
			case "session changed":
				selected = protocol.NewSessionID()
			case "archived":
				snap.Sessions[0].Archived = true
			case "ambiguous session":
				snap.Sessions = append(snap.Sessions, original)
			case "newer discussion":
				next := original
				next.ID = protocol.NewSessionID()
				next.CreationOrder++
				snap.Sessions = append(snap.Sessions, next)
			case "wrong node":
				snap.Node = protocol.NodeID{1}
			case "mount closed":
				conv.Close()
			case "window closed":
				owner.close()
			}
			tt.ClickAt(confirm.Bounds.Center())
			tt.Frame()
			if tc.wantSend {
				if len(sent) != 1 || sent[0] != "first:Choose" {
					t.Fatalf("wrong window or answer: %v", sent)
				}
			} else if len(sent) != 0 {
				t.Fatalf("stale or ambiguous answer sent: %v", sent)
			}
		})
	}
}

func TestAskCardTracksLocaleWithoutLosingReply(t *testing.T) {
	render := askTestApp(t).ReplyBlocks()["sailry-ask"]
	cat := i18n.New(Locales)
	mounts := 0
	var callbacks []func(bool)
	const reply = "Try another plan"
	tt := uitest.Fast(func(c *ui.Context) {
		mounts++
		i18n.Bind(c, cat)
		render(c, askFixture, func(text string, settle func(bool)) bool {
			if text != reply {
				t.Fatalf("wrong draft: %q", text)
			}
			callbacks = append(callbacks, settle)
			return true
		})
	}, 520, 520, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	click := func(name string) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Frame()
	}
	switchTo := func(lang string, dark bool) {
		t.Helper()
		tt.SetLocale(lang)
		tt.SetDark(dark)
		tt.Frame()
		if mounts != 1 {
			t.Fatalf("switch to %s remounted the card %d times", lang, mounts)
		}
	}
	click("Alpha")
	switchTo("zh-CN", true)
	zh := func(key string) string { return cat.In("zh-CN", key) }
	if b, ok := tt.AccessByRole(ui.RoleButton, "Alpha"); !ok || !b.Selected || !tt.HasText(zh("bot_ask_title")) {
		t.Fatalf("missing selection or translated heading: %q", tt.Texts())
	}
	click(zh("bot_ask_other"))
	click(zh("bot_ask_other_placeholder"))
	tt.Type(reply)
	switchTo("en", false)
	label := cat.In("en", "bot_ask_other_placeholder")
	if field, ok := tt.AccessByRole(ui.RoleTextField, label); !ok || !tt.Focused(label) || field.Value != reply {
		t.Fatalf("custom reply lost focus or text: %+v, %q", field, tt.Texts())
	}
	click("Confirm")
	switchTo("zh-CN", true)
	if b, ok := tt.AccessByRole(ui.RoleButton, zh("bot_ask_confirm")); !ok || !b.Disabled || len(callbacks) != 1 {
		t.Fatalf("pending submission lost: %+v, callbacks=%d", b, len(callbacks))
	}
	callbacks[0](false)
	tt.Frame()
	if field, ok := tt.AccessByRole(ui.RoleTextField, zh("bot_ask_other_placeholder")); !ok || field.Disabled || field.Value != reply {
		t.Fatalf("failed submission lost the translated reply field: %+v", field)
	}
	click(zh("bot_ask_confirm"))
	if len(callbacks) != 2 {
		t.Fatalf("expected one retry, got %d attempts", len(callbacks))
	}
	callbacks[0](true)
	tt.Frame()
	if b, ok := tt.AccessByRole(ui.RoleButton, zh("bot_ask_confirm")); !ok || !b.Disabled {
		t.Fatal("old submission settled the retry")
	}
	callbacks[1](true)
	tt.Frame()
	if !tt.HasText(cat.In("zh-CN", "bot_ask_selected", "choice", reply)) {
		t.Fatalf("missing completed answer: %q", tt.Texts())
	}
	switchTo("en", false)
	if !tt.HasText(cat.In("en", "bot_ask_selected", "choice", reply)) || len(callbacks) != 2 {
		t.Fatalf("completed answer did not follow locale: %q", tt.Texts())
	}
}
