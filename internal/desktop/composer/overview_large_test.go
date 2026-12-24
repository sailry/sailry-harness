package composer

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestOverviewLargeInventory(t *testing.T) {
	for _, mode := range []string{"grid", "list", "detail"} {
		t.Run(mode, func(t *testing.T) {
			s := OverviewState{Docked: true}
			s.historyScroll = ui.NewScrollState()
			o := &Overview{Session: true, ResolveThumbnail: func(id string, detail bool) *conversation.Image { return &conversation.Image{ID: id} }}
			for i := range 1201 {
				id := fmt.Sprintf("asset-%04d.png", i)
				o.Output = append(o.Output, OverviewAsset{ID: id, Name: id, Picture: true})
			}
			if mode == "list" {
				s.galleryList().Set(true)
			}
			if mode == "detail" {
				s.openDetail(o, o.Output[0], false)
			}
			tt := uitest.Fast(func(c *ui.Context) { theme.Apply(c, "", theme.Light); OverviewPanel(c, &s, o) }, 358, 550, "en")
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			for range 4 {
				tt.Frame()
			}
			scroll := s.historyScroll
			if mode == "detail" {
				scroll = s.detailScroll
			}
			made := tt.Stats().Made
			for range 10 {
				s.Publish()
				tt.Frame()
			}
			if tt.Stats().Made != made {
				t.Fatal("unchanged overview remounted inventory")
			}
			if _, ok := tt.AccessByRole(ui.RoleButton, o.Output[600].Name); made >= len(o.Output) || ok {
				t.Fatal("mounted offscreen inventory")
			}
			for _, fraction := range []float32{0.5, 0.1, 0.8, 0.3, 0.9, 0} {
				scroll.ScrollTo(0, scroll.MaxY()*fraction)
				for range 4 {
					tt.Frame()
				}
			}
			if _, ok := tt.AccessByRole(ui.RoleButton, o.Output[600].Name); ok {
				t.Fatal("past rows remained mounted")
			}
			scroll.ScrollTo(0, scroll.MaxY())
			for range 4 {
				tt.Frame()
			}
			bottom := scroll.Y()
			if err := tt.Click(o.Output[len(o.Output)-1].Name); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if s.detailID != o.Output[len(o.Output)-1].ID {
				t.Fatal("last picture not selected")
			}
			if mode != "detail" {
				tt.Key(0, ui.KeyEscape)
				for range 4 {
					tt.Frame()
				}
				if scroll.Y() != bottom || !tt.Focused(o.Output[len(o.Output)-1].Name) {
					t.Fatalf("lost position or focus, at %v want %v", scroll.Y(), bottom)
				}
			}
		})
	}
}
