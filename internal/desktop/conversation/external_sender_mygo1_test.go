//go:build mygo1

package conversation

import (
	"image"
	"slices"
	"testing"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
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
	tester := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(st.Size(st.Fill)).Children(func() { View(c, state, "session", turns, session, still{}) })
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
	state.NotifySession("session")
	tester.Frame()
	if slices.Contains(tester.Texts(), "李") {
		t.Fatalf("initial remained after image loaded: %v", tester.Texts())
	}
}

func TestExternalSenderOmitsBlankNameWithoutExposingExternalID(t *testing.T) {
	opaque := "opaque-external-id-123"
	sender := &protocol.ConversationExternalSender{ExternalID: opaque, Name: "", Channel: "External IM"}
	state := New()
	turns := []Turn{{ID: "turn", User: "Hello", ExternalSender: sender, InputOnly: true}}
	tester := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(st.Size(st.Fill)).Children(func() { View(c, state, "session", turns, &Session{}, still{}) })
	}, 900, 800)
	tester.Frame()
	tester.Frame()
	texts := tester.Texts()
	if !slices.Contains(texts, "External IM") || !slices.Contains(texts, "Hello") {
		t.Fatalf("missing channel tag or message in %v", texts)
	}
	if slices.Contains(texts, opaque) || slices.Contains(texts, "o") {
		t.Fatalf("external ID should not be exposed when name is empty in %v", texts)
	}
}

func TestSystemParticipantRendersLocalizedTurn(t *testing.T) {
	sender := &protocol.ConversationExternalSender{
		ExternalID: "system:inbox:00000000-0000-0000-0000-000000000001:18",
		Name:       "Fallback Inbox",
		Channel:    "Tracker",
	}
	origin := &Marker{
		Label:       "Inbox",
		Locales:     map[string]string{"en": "Inbox", "zh-CN": "收件箱"},
		FallbackKey: "turn_origin_module",
	}
	turns := []Turn{{
		ID:             "turn",
		User:           "Please review @app issue #18",
		ExternalSender: sender,
		Origin:         origin,
		Files:          []File{{ID: "f1", Path: "trace.txt", Size: 120}},
		InputOnly:      true,
	}}
	for _, tc := range []struct {
		locale string
		want   string
	}{
		{"en", "Inbox"},
		{"zh-CN", "收件箱"},
	} {
		state := New()
		tester := ui.NewTester(func() {
			c := ui.Current()
			theme.Apply(c, "", theme.Light)
			ui.Column().Style(st.Size(st.Fill)).Children(func() { View(c, state, "session", turns, nil, still{}) })
		}, 900, 800)
		tester.SetLocale(tc.locale)
		tester.Frame()
		tester.Frame()
		for _, want := range []string{tc.want, "Tracker", "Please review @app issue #18", "trace.txt"} {
			if !slices.Contains(tester.Texts(), want) {
				t.Fatalf("locale %s: missing %q in %v", tc.locale, want, tester.Texts())
			}
		}
		if copyBtn, ok := tester.AccessByRole(ui.RoleButton, i18n.In(tc.locale, "message_copy")); !ok {
			t.Fatalf("locale %s: missing copy button on system participant message", tc.locale)
		} else if copyBtn.Bounds.X > 200 {
			t.Fatalf("locale %s: system participant copy button is not left-aligned (X=%v)", tc.locale, copyBtn.Bounds.X)
		}
	}

	// When Origin carries no explicit label/locales, ExternalSender.Name takes
	// precedence over the generic FallbackKey.
	fallbackTurns := []Turn{{
		ID:             "turn-fallback",
		User:           "Fallback sender body",
		ExternalSender: sender,
		Origin:         &Marker{FallbackKey: "turn_origin_module"},
		InputOnly:      true,
	}}
	state := New()
	tester := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(st.Size(st.Fill)).Children(func() { View(c, state, "session", fallbackTurns, nil, still{}) })
	}, 900, 800)
	tester.SetLocale("en")
	tester.Frame()
	tester.Frame()
	if !slices.Contains(tester.Texts(), "Fallback Inbox") {
		t.Fatalf("expected ExternalSender.Name fallback, got %v", tester.Texts())
	}
}
