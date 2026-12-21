package conversation

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"testing"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestRunningReplyShowsImagesBeforeAnswer(t *testing.T) {
	for _, dest := range []string{"sailry-image:render/0", "art/preview.png"} {
		t.Run(dest, func(t *testing.T) {
			const label = "Concept preview"
			const question = "Which design?"
			pixels := image.NewRGBA(image.Rect(0, 0, 160, 100))
			ink := color.RGBA{R: 37, G: 184, B: 119, A: 255}
			draw.Draw(pixels, pixels.Bounds(), image.NewUniform(ink), image.Point{}, draw.Src)
			bitmap := ui.NewBitmap(pixels)
			defer bitmap.ReleasePixels()
			ready := ui.NewSignal(false)
			s := New()
			sess := &Session{}
			sess.Embed = func(id, turn, target, alt string, picture bool) (Embed, bool) {
				if id != "session" || turn != "origin" || !picture || target != dest || alt != label {
					t.Fatalf("unexpected running embed: %q %q %q %q %t", id, turn, target, alt, picture)
				}
				return Embed{Image: &Image{ID: dest, Name: alt, Width: 160, Height: 100}}, true
			}
			sess.ResolveImage = func(id string, im Image) Image {
				if id != "session" || im.ID != dest {
					t.Fatalf("wrong image owner: %q %q", id, im.ID)
				}
				if !im.ThumbnailFactsOnly() && ready.Get() {
					im.Source = bitmap
				}
				return im
			}
			original := image.NewRGBA(image.Rect(0, 0, 320, 200))
			draw.Draw(original, original.Bounds(), image.White, image.Point{}, draw.Src)
			full := ui.NewBitmap(original)
			defer full.ReleasePixels()
			sess.ResolveViewerImage = func(id string, im Image) ui.ImageSource {
				if id != "session" || im.ID != dest {
					t.Fatalf("wrong original: %q %q", id, im.ID)
				}
				return full
			}
			text := Block{Kind: TextBlock, SourceTurn: "origin", Text: "[Notes](notes.md)\n\n![" + label + "](" + dest + ")"}
			ask := Block{Kind: QuestionBlock, Question: &Question{CallID: "pick", Prompt: question, State: QuestionPending}}
			turns := []Turn{{ID: "turn", User: "Show the preview", Reply: Reply{Status: Running, Phase: WaitingUser, Blocks: []Block{text, ask}}}}
			actions := &still{}
			tt := ui.NewTesterWith(func() {
				c := ui.Current()
				theme.Apply(c, "", theme.Dark)
				View(c, s, "session", turns, sess, actions)
			}, 850, 720, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
			defer tt.Close()
			tt.Frame()
			if !tt.HasText(question) || !tt.HasText("Notes") {
				t.Fatalf("missing pending question or notes: %q", tt.Texts())
			}
			check := func() {
				t.Helper()
				tt.Frame()
				tt.Frame()
				item, ok := tt.AccessByRole(ui.RoleButton, label)
				b := item.Bounds
				if !ok || b.W < 100 || b.H < 60 || tt.Image().RGBAAt(int(b.X+b.W/2), int(b.Y+b.H/2)) != ink {
					t.Fatalf("missing preview pixels during phase %v: %v %q", turns[0].Reply.Phase, b, tt.Texts())
				}
			}
			// The download finishes while the question is still pending. No
			// new message, answer, or terminal status should be necessary.
			ready.Set(true)
			check()
			if !tt.HasText(question) {
				t.Fatal("loading the preview hid the pending question")
			}
			tile, _ := tt.AccessNamed(label)
			b := tile.Bounds
			tt.ClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
			tt.Frame()
			if !s.viewOf("session").IsOpen() {
				t.Fatal("preview did not open in its session")
			}
			if !tt.HasText("100%") || tt.Image().RGBAAt(425, 360) != (color.RGBA{255, 255, 255, 255}) {
				t.Fatalf("viewer did not display the original: %v %q", tt.Image().RGBAAt(425, 360), tt.Texts())
			}
			tt.Key(0, ui.KeyEscape)
			tt.Frame()
			if s.viewOf("session").IsOpen() || !tt.HasText(question) {
				t.Fatal("closing the preview did not return to the question")
			}
			tool := Block{Kind: ToolsBlock, Calls: []Call{{ID: "inspect", Name: "read_file", Label: "Inspect"}}}
			turns[0].Reply.Blocks = []Block{text, ask, tool}
			s.UpdateSession("session", turns, sess, actions)
			check()
			for _, phase := range []Phase{ExecutingTool, Generating} {
				turns[0].Reply.Phase = phase
				turns[0].Reply.Blocks = []Block{text}
				s.UpdateSession("session", turns, sess, actions)
				check()
			}
			if len(tt.DisposedMemos())+len(tt.Untracked())+len(tt.StoreWrites())+len(tt.OwnedWrites())+len(tt.StaticEffects()) != 0 {
				t.Fatalf("image diagnostics: %v %v %v %v %v", tt.DisposedMemos(), tt.Untracked(), tt.StoreWrites(), tt.OwnedWrites(), tt.StaticEffects())
			}
		})
	}
}

func TestDockedStreamResolvesCompleteImageInItsOwnSlot(t *testing.T) {
	s := New()
	const prefix = "Draft\n\n![Sketch](sailry-image:paint/"
	turns := []Turn{{ID: "turn", Reply: Reply{Status: Running, Phase: Generating, Blocks: []Block{{Text: prefix}}}}}
	var reads, embeds, originals int
	bitmap := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 64, 64)))
	defer bitmap.ReleasePixels()
	owner := &Session{
		Embed: func(_, _, dest, _ string, picture bool) (Embed, bool) {
			embeds++
			if !picture || dest != "sailry-image:paint/0" {
				t.Fatalf("resolved an incomplete image: %q", dest)
			}
			return Embed{Image: &Image{ID: "picture", Name: "Sketch"}}, true
		},
		ResolveImage: func(_ string, im Image) Image {
			if !im.ThumbnailFactsOnly() {
				reads++
				im.Source = bitmap
			}
			return im
		},
		ResolveViewerImage: func(id string, im Image) ui.ImageSource {
			if id != "shared" || im.ID != "picture" {
				t.Fatalf("wrong image in viewer: %q %q", id, im.ID)
			}
			originals++
			return bitmap
		},
	}
	other := &Session{ResolveImage: func(_ string, im Image) Image {
		t.Fatal("image was requested from the adjacent transcript")
		return im
	}}
	actions := &still{}
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		ui.Row().Style(st.Size(st.Fill)).Children(func() {
			ui.Column().Style(st.Width(480), st.Height(st.Fill)).Children(func() {
				View(c, s, "shared", []Turn{{ID: "other", InputOnly: true, User: "Other pane"}}, other, actions)
			})
			ui.Column().Style(st.Width(480), st.Height(st.Fill)).Children(func() {
				DockedSlot(c, s, "panel", "shared", turns, owner, actions, func() {})
			})
		})
	}, 960, 720, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	defer tt.Close()
	tt.Frame()
	if embeds != 0 || reads != 0 {
		t.Fatal("partial Markdown started an image read")
	}
	turns[0].Reply.Blocks[0].Text += "0)\n\nAfter"
	s.UpdateSlot("panel", "shared", turns, owner, actions)
	tt.Frame()
	tt.Frame()
	if reads == 0 || !tt.HasText("After") {
		t.Fatalf("completed image did not load while streaming: embeds=%d reads=%d %q", embeds, reads, tt.Texts())
	}
	// The other pane refreshed last but must not own this tile's gallery.
	s.UpdateSession("shared", []Turn{{ID: "other", InputOnly: true, User: "Updated pane"}}, other, actions)
	tt.Frame()
	if err := tt.Click("Sketch"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if originals == 0 || !tt.HasText("100%") {
		t.Fatalf("the embedded slot did not open its original: %q", tt.Texts())
	}
	turns[0].Reply.Phase = WaitingUser
	turns[0].Reply.Blocks[0].Text += " more text"
	s.UpdateSlot("panel", "shared", turns, owner, actions)
	tt.Frame()
	if !tt.HasText("100%") {
		t.Fatal("streaming dismissed the original")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if tt.HasText("100%") || !tt.HasText("After more text") {
		t.Fatalf("did not return to the updated transcript: %q", tt.Texts())
	}
}

func TestStreamingReplyImagePlaceholder(t *testing.T) {
	s := New()
	text := "![Pending media](photo.gif) ![Second](other.png)"
	src := ui.NewSignal(text)
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Dark)
		row := ui.Column().Style(st.Size(st.Fill))
		row.Children(func() {
			s.replyMarkdownStream(c, row, "turn", src.Get, func() bool { return true }, func() replyEmbeds { return noEmbeds })
		})
	}, 600, 360, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	tt.Frame()
	for _, label := range []string{"Pending media", "Second"} {
		n, ok := tt.AccessByRole(ui.RoleImage, label)
		if !ok || n.Bounds.W != replyTileSize(2) || n.Bounds.H != replyTileSize(2) {
			t.Errorf("expected a named tile without visible alt text for %q, got %+v", label, n.Bounds)
		}
	}

	first := bytes.Clone(tt.Image().Pix)
	src.Set("![New label](photo.gif) ![Changed](other.png)")
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleImage, "New label"); !ok || !bytes.Equal(first, tt.Image().Pix) {
		t.Errorf("alternative text should change the accessible name only: renamed=%v samePixels=%v", ok, bytes.Equal(first, tt.Image().Pix))
	}
}
