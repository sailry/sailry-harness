package markdown

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
	"unsafe"
	"weak"

	"github.com/egoist/mygo/ui"
)

// A live host publishes a new immutable source string for each delta. A small
// retained text span must not pin the entire old reply every time it grows.
func TestStreamReleasesOldSources(t *testing.T) {
	source := ui.NewSignal("")
	opts := &Options{}
	done := ui.NewSignal(false)
	var v *ViewElement
	tt := ui.NewTesterWith(func() { v = Stream(source, done, opts) }, 760, 480, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
	defer tt.Close()
	sample := func() uint64 {
		runtime.GC()
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return m.HeapAlloc
	}
	// Each step owns its own prefix, just as it does after a new publication.
	previous := ""
	var baseline uint64
	var sources []weak.Pointer[byte]
	for i := range 96 {
		previous += fmt.Sprintf("paragraph %03d %s\n\n", i, strings.Repeat("q", 2048))
		source.Set(previous)
		sources = append(sources, weak.Make(unsafe.StringData(previous)))
		tt.Frame()
		if i == 31 {
			baseline = sample()
		}
	}
	if v.st.doc.Source() != previous || len(v.st.elems) < 90 {
		t.Fatalf("stream incomplete, mounted spans: %d", len(v.st.elems))
	}
	live := sample()
	t.Logf("32 to 96 paragraphs: post-GC Go heap %d to %d KiB, source %d KiB", baseline>>10, live>>10, len(previous)>>10)
	// The growing number of shaped glyphs is legitimate. Count the actual
	// superseded backing strings instead of treating the whole heap as text.
	var retained int
	for _, ref := range sources[:len(sources)-1] {
		if ref.Value() != nil {
			retained++
		}
	}
	t.Logf("historical source buffers still reachable: %d of %d", retained, len(sources)-1)
	if retained > 1 {
		t.Errorf("%d previous source buffers still held", retained)
	}
	source.Set("Replacement")
	tt.Frame()
	if !tt.HasText("Replacement") {
		t.Fatal("correction not rendered")
	}
}
