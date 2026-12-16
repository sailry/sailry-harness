package live

import (
	"encoding/base64"
	"os"
	"runtime"
	"strings"
	"testing"
	"testing/synctest"
	"weak"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Use an ordinary local file transfer. Keep the HTML and image cache live
// through the measurement, as they would be in an open WebView tab.
func TestDocumentImageMemoryStress(t *testing.T) {
	stress := os.Getenv("SAILRY_MEMORY_STRESS") != ""
	side, rounds := 32, 1
	if stress {
		side, rounds = 3072, 6
	}
	data := cardPNG(t, side, side)
	synctest.Test(t, func(t *testing.T) {
		r, transport, _ := readRecoveryFixture(t)
		transport.image = data
		requests := 0
		respond := transport.handle
		transport.handle = func(req protocol.Request) (link.Response, bool) {
			if req.Command.Kind != "download_file" {
				return respond(req)
			}
			requests++
			input, _ := detail[protocol.CommandDownloadFilePayload](req.Command.Data)
			dl := cardThumbnailDownload(input.Worktree, input.Path, protocol.StreamID{1}, transport.image)
			dl.Thumbnail = nil
			return link.Response{Output: protocol.Output{Kind: "file_download", Data: dl}}, true
		}
		desc := attachmentDescriptor{worktree: protocol.WorktreeID{1}, path: "docs/index.html"}
		var baseline uint64
		var previous weak.Pointer[documentImages]
		for i := range rounds {
			doc := newDocumentImages(t.Context(), r, desc, "v1")
			var before, after runtime.MemStats
			if stress {
				runtime.GC()
				runtime.ReadMemStats(&before)
				if previous.Value() != nil {
					t.Fatal("previous preview still owns its document cache")
				}
			}
			html := doc.inlineHTML(`<img src="pic.png"><img src="pic.png">`)
			if stress {
				runtime.GC()
				runtime.ReadMemStats(&after)
			}
			if strings.Count(html, "data:image/png;base64,"+base64.StdEncoding.EncodeToString(data)) != 2 {
				t.Fatal("incorrect embedded image")
			}
			if stress {
				if i == 0 {
					baseline = after.HeapAlloc
				}
				retained := int64(after.HeapAlloc) - int64(before.HeapAlloc)
				t.Logf("round=%d HTML allocated=%d KiB retained=%d KiB growth=%d KiB", i+1, (after.TotalAlloc-before.TotalAlloc)>>10, retained>>10, (int64(after.HeapAlloc)-int64(baseline))/1024)
				if retained > 8<<20 || after.HeapAlloc > baseline+4<<20 {
					t.Fatal("HTML retained native image pixels or previous document caches")
				}
			}
			pic, err := doc.load("pic.png")
			w, h := ui.ImageSize(pic)
			cached, again := doc.load("pic.png")
			if err != nil || again != nil || int(w) != side || int(h) != side || cached != pic || requests != i+1 {
				t.Fatalf("fallback size %v x %v, requests=%d, errors=%v %v", w, h, requests, err, again)
			}
			previous = weak.Make(doc)
			doc.cancel()
			synctest.Wait()
			transport.mu.Lock()
			transport.requests = nil
			transport.mu.Unlock()
		}
		// The header alone is valid. Body corruption must still remove the src
		// and refund the reserved bytes without affecting the alt text.
		transport.image = data[:33]
		doc := newDocumentImages(t.Context(), r, desc, "v2")
		defer doc.cancel()
		if html := doc.inlineHTML(`<img src="bad.png" alt="missing">`); strings.Contains(html, "src=") || !strings.Contains(html, `alt="missing"`) || doc.bytes != 0 {
			t.Fatalf("corrupt input retained: %q, %d bytes", html, doc.bytes)
		}
	})
	if !stress {
		return
	}
	uri := "data:image/png;base64," + base64.StdEncoding.EncodeToString(data)
	d := &documentImages{ctx: t.Context(), images: make(map[documentImageKey]*documentImage), slots: make(chan struct{}, 2), bytes: 40 << 20}
	var m, n runtime.MemStats
	runtime.ReadMemStats(&m)
	if _, err := d.load(uri); err == nil || d.bytes != 40<<20 {
		t.Fatal("accepted an image over the remaining budget")
	}
	runtime.ReadMemStats(&n)
	t.Logf("rejected image allocated=%d KiB", (n.TotalAlloc-m.TotalAlloc)>>10)
	if n.TotalAlloc-m.TotalAlloc > 8<<20 {
		t.Fatal("rejected image allocated full-size pixels")
	}
}
