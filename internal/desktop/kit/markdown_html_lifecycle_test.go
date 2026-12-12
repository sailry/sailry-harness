package kit

import (
	"fmt"
	"runtime"
	"strings"
	"sync"
	"testing"
	"weak"
)

func TestHTMLBlockCacheLifecycle(t *testing.T) {
	const workers, revisions = 8, 24
	var retired [workers][revisions]weak.Pointer[htmlChunk]
	var group sync.WaitGroup
	for worker := range workers {
		group.Go(func() {
			var cache htmlBlockCache
			for revision := range revisions {
				label := fmt.Sprintf("block-%d-%d", worker, revision)
				source := "<p>" + label + strings.Repeat("x", 32<<10) + "</p>"
				chunks := cache.convert(source)
				if len(chunks) != 1 || !strings.HasPrefix(chunks[0].markdown, label) {
					t.Errorf("wrong HTML conversion for %s", label)
					return
				}
				again := cache.convert(source)
				if len(again) != 1 || &again[0] != &chunks[0] {
					t.Errorf("reconverted unchanged HTML for %s", label)
					return
				}
				retired[worker][revision] = weak.Make(&chunks[0])
			}
		})
	}
	group.Wait()
	runtime.GC()
	var live, size int
	for _, block := range retired {
		for _, ref := range block {
			if chunk := ref.Value(); chunk != nil {
				live++
				size += len(chunk.markdown)
			}
		}
	}
	if live != 0 {
		t.Fatalf("retained %d closed HTML conversions (%d bytes of Markdown)", live, size)
	}
}
