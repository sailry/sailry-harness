package desktop

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"path"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/sdk/desktop/view"
)

func previewPNG(t *testing.T, w, h int) string {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestPreviewDecodeBounds(t *testing.T) {
	for _, invalid := range []string{"", "bad!", "YWJj", strings.Repeat("a", 2<<20),
		previewPNG(t, protocol.MAX_IMAGE_SIDE+1, 1), previewPNG(t, 1, protocol.MAX_IMAGE_SIDE+1)} {
		if got := decodePreview(invalid); got != nil {
			t.Errorf("accepted invalid image (%d encoded bytes)", len(invalid))
		}
	}
	for _, size := range [][4]int{{640, 320, 256, 128}, {3, 6, 3, 6}} {
		bitmap, ok := decodePreview(previewPNG(t, size[0], size[1])).(*ui.Bitmap)
		if !ok || bitmap == nil {
			t.Fatal("valid PNG rejected")
		}
		if w, h := bitmap.Size(); w != size[2] || h != size[3] {
			t.Fatalf("got thumbnail %dx%d for %v", w, h, size)
		}
	}
}

// Queue work and UI posts separately to exercise interleavings without sleeps.
type previewFixture struct {
	services view.Services
	key      scope
	snap     protocol.Snapshot
	file     protocol.FileImage
	worker   func()
	post     func(*ui.Context)
	reads    int
	lists    int
	modified uint64
	siblings []string
}

func newPreviewFixture(t *testing.T, node protocol.NodeID) *previewFixture {
	project, other := protocol.ProjectID{3}, protocol.ProjectID{4}
	f := &previewFixture{
		key: scope{node: node, project: project.String()},
		snap: protocol.Snapshot{Node: node, Worktrees: []protocol.Worktree{
			{ID: protocol.WorktreeID{1}, Project: &other, Main: true},
			{ID: protocol.WorktreeID{2}, Project: &project},
			{ID: protocol.WorktreeID{3}, Project: &project, Main: true},
		}},
		file: protocol.FileImage{Path: "images/画.png", InlineData: []protocol.InlineImage{{MimeType: "image/png", Data: previewPNG(t, 2, 3)}}},
	}
	f.services = view.Services{
		Node: protocol.NodeID{1},
		Async: func(work func()) bool {
			if f.worker != nil || f.post != nil {
				t.Fatal("overlapping work")
			}
			f.worker = work
			return true
		},
		Post: func(post func(*ui.Context)) bool { f.post = post; return true },
		Snapshot: func(id protocol.NodeID) (*protocol.Snapshot, bool) {
			if id != node {
				t.Fatal("snapshot used wrong host")
			}
			return &f.snap, true
		},
		PrepareOn: func(id protocol.NodeID, cmd protocol.Command) (protocol.Request, error) {
			if cmd.Kind == "list_directory" {
				v, ok := cmd.Data.(protocol.CommandListDirectoryPayload)
				if !ok || id != node || v.Path != path.Dir(f.file.Path) || v.Worktree != (protocol.WorktreeID{3}) || v.After != nil {
					t.Fatalf("wrong metadata request: %v %+v", id, cmd)
				}
				return protocol.Request{Target: id, Command: cmd}, nil
			}
			payload, ok := cmd.Data.(protocol.CommandReadImagePayload)
			if id != node || cmd.Kind != "read_image" || !ok || payload.Path != f.file.Path || payload.Worktree != (protocol.WorktreeID{3}) {
				t.Fatalf("wrong image request: %v %+v", id, cmd)
			}
			return protocol.Request{Target: id, Command: cmd}, nil
		},
		ExecuteOn: func(ctx context.Context, id protocol.NodeID, req protocol.Request) (protocol.Output, error) {
			if _, hasDeadline := ctx.Deadline(); !hasDeadline || id != node || req.Target != node || ctx.Err() != nil {
				t.Fatal("wrong execution scope or deadline")
			}
			if req.Command.Kind == "list_directory" {
				f.lists++
				page := protocol.Directory{Path: path.Dir(f.file.Path)}
				for _, name := range append([]string{path.Base(f.file.Path)}, f.siblings...) {
					var modified uint64
					if name == path.Base(f.file.Path) {
						modified = f.modified
					}
					page.Entries = append(page.Entries, protocol.FileEntry{Name: name, Kind: protocol.EntryKindFile, ModifiedMs: &modified})
				}
				return protocol.Output{Kind: "directory", Data: &page}, nil
			}
			f.reads++
			return protocol.Output{Kind: "file_image", Data: &f.file}, nil
		},
	}
	return f
}

func (f *previewFixture) run() {
	work := f.worker
	f.worker = nil
	work()
}

func (f *previewFixture) apply() {
	post := f.post
	f.post = nil
	post(nil)
}

func TestPreviewLazyScopedReads(t *testing.T) {
	for _, node := range []protocol.NodeID{{1}, {2}} {
		f := newPreviewFixture(t, node)
		var cache previewCache
		cache.begin(t.Context(), f.services, f.key, "canvas")
		for _, path := range []string{"", "../file", "/tmp/file", `C:\file`, "file://asset"} {
			if cache.image(path) != nil || f.worker != nil {
				t.Fatalf("queued invalid path %q", path)
			}
		}
		if cache.image(f.file.Path) != nil || cache.image(f.file.Path) != nil || cache.image("other.png") != nil || f.reads != 0 {
			t.Fatal("read or published during frame construction")
		}
		f.run()
		if f.reads != 1 || cache.image(f.file.Path) != nil || len(cache.entries) != 0 {
			t.Fatal("worker mutated UI state")
		}
		f.apply()
		cache.begin(t.Context(), f.services, f.key, "canvas")
		if cache.image(f.file.Path) == nil || f.worker != nil {
			t.Fatal("thumbnail not cached or offscreen work queued")
		}
		cache.close()
		if cache.entries != nil || cache.image(f.file.Path) != nil {
			t.Fatal("close retained thumbnail")
		}
	}
}

func TestPreviewScopeAndCancellation(t *testing.T) {
	f := newPreviewFixture(t, protocol.NodeID{2})
	var cache previewCache
	defer cache.close()
	cache.begin(t.Context(), f.services, f.key, "first")
	cache.image(f.file.Path)
	owner := cache.ctx
	f.run()
	cache.begin(t.Context(), f.services, f.key, "second")
	if owner.Err() == nil {
		t.Fatal("previous scope not canceled")
	}
	f.apply()
	if len(cache.entries) != 0 {
		t.Fatal("late result entered new scope")
	}
	cache.image(f.file.Path)
	cache.close()
	cache.begin(t.Context(), f.services, f.key, "second")
	cache.image(f.file.Path)
	f.run()
	f.apply()
	if f.reads != 1 || len(cache.entries) != 0 {
		t.Fatal("closed work read or published")
	}
	cache.image(f.file.Path)
	f.run()
	f.apply()
	if cache.image(f.file.Path) == nil {
		t.Fatal("reopened cache stalled")
	}
	cache.begin(t.Context(), f.services, scope{node: f.services.Node, project: f.key.project}, "second")
	if len(cache.entries) != 0 {
		t.Fatal("host change retained thumbnail")
	}
}

func TestPreviewNoWorktreeFallback(t *testing.T) {
	f := newPreviewFixture(t, protocol.NodeID{2})
	var cache previewCache
	defer cache.close()
	f.snap.Worktrees = f.snap.Worktrees[:2]
	cache.begin(t.Context(), f.services, f.key, "first")
	cache.image(f.file.Path)
	f.run()
	f.apply()
	if cache.image(f.file.Path) != nil || f.worker != nil || f.reads != 0 {
		t.Fatal("unavailable image fell back or retried immediately")
	}
	// Simulate expiry after reconnecting without sleeping or scheduling timers.
	cache.entries[f.file.Path] = previewEntry{}
	f.snap.Worktrees = f.snap.Worktrees[:3]
	cache.image(f.file.Path)
	f.run()
	f.apply()
	if cache.image(f.file.Path) == nil || f.reads != 1 {
		t.Fatal("transient failure did not recover")
	}
}

func TestPreviewRejectsMismatchedResponse(t *testing.T) {
	f := newPreviewFixture(t, protocol.NodeID{2})
	var cache previewCache
	defer cache.close()
	f.services.ExecuteOn = func(context.Context, protocol.NodeID, protocol.Request) (protocol.Output, error) {
		file := f.file
		file.Path = "another.png"
		return protocol.Output{Kind: "file_image", Data: file}, nil
	}
	cache.begin(t.Context(), f.services, f.key, "first")
	cache.image(f.file.Path)
	f.run()
	f.apply()
	if cache.image(f.file.Path) != nil {
		t.Fatal("accepted unrelated image")
	}
}

func TestPreviewSamePathMetadata(t *testing.T) {
	f := newPreviewFixture(t, protocol.NodeID{2})
	var cache previewCache
	defer cache.close()
	name := f.file.Path
	cache.begin(t.Context(), f.services, f.key, "canvas")
	cache.image(name)
	f.run()
	f.apply()
	initial := cache.image(name)
	if initial == nil || f.lists != 1 || f.reads != 1 {
		t.Fatal("initial load failed")
	}
	for i := range 2 {
		if i == 1 {
			f.modified++
			f.file.InlineData[0].Data = previewPNG(t, 7, 8)
		}
		e := cache.entries[name]
		e.retry = time.Time{}
		cache.entries[name] = e
		cache.listing.until = time.Time{}
		cache.begin(t.Context(), f.services, f.key, "canvas")
		if f.worker != nil || cache.image(name) != initial {
			t.Fatal("eager load or flicker during metadata check")
		}
		f.run()
		f.apply()
		if f.lists != 2+i || f.reads != 1+i {
			t.Fatalf("metadata checks %d, image reads %d", f.lists, f.reads)
		}
	}
	got := cache.image(name).(*ui.Bitmap)
	if w, h := got.Size(); w != 7 || h != 8 {
		t.Fatalf("stale same-path image: %dx%d", w, h)
	}
}

func TestPreviewRechecksSiblingsTogether(t *testing.T) {
	f := newPreviewFixture(t, protocol.NodeID{2})
	f.siblings = []string{"first.png", "second.png", "third.png"}
	var cache previewCache
	defer cache.close()
	cache.begin(t.Context(), f.services, f.key, "canvas")
	for _, name := range f.siblings {
		f.file.Path = name
		cache.image(name)
		f.run()
		f.apply()
	}
	if f.lists != 1 || f.reads != 3 {
		t.Fatal("sibling metadata was not shared")
	}
	cache.listing.until = time.Time{}
	for name, e := range cache.entries {
		e.retry = time.Time{}
		cache.entries[name] = e
	}
	f.modified++
	f.file.Path = "second.png"
	cache.begin(t.Context(), f.services, f.key, "canvas")
	cache.image("first.png")
	f.run()
	f.apply()
	if f.lists != 2 || f.reads != 3 {
		t.Fatal("unchanged sibling downloaded again")
	}
	cache.image("third.png")
	if f.worker != nil {
		t.Fatal("scheduled redundant sibling metadata check")
	}
	cache.image("second.png")
	f.run()
	f.apply()
	if f.lists != 2 || f.reads != 4 {
		t.Fatal("changed image did not reuse sibling metadata")
	}
}

func TestPreviewRefreshRejectsPendingResult(t *testing.T) {
	f := newPreviewFixture(t, protocol.NodeID{2})
	var cache previewCache
	cache.refresh()
	cache.begin(t.Context(), f.services, f.key, "canvas")
	cache.image(f.file.Path)
	f.run()
	owner := cache.ctx
	redraws := 0
	cache.repaint = func() { redraws++ }
	cache.refresh()
	if redraws != 1 {
		t.Fatal("refresh did not request repaint for the same path")
	}
	f.apply()
	if owner.Err() == nil || len(cache.entries) != 0 || cache.listing.stamps != nil || f.worker != nil {
		t.Fatal("refresh did not invalidate pending work lazily")
	}
	for i := range 2 {
		f.file.InlineData[0].Data = previewPNG(t, 9+i, 2)
		if cache.image(f.file.Path) != nil {
			t.Fatal("refresh kept stale image")
		}
		f.run()
		f.apply()
		if w, _ := cache.image(f.file.Path).(*ui.Bitmap).Size(); w != 9+i {
			t.Fatal("did not reload despite manual refresh")
		}
		if cache.wake == nil {
			t.Fatal("visible card did not schedule revalidation")
		}
		cache.refresh()
		if cache.wake != nil {
			t.Fatal("refresh retained timer")
		}
	}
	cache.close()
	cache.refresh()
	if cache.ctx != nil || cache.listing.stamps != nil {
		t.Fatal("refresh revived closed cache")
	}
}

func TestPreviewOverflowConvergesAcrossFrames(t *testing.T) {
	f := newPreviewFixture(t, protocol.NodeID{2})
	var cache previewCache
	defer cache.close()
	for i := range previewEntries * 2 {
		f.siblings = append(f.siblings, fmt.Sprintf("%d.png", i))
	}
	for _, offset := range []int{0, previewEntries / 2} {
		for frame := range previewEntries * 2 {
			cache.begin(t.Context(), f.services, f.key, "canvas")
			for _, name := range f.siblings[offset:] {
				idle := f.worker == nil
				cache.image(name)
				cache.image(name) // shared paths do not consume additional slots
				if idle && f.worker != nil {
					f.file.Path = name
				}
			}
			if len(cache.entries) > previewEntries || len(cache.visible) != previewEntries {
				t.Fatal("exceeded cache or visibility budget")
			}
			if f.worker != nil {
				if frame >= previewEntries {
					t.Fatal("continued loading after reaching visible capacity")
				}
				f.run()
				f.apply()
			}
		}
		for _, name := range f.siblings[offset : offset+previewEntries] {
			if cache.entries[name].src == nil {
				t.Fatalf("missing visible image %s", name)
			}
		}
		if f.lists != 1 || f.reads != previewEntries+offset {
			t.Fatalf("redundant requests: %d directory, %d image", f.lists, f.reads)
		}
	}
}

func TestPreviewVisibleSetBound(t *testing.T) {
	f := newPreviewFixture(t, protocol.NodeID{2})
	var cache previewCache
	defer cache.close()
	cache.begin(t.Context(), f.services, f.key, "first")
	for i := range previewEntries {
		f.file.Path = fmt.Sprintf("%d.png", i)
		cache.image(f.file.Path)
		f.run()
		f.apply()
	}
	f.file.Path = "extra.png"
	cache.image(f.file.Path)
	if len(cache.entries) != previewEntries || f.worker != nil {
		t.Fatal("churned visible set")
	}
	cache.begin(t.Context(), f.services, f.key, "first")
	cache.image("0.png")
	cache.image(f.file.Path)
	f.run()
	f.apply()
	if len(cache.entries) != previewEntries || cache.image("0.png") == nil || cache.image(f.file.Path) == nil {
		t.Fatal("did not replace offscreen entry")
	}
}
