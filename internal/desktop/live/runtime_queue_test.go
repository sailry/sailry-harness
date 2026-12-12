package live

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"

	"github.com/sailry/sailry-harness/internal/desktop/conversation"
)

func TestConcurrentWindowWakesUseInvalidation(t *testing.T) {
	var updates, invalidations atomic.Int32
	r := &Runtime{
		update:     func(func()) { updates.Add(1) },
		invalidate: func() { invalidations.Add(1) },
	}
	var callers sync.WaitGroup
	for range 16 {
		callers.Go(func() {
			for range 256 {
				r.changed()
			}
		})
	}
	callers.Wait()
	if updates.Load() != 0 || invalidations.Load() == 0 || !r.dirty {
		t.Fatalf("4096 notifications scheduled %d individual UI updates and %d invalidations", updates.Load(), invalidations.Load())
	}
}

func TestFilePreviewProgressBoundedBetweenFrames(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &Runtime{ctx: t.Context()}
		next := make(chan struct{})
		r.openFilePreview("test.md", func(ctx context.Context, progress func(uint64, uint64)) ([]byte, error) {
			for i := range 4096 {
				progress(uint64(i+1), 8192)
			}
			<-next
			progress(8192, 8192)
			return []byte("complete"), nil
		})
		synctest.Wait()
		if count := len(r.queue); count != 1 {
			t.Errorf("4096 progress reports queued %d deliveries", count)
		}
		drain := func() {
			for _, apply := range r.queue {
				apply(nil)
			}
			r.queue = nil
		}
		drain()
		if r.filePreview.view.Progress != 0.5 {
			t.Errorf("intermediate progress = %v", r.filePreview.view.Progress)
		}
		close(next)
		r.workers.Wait()
		drain()
		if p := r.filePreview; p.view.Progress != 1 || p.file.State != conversation.PreviewReady || p.file.Text != "complete" {
			t.Fatal("lost the final progress or preview result")
		}
		r.invalidateFilePreview(nil)
	})
}
