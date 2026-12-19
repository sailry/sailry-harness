//go:build !mygo1

package desktop

import (
	"strings"

	"github.com/egoist/mygo/ui"
	kit "github.com/sailry/sailry-harness/sdk/desktop/controls"
	"github.com/sailry/sailry-harness/sdk/desktop/i18n"
)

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
