package live

import (
	"fmt"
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
					read.pruneThumbnails(r.attachments.imageSessions[id.String()])
					r.overviewThumbnail(read, id, &rows[i])
					settle()
					img := r.overviewThumbnail(read, id, &rows[i])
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
