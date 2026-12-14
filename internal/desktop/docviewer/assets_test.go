package docviewer

import (
	"bytes"
	"runtime"
	"testing"
	"testing/synctest"
	"time"
)

func TestBundleCacheIdle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var b bundleCache
		heap := func() int64 {
			runtime.GC()
			var stats runtime.MemStats
			runtime.ReadMemStats(&stats)
			return int64(stats.HeapAlloc)
		}
		before := heap()
		index, ok := b.get("index.html")
		if !ok || len(index) == 0 || len(b.files) != 1 {
			t.Fatal("expected only the index")
		}
		boot, ok := b.get("boot.js")
		if !ok || len(boot) == 0 {
			t.Fatal("missing boot.js")
		}
		entry := heap()
		time.Sleep(bundleIdleTimeout / 2)
		for range 8 {
			go func() {
				got, ok := b.get("index.html")
				if !ok || len(got) == 0 || &got[0] != &index[0] {
					t.Error("concurrent lookup did not reuse entry")
				}
			}()
		}
		synctest.Wait()
		time.Sleep(bundleIdleTimeout/2 + time.Second)
		synctest.Wait()
		if len(b.files) != 2 {
			t.Fatal("original deadline discarded the active entries")
		}
		if _, ok := b.get("missing-asset"); ok || len(b.files) != 2 {
			t.Fatal("miss inflated unrelated assets")
		}
		if again, ok := b.get("boot.js"); !ok || &again[0] != &boot[0] {
			t.Fatal("earlier asset not reused after miss")
		}
		afterMiss := heap()
		time.Sleep(bundleIdleTimeout + time.Second)
		synctest.Wait()
		if b.files != nil || b.idle != nil {
			t.Fatal("cache retained after timeout")
		}
		idle := heap()
		t.Logf("post-GC heap vs baseline: entry %+d B, after miss %+d B, expired %+d B", entry-before, afterMiss-before, idle-before)
		// The old response can still finish after the next burst starts.
		next, ok := b.get("index.html")
		if !ok || !bytes.Equal(next, index) || &next[0] == &index[0] {
			t.Fatal("reload changed or reused in-flight response data")
		}
		time.Sleep(bundleIdleTimeout + time.Second)
		synctest.Wait()
		if b.files != nil || b.idle != nil {
			t.Fatal("entry retained after timeout")
		}
	})
}

func BenchmarkColdViewerAssets(b *testing.B) {
	for _, path := range []string{"file-viewer/vendor/pdf/wasm/qcms_bg.wasm", "missing-asset"} {
		b.Run(path, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				var cache bundleCache
				for _, name := range []string{"index.html", "boot.js", path} {
					if _, ok := cache.get(name); ok != (name != "missing-asset") {
						b.Fatal(name)
					}
				}
				if len(cache.files) > 3 {
					b.Fatal("unrelated assets decompressed")
				}
				if cache.idle != nil {
					cache.idle.Stop()
				}
			}
		})
	}
}
