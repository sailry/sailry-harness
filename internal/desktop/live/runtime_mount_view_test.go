package live

import (
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

// MyGo exposes RoleOption through the platform as a selectable list item.
const runtimeTestOption = ui.RoleListItem

// Queue-only fixtures run their controller work on the UI thread, without
// rebuilding the surrounding view or losing the current focus and popovers.
func runtimeTestFrame(run func()) {
	ui.OnFrame(func(ui.Frame) bool {
		run()
		return true
	})
}

func runtimeTestToasts(_ *ui.Context, report func(ui.Element, []ui.Toast)) {
	var viewport ui.Element
	var visible []*ui.ToastParts
	publish := func() {
		shown := make([]ui.Toast, len(visible))
		for i, part := range visible {
			shown[i] = part.Toast
		}
		report(viewport, shown)
	}
	ui.ToastViewportBase(func(v ui.Element) { viewport = v }, func(part ui.ToastParts) {
		visible = append(visible, &part)
		publish()
		ui.OnCleanup(func() {
			visible = slices.DeleteFunc(visible, func(p *ui.ToastParts) bool { return p == &part })
			publish()
		})
	})
}

func runtimeTestMenu(_ *ui.Context, build func(*ui.Menu)) {
	ui.ButtonBase().Key("project-menu").Label("Project menu").Style(style.Size(160, 28)).ContextMenu(build)
}

func runtimeTestClick(tt *ui.Tester, x, y float32)      { tt.ClickAt(ui.Point{X: x, Y: y}) }
func runtimeTestMove(tt *ui.Tester, x, y float32)       { tt.MoveTo(ui.Point{X: x, Y: y}) }
func runtimeTestScroll(tt *ui.Tester, x, y, dy float32) { tt.Scroll(ui.Point{X: x, Y: y}, 0, dy) }

func runtimeTestFile(_ *ui.Context, app *shell.App, label string, selectFile func()) {
	ui.ButtonBase().Key(label).Label(label).Style(style.Size(180, 32)).OnClick(func() {
		selectFile()
		app.Notify()
	}).Children(func() { ui.Text(label) })
}

func runtimeTestResource(app *shell.App, render func()) {
	ui.Dynamic(func() { app.Observe(); render() })
}

// Draw only the dock. Another test window may still own the main conversation
// on this runtime, so reconcile all mounts before retiring subscriptions just
// as Runtime.afterFrame does.
func runtimeTestDock(r *Runtime, render func(*ui.Context)) func(*ui.Context) {
	finish := func() {
		r.collectMountedSessions()
		r.finishFrame()
	}
	return func(c *ui.Context) {
		ui.OnCleanup(r.delivery.bind(c.Post, func(feeds map[string]struct{}) {
			r.drain(c)
			if feeds == nil {
				r.App.Notify()
			}
			for id := range feeds {
				r.App.NotifySession(id)
			}
			finish()
		}))
		ready := ui.NewSignal(false)
		c.Post(func() {
			r.drain(c)
			ready.Set(true)
		})
		ui.Show(ready.Get, func() {
			windowColumn(c, func() { render(c) })
			finish()
		})
	}
}

func mountRuntimeOwner(c *ui.Context, r *Runtime) {
	if !r.App.WindowMounted() {
		// The dock owns its composer. Mounting the shell's editor for that
		// same session as well would give two inputs the same state.
		if r.App.Page == shell.ConversationPage {
			r.App.Page = shell.SettingsPage
		}
		ui.Box().Style(style.Size(0)).AccessHidden(true).IgnoreInput(true).Children(func() { r.App.View(c) })
	}
}

// Switch only the editor when the selected conversation changes. A directory
// response updates the mounted editor's catalog without replacing its draft.
func runtimeTestProvider(c *ui.Context, r *Runtime) {
	r.drain(c)
	selected := ui.NewSignal(r.App.FocusedConversation())
	ui.DynamicOn(selected.Get, func(id string) {
		cv, state := r.App.Data.Find(id), r.App.Composer(id)
		ctx, actions := r.App.Hooks.Conversation(c, cv, state)
		r.App.OnSession(id, func() {
			next, update := r.App.Hooks.Conversation(c, cv, state)
			*ctx = *next
			actions.(*conversationActions).RebindConversation(update)
			state.Refresh()
		})
		ui.Column().Style(style.Size(style.Fill), style.Justify(style.End)).Children(func() {
			composer.View(c, state, ctx, actions)
		})
	})
	ui.OnCleanup(r.delivery.bind(c.Post, func(feeds map[string]struct{}) {
		for id := range feeds {
			r.App.NotifySession(id)
		}
	}))
	runtimeTestFrame(func() {
		before := r.delivered
		r.drain(c)
		id := r.App.FocusedConversation()
		if id != selected.Peek() {
			selected.Set(id)
		} else if before != r.delivered {
			r.App.NotifySession(id)
		}
		r.finishFrame()
	})
	ui.ToastViewportBase(func(ui.Element) {}, func(ui.ToastParts) {})
}

func runtimeTestReferences(c *ui.Context, r *Runtime, cv *viewmodel.Conversation, comp *composer.State, ctx **composer.Context) {
	mountRuntimeOwner(c, r)
	var actions shell.ConversationActions
	r.App.BindSession(cv.ID, func() {
		next, act := r.conversation(c, cv, comp)
		if *ctx == nil {
			*ctx, actions = next, act
		} else {
			**ctx = *next
			actions.(*conversationActions).RebindConversation(act)
			comp.Refresh()
		}
	})
	ui.Column().Style(style.Size(style.Fill), style.Justify(style.End)).Children(func() {
		composer.View(c, comp, *ctx, actions)
	})
}

func runtimeTestRefresh(r *Runtime) { r.App.Settings.Refresh() }
