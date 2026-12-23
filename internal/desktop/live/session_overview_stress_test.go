package live

import (
	"fmt"
	"runtime"
	"testing"
	"testing/synctest"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Use one transport across sessions with overlapping asset IDs. A completed
// worker's UI callback can wait until after the user chooses a different tab.
func TestOverviewPreviewChurn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, source, settle := readRecoveryFixture(t)
		source.image = cardPNG(t, 180, 100)
		respond := source.handle
		source.handle = func(req protocol.Request) (link.Response, bool) {
			switch req.Command.Kind {
			case "download_file":
				in, _ := detail[protocol.CommandDownloadFilePayload](req.Command.Data)
				d := cardThumbnailDownload(in.Worktree, in.Path, protocol.StreamID{1}, source.image)
				if in.ThumbnailEdge == 0 {
					d.Thumbnail = nil
				}
				return link.Response{Output: protocol.Output{Kind: "file_download", Data: d}}, true
			case "read_artifact":
				in, _ := detail[protocol.CommandReadArtifactPayload](req.Command.Data)
				doc := protocol.ArtifactContent{Artifact: protocol.ArtifactSummary{ID: in.ID, Revision: *in.Revision}, Html: fmt.Sprintf("<p>%s</p>", in.Session.String())}
				return link.Response{Output: protocol.Output{Kind: "artifact", Data: doc}}, true
			}
			return respond(req)
		}
		const sessions, rounds, items = 6, 4, 8
		initial := len(r.attachments.files)
		var count, maxFiles int
		for round := range rounds {
			for n := range sessions {
				id := protocol.SessionID{byte(n + 1)}
				r.conversationSeen = map[protocol.SessionID]bool{id: true}
				read := r.overviewReadFor(id)
				read.open = true
				var groups []protocol.ConversationAssetsGroup
				for i := range items {
					seq := uint64(round*items + i + 1)
					pic := overviewFixtureAsset(seq, fmt.Sprintf("frame-%d.png", seq))
					pic.Items = append(pic.Items, protocol.ConversationAssetsTarget{Kind: "document", Data: protocol.ArtifactSummary{ID: protocol.ArtifactID{byte(seq)}, Revision: 1, Title: "Report"}})
					groups = append(groups, pic)
				}
				rows := overviewAssets(groups)
				for i := 0; i < len(rows); i += 2 {
					r.overviewThumbnail(read, id, &rows[i], false)
					settle()
					img := r.overviewThumbnail(read, id, &rows[i], false)
					if img == nil || img.Source == nil {
						t.Fatal("missing gallery image")
					}
					r.pruneAttachmentImages()
					r.openOverviewAsset(protocol.Session{ID: id}, rows[i])
					settle()
					preview := r.filePreview
					if preview == nil || preview.file.State != conversation.PreviewReady || preview.file.Image == nil {
						t.Fatal("missing image preview")
					}
					original := preview.file.Image.Source
					r.invalidateFilePreview(nil)
					if w, h := ui.ImageSize(original); w != 0 || h != 0 {
						t.Fatal("image retained after close")
					}
					r.openOverviewAsset(protocol.Session{ID: id}, rows[i+1])
					tab := r.App.Panel.Active
					if tab.Kind != panel.Artifact {
						t.Fatal("missing document tab")
					}
					if i%4 == 0 {
						r.workers.Wait()
						r.App.Panel.Close(tab)
						r.pruneDocumentPreviews()
						r.openOverviewAsset(protocol.Session{ID: id}, rows[i+1])
					}
					settle()
					if got := r.attachments.previewContent[tab.ID].Html; got != fmt.Sprintf("<p>%s</p>", id.String()) {
						t.Fatalf("wrong active artifact: %s", got)
					}
					r.App.Panel.Close(tab)
					r.pruneDocumentPreviews()
					count += 2
				}
				maxFiles = max(maxFiles, len(read.thumbnails))
				read.cancelRead()
				r.pruneAttachmentImages()
				r.pruneAttachmentImages()
				if r.retainedThumbnailPixels() != 0 || len(r.attachments.previewDocuments)+len(r.attachments.previews)+len(r.attachments.previewContent)+len(r.attachments.previewRichDocs)+len(r.attachments.imageSlots) != 0 {
					t.Fatal("preview resources survived close")
				}
			}
		}
		t.Logf("%d previews, %d peak gallery descriptors per session, %d stale file descriptors", count, maxFiles, len(r.attachments.files)-initial)
		if len(r.attachments.files) != initial || maxFiles > 2 {
			t.Fatal("preview descriptors survived close")
		}
	})
}

func BenchmarkOverviewAssetProjection(b *testing.B) {
	var read overviewRead
	for i := range 512 {
		read.groups = append(read.groups, overviewFixtureAsset(uint64(i+1), fmt.Sprintf("preview-%04d.png", i)))
	}
	project := func() int {
		return len(read.projectAssets(overviewDelivery{}).output)
	}
	project()
	b.ReportAllocs()
	for b.Loop() {
		if project() != len(read.groups) {
			b.Fatal("lost rows")
		}
	}
}

// Delay all UI completions while alternating owners. Returned full-resolution
// images must occupy a slot until consumed, even after their tab is replaced.
func TestOverviewPreviewPendingBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, source, settle := readRecoveryFixture(t)
		source.image = cardPNG(t, 256, 128)
		respond := source.handle
		source.handle = func(req protocol.Request) (link.Response, bool) {
			if req.Command.Kind != "download_file" {
				return respond(req)
			}
			input, _ := detail[protocol.CommandDownloadFilePayload](req.Command.Data)
			d := cardThumbnailDownload(input.Worktree, input.Path, protocol.StreamID{1}, source.image)
			d.Thumbnail = nil
			return link.Response{Output: protocol.Output{Kind: "file_download", Data: d}}, true
		}
		settle()
		const switches = 96
		for i := range switches {
			row := overviewAssets([]protocol.ConversationAssetsGroup{overviewFixtureAsset(1, fmt.Sprintf("%d.png", i))})[0]
			r.openOverviewAsset(protocol.Session{ID: protocol.SessionID{byte(i%8 + 1)}}, row)
			synctest.Wait()
		}
		r.mu.Lock()
		pending := len(r.queue)
		r.mu.Unlock()
		t.Logf("%d switches before UI drain, %d queued callbacks, %d decoder slots", switches, pending, cap(r.attachments.imageSlots))
		settle()
		if preview := r.filePreview; preview == nil || preview.file.State != conversation.PreviewReady || preview.file.Path != "95.png" || preview.file.Image == nil {
			t.Fatal("late callback replaced the selected image")
		}
		r.invalidateFilePreview(nil)
		if pending > cap(r.attachments.imageSlots) || len(r.attachments.imageSlots) != 0 {
			t.Fatal("unbounded preview completions or unreleased slots")
		}
	})
}

// Reopen the same gallery with a warm Node cache. Each close must release
// both completed placements and the descriptors created by that opening.
func TestOverviewGalleryRepeatedOpen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, source, settle := readRecoveryFixture(t)
		id := protocol.SessionID{1}
		r.conversationSeen = map[protocol.SessionID]bool{id: true}
		read := r.overviewReadFor(id)
		const items, rounds = 12, 20
		for i := range items {
			read.groups = append(read.groups, overviewFixtureAsset(uint64(i+1), fmt.Sprintf("image-%d.png", i)))
		}
		images := map[uint32][]byte{
			attachmentThumbnailEdge: cardPNG(t, attachmentThumbnailEdge, 320),
			galleryThumbnailEdge:    cardPNG(t, galleryThumbnailEdge, 171),
		}
		respond := source.handle
		source.handle = func(req protocol.Request) (link.Response, bool) {
			if req.Command.Kind != "download_file" {
				return respond(req)
			}
			in, _ := detail[protocol.CommandDownloadFilePayload](req.Command.Data)
			source.image = images[in.ThumbnailEdge]
			d := cardThumbnailDownload(in.Worktree, in.Path, protocol.StreamID{1}, source.image)
			return link.Response{Output: protocol.Output{Kind: "file_download", Data: d}}, true
		}
		settle()
		initial := len(r.attachments.files)
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		var peak int
		for range rounds {
			read.open = true
			p := read.projectAssets(overviewDelivery{})
			for _, asset := range p.output {
				row := p.byID[asset.ID]
				r.overviewThumbnail(read, id, row, false)
				settle()
				if got := r.overviewThumbnail(read, id, row, false); got == nil || got.Source == nil || got.Width != galleryThumbnailEdge {
					t.Fatal("missing gallery image")
				}
			}
			peak = max(peak, r.retainedThumbnailPixels())
			read.open = false
			read.cancelRead()
			r.pruneAttachmentImages()
			if r.retainedThumbnailPixels() != 0 || len(r.attachments.files) != initial || len(r.attachments.imageSlots) != 0 {
				t.Fatal("closed gallery retained image resources")
			}
		}
		runtime.ReadMemStats(&after)
		if peak != items*thumbnailPixels(galleryThumbnailEdge, 171) {
			t.Fatalf("unexpected gallery size: %d pixels", peak)
		}
		t.Logf("%d openings of %d tiles, peak %d pixels, %.2f MiB allocated per opening", rounds, items, peak, float64(after.TotalAlloc-before.TotalAlloc)/rounds/(1<<20))

		read.open = true
		p := read.projectAssets(overviewDelivery{})
		row := p.byID[p.output[0].ID]
		for _, detail := range []bool{false, true} {
			r.overviewThumbnail(read, id, row, detail)
			settle()
		}
		small := r.overviewThumbnail(read, id, row, false)
		large := r.overviewThumbnail(read, id, row, true)
		if small.Width != galleryThumbnailEdge || large.Width != attachmentThumbnailEdge || small.Source == large.Source {
			t.Fatal("detail and filmstrip did not keep separate image sizes")
		}
		r.overviewThumbnail(read, id, p.byID[p.output[1].ID], false)
		r.workers.Wait()
		read.cancelRead()
		settle()
		r.pruneAttachmentImages()
		if r.retainedThumbnailPixels() != 0 || len(r.attachments.files) != initial || len(r.attachments.imageSlots) != 0 {
			t.Fatal("late thumbnail survived closing detail")
		}
	})
}

func TestOverviewLeavesRoomForHistoricalPictures(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, source, settle := readRecoveryFixture(t)
		id := protocol.SessionID{1}
		r.conversationSeen = map[protocol.SessionID]bool{id: true}
		read := r.overviewReadFor(id)
		read.open = true
		for i := range 110 {
			read.groups = append(read.groups, overviewFixtureAsset(uint64(i+1), fmt.Sprintf("picture-%d.png", i)))
		}
		respond := source.handle
		source.image = cardPNG(t, galleryThumbnailEdge, galleryThumbnailEdge)
		source.handle = func(req protocol.Request) (link.Response, bool) {
			if req.Command.Kind != "download_file" {
				return respond(req)
			}
			in, _ := detail[protocol.CommandDownloadFilePayload](req.Command.Data)
			d := cardThumbnailDownload(in.Worktree, in.Path, protocol.StreamID{1}, source.image)
			return link.Response{Output: protocol.Output{Kind: "file_download", Data: d}}, true
		}
		projection := read.projectAssets(overviewDelivery{})
		loaded := 0
		for _, a := range projection.output {
			row := projection.byID[a.ID]
			r.overviewThumbnail(read, id, row, false)
			settle()
			if r.overviewThumbnail(read, id, row, false).Source == nil {
				break
			}
			loaded++
		}
		if loaded < 45 || loaded == len(projection.output) {
			t.Fatalf("gallery loaded %d tiles before saturation", loaded)
		}
		source.image = cardPNG(t, attachmentThumbnailEdge, attachmentThumbnailEdge)
		for i := range 8 {
			name := fmt.Sprintf("history-%d.png", i)
			r.registerWorkspaceFile(id.String(), name, protocol.WorktreeID{1}, name, nil)
			im := conversation.Image{ID: name, Name: name}
			r.resolveConversationImage(id.String(), im)
			settle()
			if r.resolveConversationImage(id.String(), im).Source == nil || r.retainedThumbnailPixels() > attachmentThumbnailBudget {
				t.Fatalf("history tile %d starved with %d gallery images", i, loaded)
			}
		}
		read.cancelRead()
		if r.attachments.thumbnails.galleryPixels != 0 || r.retainedThumbnailPixels() != 8*thumbnailPixels(attachmentThumbnailEdge, attachmentThumbnailEdge) {
			t.Fatalf("gallery close changed transcript budget: %d", r.retainedThumbnailPixels())
		}
		r.pruneAttachmentImages()
		r.pruneAttachmentImages()
		if r.retainedThumbnailPixels() != 0 {
			t.Fatal("pixels survived unmount")
		}
		t.Logf("%d square gallery tiles and 8 visible transcript images", loaded)
	})
}

// Scrolling only changes tile visibility. No host publication or panel
// close should be needed to retire successful, missing and failed rows.
func TestOverviewScrollReleasesTileState(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, source, settle := readRecoveryFixture(t)
		id := protocol.SessionID{1}
		r.conversationSeen = map[protocol.SessionID]bool{id: true}
		read := r.overviewReadFor(id)
		read.open = true
		const count = 300
		for i := range count {
			read.groups = append(read.groups, overviewFixtureAsset(uint64(i+1), fmt.Sprintf("tile-%d.png", i)))
		}
		p := read.projectAssets(overviewDelivery{})
		source.image = cardPNG(t, 64, 32)
		requests := 0
		respond := source.handle
		source.handle = func(req protocol.Request) (link.Response, bool) {
			if req.Command.Kind != "download_file" {
				return respond(req)
			}
			requests++
			if code := []protocol.ErrorCode{protocol.ErrorCodeInternal, protocol.ErrorCodeNotFound, ""}[requests%3]; requests <= count && code != "" {
				return link.Response{Fault: &protocol.Fault{Code: code, Message: "tile unavailable"}}, true
			}
			in, _ := detail[protocol.CommandDownloadFilePayload](req.Command.Data)
			d := cardThumbnailDownload(in.Worktree, in.Path, protocol.StreamID{1}, source.image)
			return link.Response{Output: protocol.Output{Kind: "file_download", Data: d}}, true
		}
		initial := len(r.attachments.files)
		for _, a := range p.output {
			row := p.byID[a.ID]
			r.overviewThumbnail(read, id, row, false)
			settle()
			r.pruneAttachmentImages()
			r.overviewThumbnail(read, id, row, false)
			settle()
			r.pruneAttachmentImages()
			if len(read.thumbnails) != 1 || len(r.attachments.files) != initial+1 {
				t.Fatalf("tile %d: %d bindings and %d descriptors", requests, len(read.thumbnails), len(r.attachments.files)-initial)
			}
		}
		if requests != count {
			t.Fatalf("visible tiles reloaded: %d requests", requests)
		}
		r.pruneAttachmentImages()
		cache := r.attachments.imageSessions[id.String()]
		if len(read.thumbnails) != 0 || len(r.attachments.files) != initial || len(cache.sources)+len(cache.facts)+len(cache.failed)+len(cache.missing) != 0 || r.retainedThumbnailPixels() != 0 {
			t.Fatalf("after scrolling past %d tiles: bindings=%d files=%d sources=%d facts=%d failed=%d missing=%d pixels=%d", count, len(read.thumbnails), len(r.attachments.files)-initial, len(cache.sources), len(cache.facts), len(cache.failed), len(cache.missing), r.retainedThumbnailPixels())
		}
		// A previously missing tile can recover when scrolled back into view.
		row := p.byID[p.output[0].ID]
		r.overviewThumbnail(read, id, row, false)
		settle()
		if img := r.overviewThumbnail(read, id, row, false); img == nil || img.Source == nil {
			t.Fatal("missing tile did not reload on re-entry")
		}
	})
}
