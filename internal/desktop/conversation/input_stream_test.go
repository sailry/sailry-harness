package conversation

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestToolBurstWithAttachedInput(t *testing.T) {
	for _, mode := range []string{"ordinary", "resources", "opening"} {
		t.Run(mode, func(t *testing.T) {
			s, session, a := New(), &Session{}, &openingImageFeed{source: "initial"}
			loads := 0
			session.ResolveImage = func(_ string, im Image) Image {
				if !im.ThumbnailFactsOnly() {
					loads++
				}
				return im
			}
			if mode != "opening" {
				a.generation, a.revision = 1, 1
			}
			turns := []Turn{{
				ID: "live", User: "Check sources",
				Images: []Image{{ID: "picture", Name: "Screenshot", Width: 128, Height: 80}},
				Files:  []File{{ID: "fixture", Path: "sample.txt"}},
				Reply:  Reply{Status: Running, Phase: ExecutingTool},
			}}
			r := &turns[0].Reply
			for i := range 27 {
				r.Blocks = append(r.Blocks, Block{Kind: ToolsBlock, Calls: []Call{{ID: fmt.Sprint(i), Name: "read_file", Label: fmt.Sprintf("Inspect %d", i)}}})
			}
			turns[0].Segments = []Segment{
				{Inputs: []Input{{ID: "live", User: "Check sources", Images: []int{0}, Files: []int{0}}}},
				{From: len(r.Blocks), Inputs: []Input{{ID: "guide", User: "Continue"}}},
			}
			r.Blocks = append(r.Blocks, Block{Text: "Progress"})
			tt := uitest.Fast(func(c *ui.Context) {
				theme.Apply(c, "", theme.Light)
				View(c, s, "chat", turns, session, a)
			}, 1050, 1900, "en")
			update := func() { s.UpdateSession("chat", turns, session, a) }
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			tt.Frame()
			tt.Frame()
			initial := loads
			if initial == 0 {
				t.Fatal("missing thumbnail")
			}
			for i := range 6 {
				if mode == "resources" {
					a.revision++
					before := len(tt.Remakes())
					update()
					tt.Frame()
					for _, rec := range tt.Remakes()[before:] {
						if rec.Remade() {
							t.Fatalf("unrelated resources replaced mounted content: %+v", rec)
						}
					}
				}
				if mode != "opening" {
					a.generation++
				}
				label := fmt.Sprintf("Read batch %d", i)
				calls := make([]Call, 4)
				for j := range calls {
					calls[j] = Call{ID: fmt.Sprintf("%d:%d", i, j), Name: "read_file", Label: label, Running: true}
				}
				r.Blocks = append(r.Blocks, Block{Kind: ToolsBlock, Calls: calls}, Block{Text: label})
				checkRowRefresh(t, tt, false, update)
				if loads != initial {
					t.Errorf("batch %d reloaded thumbnail", i)
				}
				if !tt.HasText(label) || !tt.HasText("sample.txt") {
					t.Fatal("lost content")
				}
			}
			if mode == "opening" {
				a.generation, a.revision = 1, 1
				checkRowRefresh(t, tt, false, update)
				if loads != initial {
					t.Fatal("first publication reloaded an unchanged input")
				}
			}
			a.source = "updated"
			checkRowRefresh(t, tt, false, update)
			if loads == initial {
				t.Fatal("missed changed image source")
			}
		})
	}
}
