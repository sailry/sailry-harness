//go:build !mygo1

package live

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

const runtimeTestOption = ui.RoleOption

func runtimeTestFrame(run func()) { run() }
func runtimeTestToasts(c *ui.Context, report func(ui.Element, []ui.Toast)) {
	ui.ToastViewportBase(c, report)
}
func runtimeTestMenu(c *ui.Context, build func(*ui.Menu)) {
	ui.ButtonBase(c.Key("project-menu")).Label("Project menu").Size(160, 28).ContextMenu(build)
}
func runtimeTestClick(tt *ui.Tester, x, y float32)      { tt.ClickAt(x, y) }
func runtimeTestMove(tt *ui.Tester, x, y float32)       { tt.Move(x, y) }
func runtimeTestScroll(tt *ui.Tester, x, y, dy float32) { tt.Scroll(x, y, 0, dy) }
func runtimeTestFile(c *ui.Context, _ *shell.App, label string, selectFile func()) {
	ui.Button(c.Key(label), label).OnClick(selectFile)
}
func runtimeTestResource(_ *shell.App, render func()) { render() }
func runtimeTestDock(r *Runtime, render func(*ui.Context)) func(*ui.Context) {
	return func(c *ui.Context) {
		r.drain(c)
		windowColumn(c, func() { render(c) })
		r.finishFrame()
	}
}
func runtimeTestProvider(c *ui.Context, r *Runtime) {
	r.drain(c)
	id := r.App.FocusedConversation()
	cv, state := r.App.Data.Find(id), r.App.Composer(id)
	ui.Column(c).Fill().Justify(ui.End).Children(func() {
		ctx, actions := r.App.Hooks.Conversation(c, cv, state)
		composer.View(c, state, ctx, actions)
	})
	r.finishFrame()
	ui.ToastViewportBase(c, func(ui.Element, []ui.Toast) {})
}
func runtimeTestReferences(c *ui.Context, r *Runtime, cv *viewmodel.Conversation, comp *composer.State, ctx **composer.Context) {
	r.drain(c)
	var actions shell.ConversationActions
	*ctx, actions = r.conversation(c, cv, comp)
	ui.Column(c).Fill().Justify(ui.End).Children(func() {
		composer.View(c, comp, *ctx, actions)
	})
	r.afterFrame()
}
func runtimeTestRefresh(*Runtime) {}
