//go:build mygo1

package settings

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
)

func TestUpdatesRendersSingleLineTitleAndMarkdownReleaseNotes(t *testing.T) {
	m := NewModel(preview.SettingsData())
	m.Live = true
	m.Version = "0.3.1"
	m.UpdateActions = &UpdateActions{
		Check:    func() {},
		Download: func() {},
		Cancel:   func() {},
		Install:  func() {},
		Restart:  func() {},
	}
	m.Updater = Updater{
		State:   UpdateAvailable,
		Version: "0.3.3",
		Notes:   "## Highlights\n\n- **End-to-end P2P** latency probe\n- Faster mobile transitions",
	}
	tt := ui.NewTester(func() { c := ui.Current(); updates(c, m) }, 900, 700)
	tt.SetLocale("zh-CN")
	tt.Frame()
	if !tt.HasText("可更新至 0.3.3") {
		t.Fatalf("missing zh-CN single-line update title: %q", tt.Texts())
	}
	if !tt.HasText("0.3.1") {
		t.Fatalf("missing current version badge: %q", tt.Texts())
	}
	if !tt.HasText("更新内容") || !tt.HasText("Highlights") || !tt.HasText("End-to-end P2P") {
		t.Fatalf("missing rendered Markdown release notes: %q", tt.Texts())
	}
}
