package panel

import (
	"image/color"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

func TestHistoryCardFollowsThemeWithoutReopening(t *testing.T) {
	cp := preview.Checkpoint{ID: "step", Turn: "Checkpoint", Time: preview.Now, Added: 2, Removed: 1}
	s := New(&preview.Workspace{Checkpoints: []preview.Checkpoint{cp}})
	mode := ui.NewSignal[theme.Mode](theme.Light)
	generation := ui.NewSignal(0)
	mounts := 0
	tt := ui.NewTesterWith(func() {
		c := ui.Current()
		i18n.Bind(c, nil)
		ui.Effect(func() { theme.Apply(c, "", mode.Get()) })
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			ui.DynamicOn(generation.Get, func(int) {
				mounts++
				s.history(c)
			})
		})
	}, 480, 240, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true, ReduceMotion: true}})
	defer tt.Close()
	pixel := func() color.RGBA {
		t.Helper()
		tt.Frame()
		turn, ok := tt.Find(cp.Turn)
		if !ok {
			t.Fatalf("missing checkpoint: %v", tt.Texts())
		}
		// Sample the card padding between the title and the left border.
		return tt.Image().RGBAAt(int(turn.X)-6, int(turn.Center().Y))
	}
	light := pixel()
	mode.Set(theme.Dark)
	retained := pixel()
	if mounts != 1 {
		t.Fatal("theme change remounted the History view")
	}
	generation.Set(1)
	rebuilt := pixel()
	if mounts != 2 || light == rebuilt || retained != rebuilt {
		t.Fatalf("history card: light=%v retained dark=%v rebuilt dark=%v mounts=%d", light, retained, rebuilt, mounts)
	}
	tt.SetLocale("zh-CN")
	tt.Frame()
	if mounts != 2 || !tt.HasExactText(i18n.In("zh-CN", "turn_changes_undo_all")) {
		t.Fatalf("translated history: mounts=%d texts=%q", mounts, tt.Texts())
	}
	if reads := tt.Untracked(); len(reads) != 0 {
		t.Errorf("untracked history reads: %v", reads)
	}
}
