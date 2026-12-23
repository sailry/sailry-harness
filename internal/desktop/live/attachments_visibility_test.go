package live

import (
	"context"
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestAttachmentVisibilityWindowRemount(t *testing.T) {
	r, _, _ := readRecoveryFixture(t)
	var tile attachmentVisibility
	show := ui.NewSignal(true)
	r.App.Hooks.FilePreview = func(*ui.Context) {
		ui.Show(show.Get, func() {
			ui.Dynamic(func() {
				if !r.observeAttachmentImage(&tile) {
					t.Fatal("a mounted tile was not registered")
				}
			})
		})
	}
	for _, hide := range []bool{true, false} {
		show.Set(true)
		window := uitest.Fast(r.App.View, 1000, 700, "en")
		window.Frame()
		if tile.readers != 1 || tile.retiring {
			t.Fatalf("remounted tile has %d readers, retiring=%v", tile.readers, tile.retiring)
		}
		if hide {
			// Close between presentation and the posted visibility sweep.
			show.Set(false)
			window.Frame()
		}
		window.Close()
		if tile.mounted() {
			t.Fatalf("detached tile has %d readers, retiring=%v", tile.readers, tile.retiring)
		}
	}
}

func TestAttachmentVisibilityMountedReaders(t *testing.T) {
	r, source, _ := readRecoveryFixture(t)
	session, worktree := protocol.SessionID{1}, protocol.WorktreeID{1}
	id := session.String()
	r.conversationSeen = map[protocol.SessionID]bool{session: true}
	source.image = cardPNG(t, 64, 32)
	respond := source.handle
	source.handle = func(req protocol.Request) (link.Response, bool) {
		if req.Command.Kind != "download_file" {
			return respond(req)
		}
		in, _ := detail[protocol.CommandDownloadFilePayload](req.Command.Data)
		d := cardThumbnailDownload(in.Worktree, in.Path, protocol.StreamID{1}, source.image)
		if in.ThumbnailEdge == 0 {
			d.Thumbnail = nil
		}
		return link.Response{Output: protocol.Output{Kind: "file_download", Data: d}}, true
	}
	picture := conversation.Image{ID: "picture", Name: "photo.png"}
	r.registerWorkspaceFile(id, picture.ID, worktree, picture.Name, nil)
	first, second, viewer := ui.NewSignal(true), ui.NewSignal(true), ui.NewSignal(false)
	var cards [2]conversation.Image
	var reads [2]int
	var original ui.ImageSource
	var c *ui.Context
	r.App.Hooks.AfterFrame = r.pruneAttachmentImages
	r.App.Hooks.FilePreview = func(ctx *ui.Context) {
		c = ctx
		ui.Column().Children(func() {
			for index, show := range []*ui.Signal[bool]{first, second} {
				ui.Show(show.Get, func() {
					kit.Image(ctx, nil, kit.ImageProps{Size: 48, Alt: picture.Name, SourceInView: func() (ui.ImageSource, *ui.VideoPlayer) {
						reads[index]++
						cards[index] = r.resolveConversationImage(id, picture)
						return cards[index].Source, nil
					}})
				})
			}
			ui.Show(viewer.Get, func() {
				ui.DynamicOn(func() ui.ImageSource { return r.resolveConversationViewerImage(id, cards[0]) }, func(im ui.ImageSource) { original = im })
			})
		})
	}
	// Both placements start with no free decoder slot. Freeing capacity
	// must retry them without a model notification or a remount.
	slots := r.attachments.imageSlots
	for range cap(slots) {
		slots <- struct{}{}
	}
	tt := uitest.Fast(r.App.View, 1000, 700, "en")
	defer tt.Close()
	drain := func() {
		t.Helper()
		r.workers.Wait()
		c.Post(func() { drainRuntimeQueue(r, c) })
		tt.Frame()
	}
	tt.Frame()
	if reads[0] == 0 || reads[1] == 0 || r.retainedThumbnailPixels() != 0 {
		t.Fatal("slot pressure did not leave both visible tiles waiting")
	}
	for range cap(slots) {
		<-slots
	}
	r.attachments.thumbnailPixels = attachmentThumbnailBudget
	r.attachments.thumbnails.released()
	tt.Frame()
	if reads[0] < 2 || len(slots) != 0 {
		t.Fatal("waiting tiles ignored the pixel budget")
	}
	r.attachments.releaseThumbnail(&attachmentThumbnail{pixels: attachmentThumbnailBudget})
	tt.Frame()
	drain()
	if cards[0].Source == nil || cards[0].Source != cards[1].Source {
		t.Fatalf("completion did not update both mounted tiles: %+v", cards)
	}
	thumb := cards[0].Source
	viewer.Set(true)
	tt.Frame()
	drain()
	if original == nil || original == thumb {
		t.Fatal("the mounted viewer did not follow the original")
	}
	settled := reads
	for range 4 {
		r.App.Notify()
		tt.Frame()
	}
	if reads != settled {
		t.Fatalf("ordinary updates re-read completed tiles: %v -> %v", settled, reads)
	}
	if w, _ := ui.ImageSize(original); w != 64 {
		t.Fatal("idle frames released the original")
	}
	first.Set(false)
	viewer.Set(false)
	tt.Frame()
	tt.Frame()
	if w, _ := ui.ImageSize(original); w != 0 {
		t.Fatal("closed viewer kept the original")
	}
	if w, _ := ui.ImageSize(thumb); w != 64 {
		t.Fatal("one placement released its sibling's bitmap")
	}
	second.Set(false)
	tt.Frame()
	tt.Frame()
	if w, _ := ui.ImageSize(thumb); w != 0 || r.retainedThumbnailPixels() != 0 {
		t.Fatal("last tile kept its bitmap or pixel reservation")
	}
}

func TestAttachmentVisibilityDocument(t *testing.T) {
	r, source, _ := readRecoveryFixture(t)
	session := protocol.SessionID{1}
	r.conversationSeen = map[protocol.SessionID]bool{session: true}
	artifact := protocol.ArtifactSummary{ID: protocol.ArtifactID{1}, Kind: protocol.ArtifactKindPreview, Revision: 1}
	picture := conversation.Image{ID: "published"}
	r.attachments.files[attachmentKey(session.String(), picture.ID)] = attachmentDescriptor{session: session, artifact: &artifact}
	respond := source.handle
	source.handle = func(req protocol.Request) (link.Response, bool) {
		if req.Command.Kind != "read_artifact" {
			return respond(req)
		}
		return link.Response{Output: protocol.Output{Kind: "artifact", Data: protocol.ArtifactContent{Artifact: artifact, Html: "<h1>Preview</h1>"}}}, true
	}
	data := cardPNG(t, 32, 24)
	r.attachments.native.RenderDocument = func(_ context.Context, _ protocol.ArtifactSummary, _ string, finish func([]byte, error)) {
		finish(data, nil)
	}
	show := ui.NewSignal(true)
	var preview ui.ImageSource
	var c *ui.Context
	r.App.Hooks.AfterFrame = r.pruneAttachmentImages
	r.App.Hooks.FilePreview = func(ctx *ui.Context) {
		c = ctx
		ui.Show(show.Get, func() {
			ui.DynamicOn(func() ui.ImageSource { return r.resolveConversationImage(session.String(), picture).Source }, func(im ui.ImageSource) { preview = im })
		})
	}
	tt := uitest.Fast(r.App.View, 1000, 700, "en")
	defer tt.Close()
	for range 3 {
		r.workers.Wait()
		c.Post(func() { drainRuntimeQueue(r, c) })
		tt.Frame()
	}
	for range 2 {
		r.App.Notify()
		tt.Frame()
	}
	key := fmt.Sprintf("%s/%s/%d", session, artifact.ID, artifact.Revision)
	if w, _ := ui.ImageSize(preview); w != 32 || r.attachments.documents[key] == nil {
		t.Fatal("mounted document did not retain the rendered thumbnail")
	}
	show.Set(false)
	tt.Frame()
	tt.Frame()
	// A clean frame posts its retirement sweep instead of repainting the
	// window to run AfterFrame. Drain that post without another paint.
	paints := tt.Stats().Frames
	tt.Frame()
	if tt.Stats().Frames != paints {
		t.Fatal("retiring a hidden document requested another paint")
	}
	if w, _ := ui.ImageSize(preview); w != 0 || len(r.attachments.documents) != 0 || r.retainedThumbnailPixels() != 0 {
		t.Fatal("hidden document kept the decoded image")
	}
}
