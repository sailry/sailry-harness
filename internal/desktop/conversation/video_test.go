package conversation

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

type videoActions struct {
	still
	file   File
	action FileAction
}

func (a *videoActions) FileAction(f File, action FileAction) { a.file, a.action = f, action }

func TestReplyVideoCards(t *testing.T) {
	for _, tc := range []struct {
		width, count int
		slot         float32
	}{{720, 1, 426}, {720, 2, 355}, {720, 3, 233.33}, {290, 2, 176}} {
		t.Run(fmt.Sprint(tc), func(t *testing.T) {
			var blocks []Block
			for i := range tc.count {
				id := fmt.Sprint(i)
				blocks = append(blocks, Block{Kind: FilesBlock, Files: []File{{ID: id, Path: id + ".MP4", Mime: "video/mp4", Kind: OtherFile}}})
			}
			actions := &videoActions{}
			state := New()
			stages := map[string]ui.Rect{}
			state.resolveVideo = func(stage ui.Element, _ string, f File) (*ui.VideoPlayer, bool) {
				stages[f.ID] = stage.LayoutBounds()
				return nil, true
			}
			w := ui.NewTesterWith(func(c *ui.Context) {
				theme.Apply(c, "", theme.Dark)
				ui.Column(c).Fill().Children(func() { state.blocks(c, "turn", blocks, false, false, false, AwaitingResponse, actions) })
			}, tc.width, 500, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
			w.SetLocale("en")
			for range 4 {
				w.Frame()
			}
			if len(stages) != tc.count || w.HasText("video/mp4") {
				t.Fatalf("video cards: %v %q", stages, w.Texts())
			}
			for i := range tc.count {
				b := stages[fmt.Sprint(i)]
				wantX := float32(i) * (tc.slot + 10)
				if b.Y != stages["0"].Y || max(b.W-tc.slot, tc.slot-b.W, b.X-wantX, wantX-b.X) > 1 {
					t.Fatalf("card %d: %+v", i, stages)
				}
			}
			if tc.count == 1 {
				if err := w.Click(i18n.In("en", "files_open_system")); err != nil {
					t.Fatal(err)
				}
				if actions.file.ID != "0" || actions.action != OpenExternal {
					t.Fatal("unavailable preview lost its file action")
				}
			}
		})
	}
}

func TestVideoBlockTypes(t *testing.T) {
	for _, tc := range []struct {
		file  File
		video bool
	}{
		{File{Path: "clip.MP4"}, true}, {File{Mime: "video/webm; codecs=vp9"}, true},
		{File{Path: "clip.mov", Mime: "application/octet-stream"}, true},
		{File{Path: "note.mp4", Mime: "text/plain"}, false}, {File{Path: "one.pdf"}, false},
		{File{Path: "document.mp4", Document: true}, false},
	} {
		if videoBlock(Block{Kind: FilesBlock, Files: []File{tc.file}}) != tc.video {
			t.Errorf("wrong video classification: %+v", tc.file)
		}
	}
}
