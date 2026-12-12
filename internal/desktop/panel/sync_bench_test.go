package panel

import (
	"fmt"
	"testing"

	"github.com/sailry/sailry-harness/internal/desktop/preview"
)

func BenchmarkPanelSync(b *testing.B) {
	for _, count := range []int{4, 128} {
		b.Run(fmt.Sprintf("%d-tabs", count), func(b *testing.B) {
			s := NewSample(&preview.Workspace{})
			pr := NewProjects(s.Data).Of("fixture")
			for i := range count {
				s.Show(Tab{Kind: Files, ID: fmt.Sprintf("entry-%03d.go", i)})
			}
			s.Sync(pr)
			b.ReportAllocs()
			for b.Loop() {
				s.Sync(pr)
			}
			if len(s.Tabs) != count {
				b.Fatalf("synced %d of %d tabs", len(s.Tabs), count)
			}
		})
	}
}
