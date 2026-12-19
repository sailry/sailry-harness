//go:build !mygo1

package live

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
)

type windowRole = ui.Role

func notifyWindow(*shell.App) {}
func clickWindowControl(window *ui.Tester, field ui.AccessInfo) {
	window.ClickAt(field.Bounds.X+field.Bounds.W/2, field.Bounds.Y+field.Bounds.H/2)
}
func windowText(c *ui.Context, text string)   { ui.Text(c, text) }
func windowRow(c *ui.Context, draw func())    { ui.Row(c).Children(draw) }
func windowColumn(c *ui.Context, draw func()) { ui.Column(c).Fill().Children(draw) }
func windowAbove(c *ui.Context, label string, height float32, fill bool) {
	button := ui.ButtonBase(c.Key(label)).Label(label).Height(height)
	if fill {
		button.FillWidth()
	}
}
func windowToolbar(extra string) func(*ui.Context) {
	return func(c *ui.Context) {
		ui.Row(c.Key("options")).Gap(4).AlignItems(ui.Center).Children(func() {
			ui.ButtonBase(c.Key("project")).Label("Studio project").Size(80, 32)
			ui.ButtonBase(c.Key("format")).Label("Studio format").Size(70, 32)
			ui.ButtonBase(c.Key("extra")).Label(extra).Size(32, 32)
		})
	}
}

func mountFixtureWindow(t testing.TB, view func(*ui.Context), width, height int, locale string, opts ui.TesterOptions) *ui.Tester {
	t.Helper()
	tt := ui.NewTesterWith(view, width, height, opts)
	if locale != "" {
		tt.SetLocale(locale)
	}
	return tt
}

func windowSurface(r *Runtime, render func(*ui.Context)) func(*ui.Context) {
	return func(c *ui.Context) {
		r.drain(c)
		if render != nil {
			render(c)
		}
	}
}

func closeLiveTester(testing.TB, *ui.Tester) {}

const retainedTerminalView = false

func renderWindowResources(c *ui.Context, terminal view.Terminal, conversation view.Conversation) {
	terminal.Render(c.Key("terminal"))
	conversation.Header(c.Key("conversation"), "Conversation")
}
func windowHeaderFixture(t *testing.T, draw func(*ui.Context)) (*ui.Tester, func()) {
	return mountFixtureWindow(t, draw, 480, 320, "", ui.TesterOptions{}), func() {}
}

func toolbarSurface(r *Runtime, render func(*ui.Context)) func(*ui.Context) {
	return windowSurface(r, render)
}
