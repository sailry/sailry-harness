package desktop

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
	kit "github.com/sailry/sailry-harness/sdk/desktop/controls"
	"github.com/sailry/sailry-harness/sdk/desktop/i18n"
)

// Only destructive actions and recovery need a window-level decision.
type form struct {
	action, name string
	revision     uint64
	tab          *canvasTab
}

func (p *projectState) apply(c *ui.Context, f *form) {
	t := f.tab
	if p.dialog != f || t == nil || t.deleting || p.tab(t.canvas.ID) != t {
		return
	}
	switch f.action {
	case "reload", "replace":
		p.resolve(c, f)
	case "copy":
		canvas := t.canvas.Clone()
		canvas.ID, canvas.Name, canvas.Revision = model.NewID(), strings.TrimSpace(f.name), 0
		if canvas.Validate() != nil {
			p.notice(c, "creative_invalid", true)
			return
		}
		p.createCanvas(c, canvas)
	case "discard":
		p.drop(t)
	case "clear":
		if p.active == t && t.canvas.Revision == f.revision && t.canClear() {
			t.clearContents()
			p.notice(c, "creative_clear_done", false)
		}
	case "delete":
		p.deleteCanvas(t)
	}
	p.dialog = nil
}

func (p *projectState) createCanvas(c *ui.Context, canvas model.Canvas) {
	t := &canvasTab{owner: p, canvas: canvas}
	p.tabs = append(p.tabs, t)
	p.active = t
	p.write(c, t, true)
}

func (p *projectState) renderForm(c *ui.Context) {
	f := p.dialog
	open := true
	title := "creative_" + f.action
	if f.action == "replace" {
		title = "creative_keep"
	}
	kit.FormDialog(c.Key(f), &open, i18n.T(c, title), func() {
		switch f.action {
		case "replace":
			ui.Text(c, replacementLabel(c, "creative_replace", f)).FontSize(kit.RowFont)
		case "copy":
			ui.TextInput(c.Key("copy"), &f.name).Label(i18n.T(c, "form_name_hint")).FillWidth().AutoFocus().OnSubmit(func() { p.apply(c, f) })
		case "clear":
			ui.Text(c, i18n.T(c, "creative_clear_confirm")).FontSize(kit.RowFont)
		case "delete", "discard", "reload":
			key := "creative_discard_prompt"
			if f.action == "delete" {
				key = "creative_delete_prompt"
			}
			ui.Text(c, i18n.T(c, key, "name", f.tab.canvas.Name)).FontSize(kit.RowFont)
		}
	}, func() {
		kit.Secondary(c.Key("cancel"), i18n.T(c, "settings_cancel")).OnClick(func() { p.dialog = nil })
		if f.action == "copy" {
			kit.PrimaryBusy(c.Key("apply"), i18n.T(c, title), strings.TrimSpace(f.name) == "", false).OnClick(func() { p.apply(c, f) })
		} else {
			label := i18n.T(c, "creative_"+f.action)
			if f.action == "replace" {
				label = replacementLabel(c, "creative_replace_action", f)
			}
			kit.Danger(c.Key("confirm"), label).OnClick(func() { p.apply(c, f) })
		}
	})
	if !open {
		p.dialog = nil
	}
}
