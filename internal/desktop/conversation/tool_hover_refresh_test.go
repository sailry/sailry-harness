package conversation

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestToolHoverRetainsSummaryAndGlyphs(t *testing.T) {
	calls := []Call{
		{ID: "find", Name: "find_tools", Label: "工具查找", Detail: "media", Output: &Output{Text: "found"}},
		{ID: "video", Name: "generate_video", Label: "视频生成", Detail: "movie", Output: &Output{Text: "generated"}},
	}
	for i := 1; i <= 4; i++ {
		calls = append(calls, Call{ID: fmt.Sprint(i), Name: "run_command", Label: "命令", Detail: fmt.Sprintf("command %d", i), Output: &Output{Text: "done", Command: true}})
	}
	s := New()
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(style.Size(style.Fill), style.Padding(16), style.Background(func() style.Color { return theme.Of(c).Background })).Children(func() {
			ui.Dynamic(func() { s.tools(c, calls, true) })
		})
	}, 780, 620)
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.SetLocale("zh-CN")
	tt.Frame()
	hover := func(text string) {
		t.Helper()
		rest := ui.Point{X: 770, Y: 610}
		tt.MoveTo(rest)
		tt.Advance(time.Second)
		tt.Frame()
		bounds, ok := tt.Find(text)
		if !ok {
			t.Fatalf("missing %q: %q", text, tt.Texts())
		}
		before := len(tt.Remakes())
		frame := func() []byte {
			img := tt.Image()
			var pix []byte
			for y := int(bounds.Y); y < int(bounds.Y+bounds.H); y++ {
				pix = append(pix, img.Pix[img.PixOffset(int(bounds.X), y):img.PixOffset(int(bounds.X+bounds.W), y)]...)
			}
			return pix
		}
		ink := func(pix []byte) int {
			total := 0
			for _, v := range pix {
				total += 255 - int(v)
			}
			return total
		}
		base := frame()
		restingInk := ink(base)
		// A color transition may interpolate to the stronger hover ink.
		// It must not dim the text first by replaying its entrance.
		checkTransition := func() {
			t.Helper()
			for _, ms := range []int{0, 16, 32, 64, 128, 260} {
				tt.Advance(time.Duration(ms) * time.Millisecond)
				if got := ink(frame()); got*100 < restingInk*98 {
					t.Fatalf("transient fade on %q: ink %d, resting %d", text, got, restingInk)
				}
			}
		}
		for range 3 {
			tt.MoveTo(bounds.Center())
			tt.Frame()
			checkTransition()
			if bytes.Equal(base, frame()) {
				t.Fatalf("hover did not tint %q", text)
			}
			tt.MoveTo(rest)
			tt.Frame()
			checkTransition()
			if !bytes.Equal(base, frame()) {
				t.Fatalf("unstable resting pixels for %q", text)
			}
		}
		for _, r := range tt.Remakes()[before:] {
			if r.Remade() && strings.Contains(r.At, "/conversation/tools.go:") {
				t.Errorf("hover on %q remade %d nodes at %s", text, r.Made, r.At)
				break
			}
		}
	}
	const group = "工具查找，视频生成，运行 4 条命令"
	hover(group)
	if err := tt.Click(group); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, text := range []string{"工具查找", "视频生成", "命令", "×4", "command 4"} {
		hover(text)
	}
	if err := tt.Click("命令"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	hover("command 1")
	if err := tt.Click("command 1"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("done") {
		t.Fatalf("missing command output after hover: %q", tt.Texts())
	}
}
