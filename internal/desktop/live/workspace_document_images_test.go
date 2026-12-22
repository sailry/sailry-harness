package live

import (
	"context"
	"encoding/base64"
	"errors"
	"testing"
	"testing/synctest"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestExplicitWorkspaceRefreshRevalidatesDocumentImages(t *testing.T) {
	for _, connected := range []bool{false, true} {
		t.Run(map[bool]string{false: "offline retains images", true: "online revalidates images"}[connected], func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				source := &conversationTestTransport{snapshot: protocol.Snapshot{Node: protocol.NodeID{1}}}
				controller := client.New(source)
				defer controller.Close()
				if connected {
					if err := controller.Start(t.Context()); err != nil {
						t.Fatal(err)
					}
					synctest.Wait()
				}
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				root := &Runtime{ctx: ctx, controller: controller, busy: map[string]bool{}, uncertain: map[string]protocol.Request{}, App: shell.NewLive(&viewmodel.Data{Workspace: &viewmodel.Workspace{}})}
				root.initWorkspace()
				project := root.workspaceFor(protocol.Worktree{ID: protocol.WorktreeID{1}, Path: "/fixture"})
				const document = "docs/readme.md"
				revision := "unchanged document version"
				content := protocol.FileContent{Path: document, Text: "![Logo](../logo.png)", Revision: &revision}
				project.files[document] = content
				project.panel.SetFile(document, content.Text)
				options := project.documentMarkdown(document)
				images := project.documentImages[document]
				ready := make(chan struct{})
				close(ready)
				images.images[documentImageKey{origin: images.origin, path: "logo.png"}] = &documentImage{ready: ready, revision: "old image"}
				images.images[documentImageKey{origin: images.origin, path: "missing.png"}] = &documentImage{ready: ready, err: errors.New("not found")}
				project.fileLoaded(document, content)
				if project.documentMarkdown(document) != options {
					t.Fatal("an unchanged document invalidated its image cache without a refresh")
				}
				project.refresh()
				refreshed := project.documentMarkdown(document)
				if connected {
					if images.ctx.Err() == nil || refreshed == options || len(project.documentImages[document].images) != 0 {
						t.Fatal("explicit refresh reused stale image bytes or failed dependencies")
					}
				} else if refreshed != options || images.ctx.Err() != nil {
					t.Fatal("offline refresh discarded already loaded images")
				}
				cancel()
				root.workers.Wait()
				root.closeWorkspace()
			})
		})
	}
}

func TestWorkspaceMarkdownReleasesUnmountedPixels(t *testing.T) {
	r, transport, _ := readRecoveryFixture(t)
	r.initWorkspace()
	defer r.closeWorkspace()
	const width, height = 1200, 490
	transport.image = cardPNG(t, width, height)
	downloads := 0
	respond := transport.handle
	transport.handle = func(req protocol.Request) (link.Response, bool) {
		if req.Command.Kind != "download_file" {
			return respond(req)
		}
		downloads++
		input, _ := detail[protocol.CommandDownloadFilePayload](req.Command.Data)
		dl := cardThumbnailDownload(input.Worktree, input.Path, protocol.StreamID{1}, transport.image)
		dl.Thumbnail = nil
		return link.Response{Output: protocol.Output{Kind: "file_download", Data: dl}}, true
	}
	p := r.workspaceFor(protocol.Worktree{ID: protocol.WorktreeID{1}, Path: "/fixture"})
	const doc, ref = "readme.md", "picture.png"
	p.files[doc] = protocol.FileContent{Path: doc, Text: "![Picture](picture.png)"}
	p.panel.Files.Show(doc)
	opts := p.documentMarkdown(doc)
	d := p.documentImages[doc]
	first, second := ui.NewSignal(true), ui.NewSignal(true)
	window := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		ui.Show(first.Get, func() {
			kit.Markdown(c, p.files[doc].Text, kit.MarkdownProps{Variant: kit.MarkdownFile, Options: opts})
		})
		ui.Show(second.Get, func() { opts.MountImage(c, "./"+ref+"#duplicate") })
	}, 640, 500, "en")
	defer window.Close()
	r.workers.Wait()
	window.Frame()
	entry := d.placements[ref]
	if entry == nil || entry.readers != 2 || downloads != 1 {
		t.Fatalf("shared placement %+v, downloads %d", entry, downloads)
	}
	check := func(w float32) {
		t.Helper()
		got, _ := ui.ImageSize(entry.source.Peek())
		if got != w {
			t.Fatalf("pixel width %v, want %v", got, w)
		}
	}
	bounds := func() ui.Rect {
		t.Helper()
		item, ok := window.AccessByRole(ui.RoleImage, "Picture")
		if !ok || item.Bounds.W <= 0 || item.Bounds.H <= 0 {
			t.Fatalf("visible picture replaced by placeholder %v", window.AccessAll())
		}
		return item.Bounds
	}
	check(width)
	fullSize := bounds()
	first.Set(false)
	window.Frame()
	check(width)
	second.Set(false)
	window.Frame()
	p.releaseView()
	if entry.source != nil || entry.readers != 0 {
		t.Fatal("inactive document retained its full image")
	}
	if w, _ := ui.ImageSize(entry.poster); w != workspaceImageEdge {
		t.Fatalf("inactive poster width %v", w)
	}
	// Delay the decode across the first visible frame and a second unmount.
	// The first draw must use the cached poster in the same box offline.
	for i := range 2 {
		for range cap(d.slots) {
			d.slots <- struct{}{}
		}
		var released bool
		defer func() {
			if !released {
				for range cap(d.slots) {
					<-d.slots
				}
			}
		}()
		first.Set(true)
		window.Frame()
		check(workspaceImageEdge)
		if got := bounds(); got != fullSize {
			t.Errorf("poster bounds %v, want %v", got, fullSize)
		}
		if i == 0 {
			first.Set(false)
			window.Frame()
		}
		n := len(window.Remakes())
		for range cap(d.slots) {
			<-d.slots
		}
		released = true
		r.workers.Wait()
		window.Frame()
		if i == 0 {
			if entry.source != nil {
				t.Fatal("late completion retained full image")
			}
			continue
		}
		check(width)
		if got := bounds(); got != fullSize {
			t.Fatalf("restored bounds %v, want %v", got, fullSize)
		}
		for _, remake := range window.Remakes()[n:] {
			if remake.Remade() {
				t.Fatalf("restoring pixels remade %d nodes at %s", remake.Made, remake.At)
			}
		}
	}
	if downloads != 1 {
		t.Fatalf("returning document downloaded the image %d times", downloads)
	}
}

func TestWorkspaceMarkdownFailedImageReleasesBudget(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	d := &documentImages{ctx: ctx, images: make(map[documentImageKey]*documentImage), placements: make(map[string]*workspaceImage), slots: make(chan struct{}, 1)}
	data := cardPNG(t, 900, 450)
	check := func(b []byte) {
		t.Helper()
		source, err := d.load("data:image/png;base64," + base64.StdEncoding.EncodeToString(b))
		if err == nil || source != nil || d.bytes != 0 || len(d.slots) != 0 {
			t.Fatalf("failed image source=%T error=%v bytes=%d slots=%d", source, err, d.bytes, len(d.slots))
		}
		for _, img := range d.images {
			if img.source != nil || img.data != nil || img.fallback != nil {
				t.Fatal("failed image retained a poster, file or decoder")
			}
		}
	}
	check(data[:33]) // Valid dimensions, truncated pixel stream.
	cancel()
	check(data)
}
