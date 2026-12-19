//go:build mygo1

package live

import (
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
)

type windowRole = ui.AccessRole

func notifyWindow(app *shell.App) { app.Notify() }
func clickWindowControl(window *ui.Tester, field ui.AccessInfo) {
	window.ClickAt(field.Bounds.Center())
}
func windowText(_ *ui.Context, text string) { ui.Text(text) }
func windowRow(_ *ui.Context, draw func())  { ui.Row().Children(draw) }
func windowColumn(_ *ui.Context, draw func()) {
	ui.Column().Style(style.Size(style.Fill)).Children(draw)
}
func windowAbove(_ *ui.Context, label string, height float32, fill bool) {
	button := ui.ButtonBase().Key(label).Label(label).Style(style.Height(height))
	if fill {
		button.Style(style.Width(style.Fill))
	}
}
func windowToolbar(extra string) func(*ui.Context) {
	return func(*ui.Context) {
		ui.Row().Key("options").Style(style.Gap(4), style.Align(style.Center)).Children(func() {
			ui.ButtonBase().Key("project").Label("Studio project").Style(style.Size(80, 32))
			ui.ButtonBase().Key("format").Label("Studio format").Style(style.Size(70, 32))
			ui.ButtonBase().Key("extra").Label(extra).Style(style.Size(32, 32))
		})
	}
}

func mountFixtureWindow(t testing.TB, view func(*ui.Context), width, height int, locale string, opts ui.TesterOptions) *ui.Tester {
	t.Helper()
	tt := uitest.New(view, width, height, 1, locale, opts)
	t.Cleanup(tt.Close)
	return tt
}

func windowSurface(r *Runtime, render func(*ui.Context)) func(*ui.Context) {
	if render == nil {
		return r.App.View
	}
	return runtimeTestDock(r, render)
}

func closeLiveTester(t testing.TB, tt *ui.Tester) { t.Cleanup(tt.Close) }

const retainedTerminalView = true

func renderWindowResources(c *ui.Context, terminal view.Terminal, conversation view.Conversation) {
	terminal.Render(c)
	conversation.Header(c, "Conversation")
}
func windowHeaderFixture(t *testing.T, draw func(*ui.Context)) (*ui.Tester, func()) {
	revision := ui.NewSignal(0)
	tt := mountFixtureWindow(t, func(c *ui.Context) {
		ui.Column().Children(func() { ui.DynamicOn(revision.Get, func(int) { draw(c) }) })
	}, 480, 320, "", ui.TesterOptions{})
	return tt, func() { revision.Set(revision.Peek() + 1) }
}

func toolbarSurface(r *Runtime, render func(*ui.Context)) func(*ui.Context) {
	return func(c *ui.Context) {
		r.drain(c)
		ui.OnCleanup(r.delivery.bind(c.Post, func(feeds map[string]struct{}) {
			r.drain(c)
			for id := range feeds {
				r.App.NotifySession(id)
			}
		}))
		render(c)
	}
}
