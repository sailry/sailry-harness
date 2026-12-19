//go:build mygo1

package desktop

import (
	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	kit "github.com/sailry/sailry-harness/sdk/desktop/controls"
	"github.com/sailry/sailry-harness/sdk/desktop/i18n"
)

func (w *workspace) renderRecovery(c *ui.Context, p *projectState, t *canvasTab) {
	r := t.recovery
	if !r.blocked() && !t.autosave.failed && !t.autosave.localError {
		return
	}
	ui.Row().Key("recovery").Style(st.Overflow(st.ScrollX), st.Width(st.Fill), st.Padding(4, 8), st.Gap(8), st.Align(st.Center)).Children(func() {
		label := func(key string) {
			ui.Text(i18n.T(c, key)).Style(st.FontSize(kit.RowFont), st.SingleLine(true), st.Shrink(0))
		}
		button := func(key string, fn func()) {
			kit.Secondary(c, i18n.T(c, key)).Key(key).Style(st.Shrink(0)).Disabled(t.loading || t.saving).OnClick(p.action(fn))
		}
		if t.autosave.localError {
			label("creative_local_error")
		}
		switch {
		case r.deleted:
			label("creative_remote_deleted")
			button("creative_discard", func() { p.closeTab(t) })
		case r.remote != nil:
			label("creative_conflict")
			button("creative_reload", func() { p.dialog = &form{action: "reload", tab: t} })
			button("creative_keep", func() { p.confirmReplace(t) })
		case r.restored:
			label("creative_draft_restored")
			button("refresh", p.refresh)
		case t.autosave.failed:
			button("creative_retry", func() { p.save(c, t) })
		}
		if r.blocked() || t.autosave.failed {
			button("creative_copy", func() { p.dialog = &form{action: "copy", tab: t, name: t.canvas.Name} })
		}
	})
}
