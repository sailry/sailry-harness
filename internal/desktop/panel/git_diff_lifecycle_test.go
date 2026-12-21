package panel

import (
	"fmt"
	"runtime"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func TestResourceChangesScrollToLastPath(t *testing.T) {
	pr := NewLiveProject("fixture", &viewmodel.Workspace{}, &Actions{})
	for i := range 30 {
		pr.Data.Changes = append(pr.Data.Changes, viewmodel.FileChange{Path: fmt.Sprintf("dir/file%d", i)})
	}
	var opened string
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(style.Width(style.Fill), style.Height(200)).Children(func() {
			pr.GitRepository(c, true, false, func(path string) { opened = path }, nil)
		})
	}, 320, 260)
	defer tt.Close()
	tt.Frame()
	img := tt.Image()
	for y := 205; y < 250; y++ {
		for x := 10; x < 150; x++ {
			if img.RGBAAt(x, y) != img.RGBAAt(0, y) {
				t.Fatalf("file painted outside the viewport at %d,%d", x, y)
			}
		}
	}
	tt.Scroll(ui.Point{X: 120, Y: 100}, 0, 1000)
	tt.Frame()
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	last, ok := tt.AccessByRole(ui.RoleTreeItem, "file29")
	b := last.Bounds
	if !ok || b.Y < 0 || b.H != rowHeight || b.Y+b.H > 200 {
		t.Fatalf("last path is not fully visible: %v", b)
	}
	tt.ClickAt(ui.Point{X: b.X + b.W/2, Y: b.Y + b.H/2})
	tt.Frame()
	if opened != "dir/file29" {
		t.Fatalf("opened %q instead of the last path", opened)
	}
}

func BenchmarkWorkspaceDiffPathChurn(b *testing.B) {
	pr := NewLiveProject("fixture", &viewmodel.Workspace{}, &Actions{})
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		path := fmt.Sprintf("folder-%07d/entry.bin", i)
		pr.Git.Show(path)
		pr.Data.Changes = []viewmodel.FileChange{{Path: path, Diff: viewmodel.DiffState{Scope: "all", Binary: true, Size: 4096}}}
		pr.Git.Close(path)
	}
	b.StopTimer()
	runtime.GC()
	runtime.ReadMemStats(&after)
	b.ReportMetric(float64(int64(after.HeapAlloc)-int64(before.HeapAlloc)), "live-delta-B")
	b.ReportMetric(float64(len(pr.Data.Changes)), "current-changes")
	runtime.KeepAlive(pr)
}
