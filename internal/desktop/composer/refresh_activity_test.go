package composer_test

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
)

// A press spanning a publication must finish on the original trigger. A
// replacement with identical pixels would lose the press and restart its mark.
func TestActivityRefreshKeepsRunningTriggers(t *testing.T) {
	uitest.Parallel(t)
	for _, kind := range []string{"command", "child", "indicator"} {
		t.Run(kind, func(t *testing.T) {
			uitest.Parallel(t)
			state := composer.New("")
			ctx := &composer.Context{Activity: composer.Activity{Connected: true}}
			var toggled int
			label := func(key string) string { return i18n.In("en", key) + ": " + i18n.In("en", "chat_running") }
			publish := func(version int, content string) string {
				switch kind {
				case "command":
					ctx.Activity.Commands = []composer.Command{{ID: "work", Command: content}}
					return label("background_one")
				case "child":
					ctx.Activity.Children = []conversation.Child{{ID: "child", Title: content, Status: conversation.ChildRunning}}
					return label("composer_subagent_one")
				default:
					ctx.Indicators = []composer.Indicator{{ID: "meter", Hint: "Compacting", Loading: true,
						Panel: func(c *ui.Context) { ui.Text(content) },
						Toggle: func(open bool) {
							if open {
								toggled = version
							}
						},
					}}
					return "Compacting"
				}
			}
			name := publish(1, "First detail")
			tt := trayOf(state, &owner{}, "en", func() *composer.Context { return ctx })
			defer tt.Close()
			defer uitest.CheckSignals(t, tt)
			settle(tt)
			trigger, ok := tt.AccessByRole(ui.RoleButton, name)
			if !ok {
				t.Fatalf("missing %q: %q", name, tt.Texts())
			}
			point := trigger.Bounds.Center()
			tt.Press(point, 0)
			publish(2, "First detail")
			state.Refresh(composer.ActivityPart)
			tt.Frame()
			state.Refresh()
			tt.Frame()
			tt.Release(point)
			settle(tt)
			if !tt.HasText("First detail") || kind == "indicator" && toggled != 2 {
				t.Fatalf("refresh replaced the trigger or retained a stale callback: version=%d, %q", toggled, tt.Texts())
			}
			publish(3, "Latest detail")
			state.Refresh()
			settle(tt)
			if !tt.HasText("Latest detail") || tt.HasText("First detail") {
				t.Fatalf("open panel did not update: %q", tt.Texts())
			}
		})
	}
}
