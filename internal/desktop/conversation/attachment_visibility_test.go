package conversation

import (
	"image"
	"slices"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/markdown"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestConversationImagesTrackVisibleSources(t *testing.T) {
	bitmap := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 120, 60)))
	defer bitmap.ReleasePixels()
	ready := ui.NewSignal(false)
	mounted := ui.NewSignal(true)
	readers := map[string]int{}
	state := New()
	state.renderSession = "chat"
	state.resolveImage = func(session string, im Image) Image {
		if session != "chat" {
			t.Fatalf("resolved image in wrong session %q", session)
		}
		readers[im.ID]++
		ui.OnCleanup(func() { readers[im.ID]-- })
		if ready.Get() {
			im.Source = bitmap
		}
		return im
	}
	state.Embed = func(_, _, _ string, _ bool) (Embed, bool) {
		return Embed{Image: &Image{ID: "hero"}}, true
	}
	session := &Session{ResolveImage: state.resolveImage, Embed: func(_, _, _, _ string, _ bool) (Embed, bool) {
		return Embed{Image: &Image{ID: "avatar"}}, true
	}}
	turn := &Turn{ID: "turn", ExternalSender: &protocol.ConversationExternalSender{Name: "Alice", AvatarURL: "https://example.org/avatar"}}
	file := File{ID: "doc", Path: "report.html", Document: true, Image: &Image{ID: "preview"}}
	actions := &previewCardActions{}
	var options markdown.Options
	state.bindDataCards(&options)
	const source = "```card\n" + `{"title":"Photo","image":"https://example.org/photo","image_alt":"Photo detail"}` + "\n```\n"
	builds := 0
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Show(mounted.Get, func() {
			builds++
			ui.Column().Style(style.Size(style.Fill)).Children(func() {
				externalSender(c, "chat", session, turn)
				ui.Dynamic(func() { state.fileCard(c, "file", file, actions) })
				kit.Markdown(c, source, kit.MarkdownProps{Variant: kit.Chat, Options: &options})
			})
		})
	}, 600, 900, "en")
	defer tt.Close()
	frame := func() { tt.Frame(); tt.Frame() }
	checkReaders := func(want int) {
		t.Helper()
		for _, id := range []string{"preview", "hero", "avatar"} {
			if readers[id] != want {
				t.Fatalf("%s readers = %d, want %d", id, readers[id], want)
			}
		}
	}
	frame()
	checkReaders(1)
	if !slices.Contains(tt.Texts(), "A") {
		t.Fatal("missing avatar fallback")
	}
	state.renderSession = "other"
	ready.Set(true)
	frame()
	checkReaders(1)
	if builds != 1 || slices.Contains(tt.Texts(), "A") {
		t.Fatal("avatar did not update locally")
	}
	var preview, hero bool
	for _, node := range tt.AccessAll() {
		if node.Role == ui.RoleButton {
			preview = preview || node.Name == i18n.In("en", "artifact_open") && node.Bounds.H > 100
			hero = hero || node.Name == "Photo detail"
		}
	}
	if !preview || !hero {
		t.Fatalf("missing openable pictures: preview=%t hero=%t", preview, hero)
	}
	mounted.Set(false)
	frame()
	checkReaders(0)
	ready.Set(false)
	frame()
	checkReaders(0)
}

func TestInputThumbnailsFollowReplacementResolver(t *testing.T) {
	s := New()
	turns := []Turn{{ID: "input", InputOnly: true, User: "Attachment", Images: []Image{{ID: "image", Name: "First"}}}}
	resolve := func(missing bool) *Session {
		return &Session{ResolveImage: func(_ string, im Image) Image {
			im.Missing = missing
			return im
		}}
	}
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		View(c, s, "chat", turns, resolve(false), still{})
	}, 800, 800, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	for _, missing := range []bool{true, false} {
		checkRowRefresh(t, tt, false, func() { s.UpdateSession("chat", turns, resolve(missing), still{}) })
		if tt.HasText(i18n.In("en", "chat_image_missing")) != missing {
			t.Fatal("the tile retained a previous resolver")
		}
	}
	turns[0].Images[0].Name = "Second"
	checkRowRefresh(t, tt, true, func() { s.UpdateSession("chat", turns, resolve(false), still{}) })
	if _, ok := tt.AccessByRole(ui.RoleButton, "Second"); !ok {
		t.Fatal("new descriptor did not reach the tile")
	}
}

func TestImageMembershipUpdatesWithoutRemountingMessage(t *testing.T) {
	for _, direct := range []bool{false, true} {
		name := "transcript"
		if direct {
			name = "gallery"
		}
		t.Run(name, func(t *testing.T) {
			picture := Image{ID: "plot", Name: "Plot", Width: 80, Height: 40}
			gone := ui.NewSignal(false)
			width := ui.NewSignal(80)
			s := New()
			s.resolveImage = func(_ string, im Image) Image {
				im.Missing = gone.Get()
				im.Width = width.Get()
				return im
			}
			session := &Session{ResolveImage: s.resolveImage}
			turns := []Turn{{ID: "review", User: "Check this chart", Images: []Image{picture}}}
			tt := uitest.Fast(func(c *ui.Context) {
				theme.Apply(c, "", theme.Light)
				if direct {
					s.thumbnails(c, "gallery", []Image{picture}, false)
				} else {
					View(c, s, "chat", turns, session, still{})
				}
			}, 800, 800, "en")
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			tt.Frame()
			tt.Frame()
			before := len(tt.Remakes())
			width.Set(70)
			tt.Frame()
			for _, rec := range tt.Remakes()[before:] {
				if rec.Remade() {
					t.Fatalf("resizing picture remounted the tile: %+v", rec)
				}
			}
			label := i18n.In("en", "chat_image_missing")
			checkRowRefresh(t, tt, false, func() { gone.Set(true) })
			if !tt.HasText(label) {
				t.Fatalf("missing state was not applied: %q", tt.Texts())
			}
			checkRowRefresh(t, tt, false, func() { gone.Set(false) })
			if _, ok := tt.AccessByRole(ui.RoleButton, "Plot"); !ok || tt.HasText(label) {
				t.Fatalf("restored image is missing: %q", tt.Texts())
			}
		})
	}
}
