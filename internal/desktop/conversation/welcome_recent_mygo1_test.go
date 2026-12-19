//go:build mygo1

package conversation

import (
	style "github.com/egoist/mygo/style"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

func TestWelcomeRecentSessionsStayWithinComposerWidth(t *testing.T) {
	uitest.Parallel(t)
	st := New()
	now := time.Date(2026, 12, 3, 19, 0, 0, 0, time.UTC)
	st.Recent = []RecentSession{
		{ID: "1", Node: "local", Title: "为助手和群组右栏接入浏览器与产物预览完整链路", Place: "sailry-code-product", Updated: now.Add(-4 * time.Hour)},
		{ID: "2", Node: "local", Title: "评估助手右侧栏接入浏览器和预览功能可行性方案", Place: "sailry-code-product", Updated: now.Add(-6 * time.Hour)},
	}
	st.OpenRecent = func(RecentSession) {}
	var composerBox ui.Rect
	tt := uitest.Fast(func(c *ui.Context) {
		theme.Apply(c, "", theme.Dark)
		Welcome(c, st, func() {
			box := ui.Box().Key("composer-stub").Style(style.Width(style.Fill), style.MaxWidth(theme.ContentWidth), style.Margin(0, style.AutoMargin), style.Padding(8, 24, 16, 24)).Children(func() {
				surface := ui.Box().Key("surface").Style(style.Width(style.Fill), style.Height(88))
				ui.AfterFrame(func() { composerBox = surface.Bounds() })
			})
			_ = box
		})
	}, 1100, 720, "zh-CN")
	tt.Frame()
	tt.Frame()

	first, ok1 := tt.AccessByRole(ui.RoleButton, st.Recent[0].Title)
	second, ok2 := tt.AccessByRole(ui.RoleButton, st.Recent[1].Title)
	if !ok1 || !ok2 {
		t.Fatalf("missing recent buttons: ok1=%v ok2=%v texts=%q", ok1, ok2, tt.Texts())
	}
	if composerBox.W <= 0 {
		t.Fatalf("composer box not laid out: %+v", composerBox)
	}
	if first.Bounds.X < composerBox.X-1 || second.Bounds.X+second.Bounds.W > composerBox.X+composerBox.W+1 {
		t.Fatalf("recent cards overflow composer width: composer=%+v first=%+v second=%+v", composerBox, first.Bounds, second.Bounds)
	}
}
