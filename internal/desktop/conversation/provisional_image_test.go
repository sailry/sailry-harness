package conversation

import (
	"image"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

type openingImageFeed struct {
	movingFeed
	source string
}

func (f *openingImageFeed) TranscriptImageSource(id string) any {
	if f.source == "" {
		return nil
	}
	return f.source + id
}

func TestOpeningHistoryRetainsTableAndImages(t *testing.T) {
	bitmap := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 32, 24)))
	defer bitmap.ReleasePixels()
	var loads, releases int
	var ready *ui.Signal[bool]
	s, feed := New(), &openingImageFeed{source: "first"}
	session := &Session{Connection: Offline, ResolveImage: func(_ string, im Image) Image {
		if !im.ThumbnailFactsOnly() {
			loads++
			ui.OnCleanup(func() { releases++ })
			if ready.Get() {
				im.Source = bitmap
			}
		}
		return im
	}}
	turns := []Turn{reviewTurn()}
	turns[0].Images = []Image{{ID: "input", Name: "Input image", Width: 32, Height: 24}}
	r := &turns[0].Reply
	r.Blocks = append(r.Blocks, Block{Kind: ImagesBlock, Images: []Image{{ID: "plot", Name: "Plot", Width: 32, Height: 24}}})
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ready = ui.NewSignal(false)
		View(c, s, "chat", turns, session, feed)
	}, 1080, 1340, "en")
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	tt.Frame()
	if loads-releases < 2 || !tt.HasText("Passed") {
		t.Fatalf("table and images were not mounted: loads=%d releases=%d texts=%q", loads, releases, tt.Texts())
	}
	before := loads
	checkRowRefresh(t, tt, false, func() { ready.Set(true) })
	if loads < before+2 {
		t.Fatal("visible thumbnails stopped observing loaded pixels")
	}
	before = loads
	update := func() { s.UpdateSession("chat", turns, session, feed) }
	for range 4 {
		turns[0].Images = slices.Clone(turns[0].Images)
		r.Blocks = slices.Clone(r.Blocks)
		checkRowRefresh(t, tt, false, update)
		checkRowRefresh(t, tt, false, func() { s.NotifySession("chat") })
	}
	if loads != before {
		t.Fatal("reloaded unchanged provisional thumbnails")
	}
	feed.source = "second"
	oldResolve, refreshed := session.ResolveImage, false
	session.ResolveImage = func(id string, im Image) Image {
		refreshed = true
		return oldResolve(id, im)
	}
	checkRowRefresh(t, tt, true, update)
	if !refreshed {
		t.Fatal("stale resolver after source change")
	}
	turns[0].Images[0].Name = "New input"
	checkRowRefresh(t, tt, true, update)
	if _, ok := tt.AccessByRole(ui.RoleButton, "New input"); !ok {
		t.Fatal("stale input image")
	}
	session.Connection = Connected
	feed.generation = 1
	checkRowRefresh(t, tt, false, update)
	feed.revision = 1
	checkRowRefresh(t, tt, false, update)
	feed.generation++
	checkRowRefresh(t, tt, false, update)
	feed.revision++
	checkRowRefresh(t, tt, true, update)
	feed.generation, feed.revision, feed.source = 0, 0, ""
	checkRowRefresh(t, tt, true, update)
	checkRowRefresh(t, tt, true, update)
}
