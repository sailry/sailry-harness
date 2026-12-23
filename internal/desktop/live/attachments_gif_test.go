package live

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"net/http"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
	"lukechampine.com/blake3"
)

func chatGIF(t testing.TB, repeats int) []byte {
	t.Helper()
	var buf bytes.Buffer
	g := gif.GIF{LoopCount: repeats}
	for _, c := range []color.Color{color.Black, color.White} {
		g.Image = append(g.Image, image.NewPaletted(image.Rect(0, 0, 640, 320), color.Palette{c}))
		g.Delay = append(g.Delay, 10)
	}
	if err := gif.EncodeAll(&buf, &g); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestGIFLayoutLimitsAndLoops(t *testing.T) {
	for loops, want := range map[int]int{-1: 0, 0: -1, 3: 3} {
		data := chatGIF(t, loops)
		if cost, got := gifLayout(data); cost == 0 || got != want {
			t.Fatalf("loops %d: cost %d, repeats %d", loops, cost, got)
		}
		for i := range data {
			if cost, _ := gifLayout(data[:i]); cost != 0 {
				t.Fatal("truncated GIF accepted")
			}
		}
		data[6], data[7] = 255, 255
		if cost, _ := gifLayout(data); cost != 0 {
			t.Fatal("oversized canvas accepted")
		}
	}
}

func TestConversationGIFLifetime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, source, settle := readRecoveryFixture(t)
		session, tree := protocol.SessionID{1}, protocol.WorktreeID{2}
		id := session.String()
		r.conversationSeen = map[protocol.SessionID]bool{session: true}
		source.image = chatGIF(t, 0)
		rev := fmt.Sprintf("%x", blake3.Sum256(source.image))
		reads := 0
		respond := source.handle
		source.handle = func(req protocol.Request) (link.Response, bool) {
			if req.Command.Kind != "download_file" {
				return respond(req)
			}
			in, _ := detail[protocol.CommandDownloadFilePayload](req.Command.Data)
			if in.ThumbnailEdge != 0 {
				t.Error("a static derivative loses the GIF frames")
			}
			reads++
			return link.Response{Output: protocol.Output{Kind: "file_download", Data: protocol.FileDownload{
				Stream: protocol.StreamID{3}, Worktree: tree, Path: in.Path, Revision: rev, Size: uint64(len(source.image)),
			}}}, true
		}
		r.attachments.remoteHTTP = remoteImageHTTPSClient(t, func(*http.Request) (*http.Response, error) {
			reads++
			return documentImageFixtureResponse("image/gif", source.image), nil
		})
		r.registerWorkspaceFile(id, "local", tree, "test.GIF", &rev)
		r.registerRemoteImage(id, "remote", remoteImageFixtureOrigin+"/image", "example")
		for _, key := range []string{"local", "remote"} {
			im := conversation.Image{ID: key}
			r.resolveConversationImage(id, im)
			settle()
			tile := r.resolveConversationImage(id, im)
			if tile.Animation == nil || !tile.Animation.Loop() || tile.Width != 480 || tile.Height != 240 || tile.OriginalRevision != rev {
				t.Fatalf("%s tile: %+v", key, tile)
			}
			if w, h := tile.Animation.Size(); w != 640 || h != 320 {
				t.Fatalf("player size %dx%d", w, h)
			}
			if next := r.resolveConversationImage(id, im); next.Animation != tile.Animation {
				t.Fatal("visible image restarted")
			}
			r.pruneAttachmentImages()
			r.pruneAttachmentImages()
			if tile.Animation.Playing() || r.retainedThumbnailPixels() != 0 || !r.attachments.gifBudget.TryAcquire(gifWindowBudget) {
				t.Fatal("offscreen player or budget retained")
			}
			r.attachments.gifBudget.Release(gifWindowBudget)
		}
		if reads != 2 {
			t.Fatalf("read GIF %d times", reads)
		}
	})
}

func TestGIFBudgetAndFinitePlayback(t *testing.T) {
	r := &Runtime{ctx: t.Context()}
	r.initAttachments()
	defer r.closeAttachments()
	data := chatGIF(t, 1)
	thumb, err := thumbnailStill.decodeThumbnail(data, "rev", false)
	if err != nil {
		t.Fatal(err)
	}
	defer r.attachments.releaseThumbnail(thumb)
	budget := r.attachments.gifBudget
	if !budget.TryAcquire(gifWindowBudget) {
		t.Fatal("unexpected initial GIF reservation")
	}
	r.attachments.animateGIF(t.Context(), thumb, data)
	if thumb.player != nil || thumb.source() == nil {
		t.Fatal("budget fallback must preserve the original poster")
	}
	budget.Release(gifWindowBudget)
	r.attachments.animateGIF(t.Context(), thumb, data)
	if thumb.player == nil || thumb.player.Loop() || thumb.player.Duration() != 400*time.Millisecond {
		t.Fatal("finite animation should not loop forever")
	}
	thumb.player.Seek(410 * time.Millisecond)
	if !thumb.player.Ended() || thumb.player.Err() != nil {
		t.Fatal("animation did not end after the requested repeat")
	}
}

func BenchmarkVisibleGIFLookup(b *testing.B) {
	r := &Runtime{ctx: b.Context()}
	r.initAttachments()
	defer r.closeAttachments()
	data := chatGIF(b, 0)
	thumb, err := thumbnailStill.decodeThumbnail(data, "rev", false)
	if err != nil {
		b.Fatal(err)
	}
	defer r.attachments.releaseThumbnail(thumb)
	r.attachments.animateGIF(b.Context(), thumb, data)
	if thumb.player == nil {
		b.Fatal("no animation")
	}
	key := "gif"
	d := attachmentDescriptor{name: "demo.gif"}
	r.attachments.files[key] = d
	cache := &attachmentImageState{images: map[string]*attachmentThumbnail{key: thumb}, sources: map[string]attachmentDescriptor{key: d}}
	b.ReportAllocs()
	for b.Loop() {
		if r.resolveAttachmentImage(cache, key, thumbnailPlayback) != thumb {
			b.Fatal("lost visible GIF")
		}
	}
}

func TestCloseReleasesUndeliveredGIF(t *testing.T) {
	r := &Runtime{ctx: t.Context()}
	r.initAttachments()
	thumb := &attachmentThumbnail{}
	r.attachments.animateGIF(t.Context(), thumb, chatGIF(t, 0))
	if thumb.player == nil || !thumb.player.Playing() {
		t.Fatal("missing queued animation")
	}
	r.closeAttachments()
	if thumb.player.Playing() || len(r.attachments.players) != 0 {
		t.Fatal("closing the window retained a queued animation")
	}
	r.attachments.releaseThumbnail(thumb)
	if !r.attachments.gifBudget.TryAcquire(gifWindowBudget) {
		t.Fatal("queued animation retained the budget")
	}
	r.attachments.gifBudget.Release(gifWindowBudget)
}
