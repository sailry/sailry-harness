package pdfrender

import (
	"image"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"testing/synctest"
	"time"
)

func TestPDFRendererIdle(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "localmodels", "ocr", "testdata", "shapes.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		var r pdfRenderer
		open := func() *PDF {
			doc, err := r.open(t.Context(), data)
			if err != nil {
				t.Fatal(err)
			}
			return doc
		}
		heap := func() int64 {
			runtime.GC()
			var stats runtime.MemStats
			runtime.ReadMemStats(&stats)
			return int64(stats.HeapAlloc)
		}
		before := heap()
		first := open()
		pool := r.pool
		first.Close()
		warm := heap()
		time.Sleep(rendererIdleTimeout / 2)
		doc := open()
		if r.pool != pool {
			t.Fatal("recompiled a warm renderer")
		}
		first.Close() // A stale close must not release the new document.
		time.Sleep(2 * rendererIdleTimeout)
		if r.idle != nil || r.pool != pool {
			t.Fatal("active document was scheduled for eviction")
		}
		closed := make(chan struct{})
		err := doc.WithPage(0, 64, func(image.Image) {
			if doc.mu.TryLock() {
				doc.mu.Unlock()
				t.Error("close not excluded while consuming renderer-owned pixels")
			}
			go func() {
				doc.Close()
				close(closed)
			}()
		})
		if err != nil {
			t.Fatal(err)
		}
		<-closed
		if _, err := doc.RenderImage(0, 64); err == nil {
			t.Fatal("render after close succeeded")
		}
		time.Sleep(rendererIdleTimeout / 2)
		if _, err := r.open(t.Context(), []byte("invalid")); err == nil {
			t.Fatal("opened invalid PDF")
		}
		time.Sleep(rendererIdleTimeout/2 + time.Second)
		synctest.Wait()
		if r.pool != pool {
			t.Fatal("old deadline evicted the reused pool")
		}
		time.Sleep(rendererIdleTimeout)
		synctest.Wait()
		if r.pool != nil || r.idle != nil {
			t.Fatal("failed open retained the pool after idle timeout")
		}
		if instance, err := pool.GetInstanceWithContext(t.Context()); err == nil {
			instance.Close()
			t.Fatal("idle pool still accepts instances")
		}
		idle := heap()
		t.Logf("post-GC heap vs baseline: warm %+d B, expired %+d B", warm-before, idle-before)
		again := open()
		if _, err := again.RenderImage(0, 64); err != nil {
			t.Fatal(err)
		}
		again.Close()
		time.Sleep(rendererIdleTimeout + time.Second)
		synctest.Wait()
		if r.pool != nil {
			t.Fatal("reopened pool did not expire")
		}
	})
}
