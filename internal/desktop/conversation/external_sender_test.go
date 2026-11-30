package conversation

import (
	"image"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestExternalSenderShowsNicknameChannelAndAvatarFallback(t *testing.T) {
	sender := &protocol.ConversationExternalSender{ExternalID: "sender-12", Name: "李明", Channel: "Feishu", AvatarURL: "https://images.example/avatar"}
	var loaded bool
	var requested int
	session := &Session{Embed: func(scope, turn, url, label string, image bool) (Embed, bool) {
		if scope != "session" || turn != "turn" || url != sender.AvatarURL || label != sender.Name || !image {
			t.Fatalf("unexpected avatar request %q %q %q %q", scope, turn, url, label)
		}
		requested++
		if loaded {
			return Embed{Image: &Image{ID: "avatar"}}, true
		}
		return Embed{}, true
	}}
	state := New()
	bitmap := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 24, 24)))
	session.ResolveImage = func(_ string, im Image) Image {
		if im.ID != "avatar" {
			t.Fatal("unexpected avatar image")
		}
		im.Source = bitmap
		return im
	}
	turns := []Turn{{ID: "turn", User: "Hello", ExternalSender: sender, InputOnly: true}}
	tester := ui.NewTester(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Column(c).Fill().Children(func() { View(c, state, "session", turns, session, still{}) })
	}, 900, 800)
	tester.Frame()
	tester.Frame()
	for _, want := range []string{"李", "李明", "Feishu", "Hello"} {
		if !slices.Contains(tester.Texts(), want) {
			t.Fatalf("missing %q in %v", want, tester.Texts())
		}
	}
	if requested == 0 {
		t.Fatal("avatar was not requested")
	}
	loaded = true
	tester.Frame()
	if slices.Contains(tester.Texts(), "李") {
		t.Fatalf("initial remained after image loaded: %v", tester.Texts())
	}
}

func TestExternalSenderHidesOpaqueWeChatID(t *testing.T) {
	opaque := "o9cq806gFj0v6Zceglr5GjqVPLyg@im.wechat"
	for _, sender := range []*protocol.ConversationExternalSender{
		{ExternalID: opaque, Name: opaque, Channel: "WeChat (ClawBot)"},
		{ExternalID: opaque, Name: "", Channel: "WeChat (ClawBot)"},
	} {
		state := New()
		turns := []Turn{{ID: "turn", User: "Hello", ExternalSender: sender, InputOnly: true}}
		tester := ui.NewTester(func(c *ui.Context) {
			theme.Apply(c, "", theme.Light)
			ui.Column(c).Fill().Children(func() { View(c, state, "session", turns, &Session{}, still{}) })
		}, 900, 800)
		tester.Frame()
		tester.Frame()
		texts := tester.Texts()
		if !slices.Contains(texts, "WeChat (ClawBot)") || !slices.Contains(texts, "Hello") {
			t.Fatalf("missing channel tag or message in %v", texts)
		}
		if slices.Contains(texts, opaque) || slices.Contains(texts, "o") {
			t.Fatalf("opaque WeChat ID should be hidden in %v", texts)
		}
	}
}
