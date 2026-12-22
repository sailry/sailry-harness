package conversation

import (
	"bytes"
	"fmt"
	"image"
	"io"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

type videoActions struct {
	Actions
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
			mounted := map[string]ui.Element{}
			state.resolveVideo = func(stage ui.Element, _ string, f File) (*ui.VideoPlayer, bool) {
				mounted[f.ID] = stage
				return nil, true
			}
			w := ui.NewTesterWith(func() {
				c := ui.Current()
				theme.Apply(c, "", theme.Dark)
				ui.Dynamic(func() {
					ui.Column().Style(style.Size(style.Fill)).Children(func() { state.blocks(c, "turn", blocks, false, false, false, AwaitingResponse, actions) })
				})
			}, float32(tc.width), 500, ui.TesterOptions{Preferences: ui.Preferences{ReduceMotion: true}})
			w.SetLocale("en")
			for range 4 {
				w.Frame()
			}
			stages := map[string]ui.Rect{}
			for id, stage := range mounted {
				stages[id] = stage.LayoutBounds()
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

type previewFrame struct{}

func (previewFrame) Next() (ui.VideoFrame, error) {
	return ui.VideoFrame{Image: image.NewRGBA(image.Rect(0, 0, 16, 9)), Duration: time.Hour}, nil
}
func (previewFrame) Rewind() error { return io.ErrUnexpectedEOF }

func TestVideoControlTracksPlaybackDuringOutput(t *testing.T) {
	player, err := ui.NewVideoPlayer(previewFrame{})
	if err != nil {
		t.Fatal(err)
	}
	defer player.Close()
	player.Pause()
	s, a := New(), &movingFeed{}
	a.generation, a.revision = 1, 1
	var starts int
	session := &Session{ResolveVideo: func(ui.Element, string, File) (*ui.VideoPlayer, bool) { starts++; return player, false }}
	turns := []Turn{{ID: "active", User: "Render", Reply: Reply{Status: Running, Phase: Generating, Blocks: []Block{
		{Kind: ToolsBlock, Calls: []Call{{ID: "render", Name: "generate_video", Label: "Render clip"}}},
		{Kind: ImagesBlock, Images: []Image{{ID: "poster", Name: "Poster", Width: 80, Height: 60}}},
		{Kind: FilesBlock, Files: []File{{ID: "video", Path: "movie.mp4", Mime: "video/mp4"}}},
		{Text: "Output"},
	}}}}
	tt := uitest.New(func(c *ui.Context) { theme.Apply(c, "", theme.Light); View(c, s, "chat", turns, session, a) }, 920, 1100, 1, "en", uitest.Quiet)
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.Frame()
	tt.Frame()
	play, ok := tt.AccessByRole(ui.RoleButton, "movie.mp4")
	if !ok {
		t.Fatalf("video not mounted: %q", tt.Texts())
	}
	center := play.Bounds.Center()
	tt.MoveTo(center)
	tt.Frame()
	icon := func() []byte {
		frame := tt.Image()
		x, y := int(center.X), int(center.Y)
		if !image.Rect(x-10, y-10, x+10, y+10).In(frame.Bounds()) {
			t.Fatalf("player outside viewport %v", center)
		}
		var pixels []byte
		for i := y - 10; i < y+10; i++ {
			start := frame.PixOffset(x-10, i)
			pixels = append(pixels, frame.Pix[start:start+80]...)
		}
		return pixels
	}
	paused := icon()
	tt.ClickAt(center)
	tt.Frame()
	if !player.Playing() || bytes.Equal(paused, icon()) {
		t.Fatal("play did not change the control to pause under the pointer")
	}
	for range 6 {
		a.generation++
		turns[0].Reply.Blocks[3].Text += " next"
		turns[0].Controls.NoEdit = !turns[0].Controls.NoEdit
		checkRowRefresh(t, tt, false, func() { s.UpdateSession("chat", turns, session, a) })
	}
	if starts != 1 || !player.Playing() {
		t.Fatalf("output restarted playback %d times", starts)
	}
	player.Pause()
	tt.Frame()
	if !bytes.Equal(paused, icon()) {
		t.Fatal("pause did not restore the play control")
	}
	player.Seek(time.Second)
	tt.Frame()
	if !tt.HasText(i18n.In("en", "artifact_preview_failed")) || !tt.HasText("movie.mp4") {
		t.Fatal(tt.Texts())
	}
}
