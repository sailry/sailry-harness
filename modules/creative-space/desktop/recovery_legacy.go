//go:build !mygo1

package desktop

import (
	"github.com/egoist/mygo/ui"
	kit "github.com/sailry/sailry-harness/sdk/desktop/controls"
	"github.com/sailry/sailry-harness/sdk/desktop/i18n"
)

func (w *workspace) renderRecovery(c *ui.Context, p *projectState, t *canvasTab) {
	r := t.recovery
	if !r.blocked() && !t.autosave.failed && !t.autosave.localError {
		return
	}
	ui.ScrollHorizontal(c.Key("recovery")).FillWidth().Padding(4, 8).Gap(8).AlignItems(ui.Center).Children(func() {
		label := func(key string) { ui.Text(c, i18n.T(c, key)).FontSize(kit.RowFont).SingleLine().Shrink(0) }
		button := func(key string, fn func()) {
			kit.Secondary(c.Key(key), i18n.T(c, key)).Shrink(0).Disabled(t.loading || t.saving).OnClick(fn)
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
