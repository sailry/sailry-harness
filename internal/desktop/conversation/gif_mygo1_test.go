//go:build mygo1

package conversation_test

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

func TestMarkdownGIFPlaysInTranscriptAndViewer(t *testing.T) {
	var buf bytes.Buffer
	g := gif.GIF{}
	for _, col := range []color.Color{color.Black, color.White} {
		g.Image = append(g.Image, image.NewPaletted(image.Rect(0, 0, 128, 64), color.Palette{col}))
		g.Delay = append(g.Delay, 10)
	}
	if err := gif.EncodeAll(&buf, &g); err != nil {
		t.Fatal(err)
	}
	checkMarkdownGIF(t, buf.Bytes())
}

func checkMarkdownGIF(t *testing.T, data []byte) {
	dec, err := ui.NewGIFDecoder(data)
	if err != nil {
		t.Fatal(err)
	}
	player, err := ui.NewVideoPlayer(dec)
	if err != nil {
		t.Fatal(err)
	}
	defer player.Close()
	player.SetLoop(true)
	poster, err := ui.DecodeBitmapScaled(data, 480)
	if err != nil {
		t.Fatal(err)
	}
	const name = "animation.gif"
	decoded := 0
	sess := &conversation.Session{
		Embed: func(_, _, _, _ string, _ bool) (conversation.Embed, bool) {
			return conversation.Embed{Image: &conversation.Image{ID: "animation", Name: name}}, true
		},
		ResolveImage: func(_ string, im conversation.Image) conversation.Image {
			im.Width, im.Height = poster.Size()
			im.OriginalRevision = "original"
			if !im.ThumbnailFactsOnly() {
				decoded++
				im.Source, im.Animation = poster, player
			}
			return im
		},
		ResolveViewerImage: func(_ string, _ conversation.Image) ui.ImageSource {
			t.Error("viewer fetched a second copy")
			return poster
		},
	}
	turns := []conversation.Turn{answered("t", "Show animation", "![animation](animation.gif)")}
	tt := sentTester(&turns, sess)
	tt.SetFocused(false)
	check := func(where string, rect ui.Rect) {
		t.Helper()
		before := sentPixels(tt, rect)
		for range 12 {
			tt.Advance(50 * time.Millisecond)
			tt.Frame()
			if !bytes.Equal(before, sentPixels(tt, rect)) {
				return
			}
		}
		t.Fatalf("%s did not animate (position %s)", where, player.Position())
	}
	check("chat", sentTile(t, tt, name))
	if decoded == 0 {
		t.Fatal("the loading cover moved but no GIF frame was resolved")
	}
	tt.SetFocused(true)
	if err := tt.Click(name); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	if !tt.HasText("100%") {
		t.Fatalf("viewer did not open: %q", tt.Texts())
	}
	w, h := player.Size()
	fw, fh := kit.FitImage(float32(w), float32(h), sentWidth, sentHeight)
	check("viewer", ui.Rect{X: (sentWidth - fw) / 2, Y: (sentHeight - fh) / 2, W: fw, H: fh})
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	check("reopened chat", sentTile(t, tt, name))
}
