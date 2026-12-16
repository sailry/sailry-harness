//go:build (darwin || linux) && (amd64 || arm64)

package memory

import (
	"os"
	"runtime"
	"strconv"
	"syscall"
	"testing"
	"time"
)

// Run alone. This test commits physical pages and observes process-wide GC counters.
func stressBurstSize(t *testing.T) int {
	t.Helper()
	raw := os.Getenv("SAILRY_MEMORY_STRESS")
	if raw == "" {
		t.Skip("set SAILRY_MEMORY_STRESS to the temporary allocation size in MiB")
	}
	size, err := strconv.Atoi(raw)
	if err != nil || size < 640 || size > 3072 {
		t.Fatal("SAILRY_MEMORY_STRESS must be between 640 and 3072 MiB")
	}
	return size << 20
}

func stressCPU(t *testing.T) time.Duration {
	t.Helper()
	var r syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &r); err != nil {
		t.Fatal(err)
	}
	return time.Duration(r.Utime.Nano() + r.Stime.Nano())
}

func burstAndDrop(size int) runtime.MemStats {
	data := make([]byte, size)
	for i := 0; i < len(data); i += 4096 {
		data[i] = 1
	}
	runtime.KeepAlive(data)
	// Establish the same post-GC baseline before every sweep. This collection
	// is excluded from the governor's CPU, pause and collection counts.
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m
}

func stressLiveSet() []*[192]byte {
	// Keep a pointer-rich 200 MiB live set during every collection.
	live := make([]*[192]byte, 1<<20)
	for i := range live {
		live[i] = new([192]byte)
	}
	return live
}

func TestIdlePageStress(t *testing.T) {
	size := stressBurstSize(t)
	live := stressLiveSet()
	defer runtime.KeepAlive(live)
	g := NewGovernor()
	now := time.Now()
	g.now = func() time.Time { return now }
	var pages idlePages
	var baseline uint64
	releases := 0
	// Advance only the governor clock. The allocator, scavenger and GC are real.
	for i := range 8 {
		before := burstAndDrop(size)
		if i == 0 {
			baseline = before.HeapAlloc
		}
		now = now.Add(defaultInterval)
		g.sweep(&pages)
		var first, after runtime.MemStats
		runtime.ReadMemStats(&first)
		if first.NumForcedGC != before.NumForcedGC {
			t.Fatal("release on first observation")
		}
		now = now.Add(defaultInterval)
		cpu := stressCPU(t)
		start := time.Now()
		g.sweep(&pages)
		wall := time.Since(start)
		used := stressCPU(t) - cpu
		runtime.ReadMemStats(&after)
		free := after.HeapIdle - after.HeapReleased
		forced := after.NumForcedGC - first.NumForcedGC
		t.Logf("round=%d free=%d->%d MiB live=%d KiB forced=%d CPU=%v wall=%v pause=%v", i+1, (first.HeapIdle-first.HeapReleased)>>20, free>>20, after.HeapAlloc>>10, forced, used, wall, time.Duration(after.PauseTotalNs-first.PauseTotalNs))
		if forced > 1 || free > 128<<20 || after.HeapAlloc > baseline+8<<20 {
			t.Fatalf("round %d exceeded post-release memory or GC budget", i+1)
		}
		releases += int(forced)
		now = now.Add(pageReleaseCooldown)
	}
	t.Logf("forced releases=%d/8", releases)
	if releases == 0 {
		t.Fatal("no forced releases measured, check heap goal and scavenger settings")
	}
}

// Leave the Go scavenger its full production window. Unlike the accelerated
// path, this may return the pages with no governor-triggered collection.
func TestIdlePageRealTime(t *testing.T) {
	if os.Getenv("SAILRY_MEMORY_REALTIME") != "1" {
		t.Skip("set SAILRY_MEMORY_REALTIME=1 for production sweep intervals")
	}
	size := stressBurstSize(t)
	live := stressLiveSet()
	defer runtime.KeepAlive(live)
	before := burstAndDrop(size)
	g := NewGovernor()
	start := time.Now()
	cpu := stressCPU(t)
	stop := g.Start()
	defer stop()
	var m runtime.MemStats
	for _, delay := range []time.Duration{0, defaultInterval + time.Second, defaultInterval * 3 / 2, 2*defaultInterval + 5*time.Second} {
		time.Sleep(time.Until(start.Add(delay)))
		runtime.ReadMemStats(&m)
		t.Logf("elapsed=%s free=%d MiB released=%d MiB live=%d KiB forced=%d CPU=%v pause=%v", delay, (m.HeapIdle-m.HeapReleased)>>20, m.HeapReleased>>20, m.HeapAlloc>>10, m.NumForcedGC-before.NumForcedGC, stressCPU(t)-cpu, time.Duration(m.PauseTotalNs-before.PauseTotalNs))
	}
	if m.NumForcedGC-before.NumForcedGC > 1 || m.HeapIdle-m.HeapReleased >= retainedFreeBytes || m.HeapAlloc > before.HeapAlloc+8<<20 {
		t.Fatal("memory did not settle within two background sweeps or redundant GC occurred")
	}
}
