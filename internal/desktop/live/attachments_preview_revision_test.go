package live

import (
	"fmt"
	"slices"
	"testing"
	"testing/synctest"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
	"lukechampine.com/blake3"
)

func TestArtifactVersionLoadFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, source, settle := readRecoveryFixture(t)
		artifact := protocol.DefaultArtifactSummary()
		artifact.ID, artifact.Revision = protocol.ArtifactID{1}, 1
		reads := []uint32{}
		source.handle = func(request protocol.Request) (link.Response, bool) {
			if request.Command.Kind != "read_artifact" {
				return link.Response{}, false
			}
			payload, _ := detail[protocol.CommandReadArtifactPayload](request.Command.Data)
			summary := artifact
			summary.Revision = *payload.Revision
			reads = append(reads, summary.Revision)
			if summary.Revision == 3 {
				return link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeNotFound, Message: "revision unavailable"}}, true
			}
			content := protocol.ArtifactContent{Artifact: summary, LatestRevision: 3, Html: fmt.Sprintf("<p>%d</p>", summary.Revision)}
			return link.Response{Output: protocol.Output{Kind: "artifact", Data: content}}, true
		}
		file := conversation.File{ID: "preview/document", Path: "report.html", Kind: conversation.MarkdownFile}
		tab := panel.Tab{Kind: panel.Artifact, ID: file.ID}
		r.showCapturedPreview(file, attachmentDescriptor{artifact: &artifact})
		settle()
		assertShown := func(revision uint32) {
			t.Helper()
			if r.App.Panel.Active != tab || !slices.Contains(r.App.Panel.Tabs, tab) || r.App.Panel.Title(nil, tab) != file.Name() {
				t.Fatalf("lost the active tab for revision %d: %v", revision, r.App.Panel.Tabs)
			}
			if shown, latest := r.artifactVersions(file); shown != revision || latest != 3 {
				t.Fatalf("shown/latest = %d/%d, want %d/3", shown, latest, revision)
			}
			if target := r.attachments.previews[file.ID].artifact; target == nil || target.Revision != revision || target.ID != artifact.ID {
				t.Fatalf("revision %d actions target %+v", revision, target)
			}
			if got := r.attachments.previewContent[file.ID].Html; got != fmt.Sprintf("<p>%d</p>", revision) {
				t.Fatalf("revision %d content = %q", revision, got)
			}
			if opts := r.artifactMarkdown(file); opts == nil || opts.MountImage != nil {
				t.Fatal("published HTML fallback lost its shared image cache")
			}
		}
		assertShown(1)
		old := r.attachments.previewDocuments[file.ID].shown
		r.showArtifactVersion(file, 2)
		r.enqueue(func(*ui.Context) {
			// Let the read finish, but keep its UI callback queued until after
			// the next selection. Its success must not replace the shown version.
			r.workers.Wait()
			assertShown(1)
		})
		r.showArtifactVersion(file, 3)
		settle()
		assertShown(1)
		if old.ctx.Err() != nil || r.attachments.previewDocuments[file.ID].shown != old {
			t.Fatal("failed selection released the displayed document's images")
		}
		r.showArtifactVersion(file, 2)
		settle()
		assertShown(2)
		if old.ctx.Err() == nil || !slices.Equal(reads, []uint32{1, 2, 3, 2}) {
			t.Fatalf("successful retry did not replace the old document: reads=%v, old context=%v", reads, old.ctx.Err())
		}

		missing := file
		missing.ID += "/missing"
		unavailable := artifact
		unavailable.Revision = 3
		r.showCapturedPreview(missing, attachmentDescriptor{artifact: &unavailable})
		settle()
		if slices.Contains(r.App.Panel.Tabs, panel.Tab{Kind: panel.Artifact, ID: missing.ID}) || r.artifactRuntime(missing.ID) != nil || r.attachments.previewDocuments[missing.ID] != nil {
			t.Fatal("a failed first read left an empty document preview")
		}
	})
}

func TestArtifactMarkdownPanelReleasesHiddenImages(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, source, settle := readRecoveryFixture(t)
		r.App.Panel.SetArtifactCallbacks(panel.ArtifactCallbacks{Markdown: r.artifactMarkdown, Render: r.renderArtifactPreview})
		r.App.Sidebar.Selected = "first"
		r.App.MountPanel()
		const ref = "preview.png"
		md := []byte("![File](preview.png)")
		png := cardPNG(t, 960, 500)
		source.images = map[protocol.StreamID][]byte{{1}: md, {2}: png}
		downloads := 0
		source.handle = func(req protocol.Request) (link.Response, bool) {
			if req.Command.Kind != "download_file" {
				return link.Response{}, false
			}
			in, _ := detail[protocol.CommandDownloadFilePayload](req.Command.Data)
			stream := protocol.StreamID{1}
			if in.Path == ref {
				stream = protocol.StreamID{2}
				downloads++
			}
			dl := cardThumbnailDownload(in.Worktree, in.Path, stream, source.images[stream])
			dl.Thumbnail = nil
			return link.Response{Output: protocol.Output{Kind: "file_download", Data: dl}}, true
		}
		file := conversation.File{ID: "preview/readme", Path: "readme.md", Kind: conversation.MarkdownFile}
		descriptor := attachmentDescriptor{worktree: protocol.WorktreeID{1}, path: file.Path}
		r.showCapturedPreview(file, descriptor)
		settle()
		doc := r.attachments.previewDocuments[file.ID].shown
		for range cap(doc.slots) {
			doc.slots <- struct{}{}
		}
		window := uitest.Fast(func(c *ui.Context) {
			theme.Apply(c, "", theme.Light)
			panel.View(c, r.App.Panel, nil, nil)
		}, 640, 500, "en")
		defer window.Close()
		settle()
		window.Frame()
		// A second click before the first download must not cancel the
		// in-flight request belonging to the still-mounted view.
		r.showCapturedPreview(file, descriptor)
		settle()
		window.Frame()
		for range cap(doc.slots) {
			<-doc.slots
		}
		settle()
		window.Frame()
		entry := doc.placements[ref]
		if doc != r.attachments.previewDocuments[file.ID].shown || entry == nil || entry.source == nil || downloads != 1 {
			t.Fatalf("image placement %+v, downloads %d", entry, downloads)
		}
		switchSession := func(id string) {
			r.App.Sidebar.Selected = id
			r.App.MountPanel()
			r.pruneDocumentPreviews()
			window.Frame()
		}
		switchSession("second")
		if entry.source != nil || entry.readers != 0 || doc.ctx.Err() != nil {
			t.Fatalf("parked preview %+v, context %v", entry, doc.ctx.Err())
		}
		// Hold decoding until the first visible frame has used the poster.
		for range cap(doc.slots) {
			doc.slots <- struct{}{}
		}
		switchSession("first")
		for range cap(doc.slots) {
			<-doc.slots
		}
		if entry.source == nil || entry.source.Peek() != entry.poster {
			t.Fatal("returning panel lost its cached poster")
		}
		settle()
		window.Frame()
		if w, _ := ui.ImageSize(entry.source.Peek()); w != 960 || downloads != 1 {
			t.Fatalf("restored pixels width=%v downloads=%d", w, downloads)
		}
		source.images[protocol.StreamID{1}] = []byte("Updated document")
		r.showCapturedPreview(file, descriptor)
		settle()
		window.Frame()
		replacement := r.attachments.previewDocuments[file.ID].shown
		if replacement == doc || doc.ctx.Err() == nil || entry.source != nil || !window.HasText("Updated document") {
			t.Fatal("changed Markdown failed to replace the previous document and image")
		}
		r.App.DropPanelTab(panel.Tab{Kind: panel.Artifact, ID: file.ID})
		r.pruneDocumentPreviews()
		window.Frame()
		if replacement.ctx.Err() == nil {
			t.Fatal("discarded tab retained its document")
		}
	})
}

// A Brief document without its package renderer opens in the native panel,
// switches revision and releases its preview when the tab closes.
func TestArtifactPanelCloseReleasesDocument(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, source, settle := readRecoveryFixture(t)
		artifact := protocol.DefaultArtifactSummary()
		artifact.ID, artifact.Revision, artifact.Kind = protocol.ArtifactID{2}, 2, protocol.ArtifactKindDocument
		source.handle = func(request protocol.Request) (link.Response, bool) {
			if request.Command.Kind != "read_artifact" {
				return link.Response{}, false
			}
			payload, _ := detail[protocol.CommandReadArtifactPayload](request.Command.Data)
			summary := artifact
			summary.Revision = *payload.Revision
			content := protocol.ArtifactContent{Artifact: summary, LatestRevision: 2, Html: fmt.Sprintf(`<form data-name="pick"><fieldset data-name="q" data-required></fieldset></form><p>%d</p>`, summary.Revision)}
			return link.Response{Output: protocol.Output{Kind: "artifact", Data: content}}, true
		}
		file := conversation.File{ID: "preview/brief", Path: "brief.html", Kind: conversation.MarkdownFile, Document: true}
		tab := panel.Tab{Kind: panel.Artifact, ID: file.ID}
		r.showCapturedPreview(file, attachmentDescriptor{artifact: &artifact})
		settle()
		if r.App.Panel.Active != tab || r.attachments.previewDocuments[file.ID] == nil {
			t.Fatalf("document did not open in the panel: %v", r.App.Panel.Tabs)
		}
		if _, ok := documentFormDeclaration(r.attachments.previewContent[file.ID].Html, "pick"); !ok {
			t.Fatal("opened document lost its form declaration")
		}
		r.showArtifactVersion(file, 1)
		settle()
		if shown, latest := r.artifactVersions(file); shown != 1 || latest != 2 {
			t.Fatalf("shown/latest = %d/%d, want 1/2", shown, latest)
		}
		shown := r.attachments.previewDocuments[file.ID].shown
		r.App.Panel.Close(tab)
		r.pruneDocumentPreviews()
		if shown.ctx.Err() == nil || r.attachments.previewDocuments[file.ID] != nil || r.artifactRuntime(file.ID) != nil ||
			slices.Contains(r.App.Panel.Tabs, tab) {
			t.Fatal("closing the artifact tab retained its document preview")
		}
	})
}

func TestDocumentPreviewTooLargeOnReload(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, source, settle := readRecoveryFixture(t)
		source.image = []byte("original text")
		digest := fmt.Sprintf("%x", blake3.Sum256(source.image))
		file := conversation.File{ID: "preview/text", Path: "notes.txt", Kind: conversation.TextFile}
		tab := panel.Tab{Kind: panel.Artifact, ID: file.ID}
		descriptor := attachmentDescriptor{worktree: protocol.WorktreeID{1}, path: file.Path, revision: &digest}
		download := protocol.FileDownload{Worktree: descriptor.worktree, Path: file.Path, Stream: protocol.StreamID{1}, Revision: digest, Size: uint64(len(source.image))}
		cancels := 0
		source.handle = func(request protocol.Request) (link.Response, bool) {
			switch request.Command.Kind {
			case "download_file":
				return link.Response{Output: protocol.Output{Kind: "file_download", Data: download}}, true
			case "cancel_file_transfer":
				cancels++
			}
			return link.Response{}, false
		}
		r.showCapturedPreview(file, descriptor)
		settle()
		old := r.attachments.previewDocuments[file.ID]
		if old == nil || old.shown == nil {
			t.Fatal("original text preview did not load")
		}
		original := old.shown
		download.Size, download.Revision = attachmentPreviewMaximum+1, "oversized"
		file.Path, descriptor.path, download.Path = "updated.txt", "updated.txt", "updated.txt"
		descriptor.revision = &download.Revision
		r.showCapturedPreview(file, descriptor)
		settle()
		target := r.attachments.previews[file.ID]
		if r.App.Panel.Active != tab || r.App.Panel.Title(nil, tab) != "notes.txt" || original.ctx.Err() != nil || target.revision == nil || *target.revision != digest {
			t.Fatal("oversized replacement displaced the original text preview")
		}
		file.ID += "/large"
		r.showCapturedPreview(file, descriptor)
		settle()
		if cancels != 2 || slices.Contains(r.App.Panel.Tabs, panel.Tab{Kind: panel.Artifact, ID: file.ID}) || r.artifactRuntime(file.ID) != nil {
			t.Fatalf("an oversized first read retained its transfer or tab: cancellations=%d, tabs=%v", cancels, r.App.Panel.Tabs)
		}
	})
}
