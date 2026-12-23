package desktop

import (
	"strings"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	kit "github.com/sailry/sailry-harness/sdk/desktop/controls"
	"github.com/sailry/sailry-harness/sdk/desktop/i18n"
)

func (p *projectState) renderForm(c *ui.Context) {
	f := p.dialog
	open := ui.NewSignal(true)
	name := ui.NewSignal(f.name)
	apply := func() { f.name = name.Peek(); p.apply(c, f); p.publish() }
	ui.Watch(open.Get, func(show, _ bool) {
		if !show && p.dialog == f {
			p.dialog = nil
			p.publish()
		}
	})
	title := "creative_" + f.action
	if f.action == "replace" {
		title = "creative_keep"
	}
	body := func() {
		switch f.action {
		case "replace":
			ui.Text(replacementLabel(c, "creative_replace", f)).Style(st.FontSize(kit.RowFont))
		case "copy":
			ui.TextInput(name).OnChange(func() { f.name = name.Peek() }).OnSubmit(apply).Key("copy").Label(i18n.T(c, "form_name_hint")).Style(st.Width(st.Fill)).AutoFocus()
		case "clear":
			ui.Text(i18n.T(c, "creative_clear_confirm")).Style(st.FontSize(kit.RowFont))
		case "delete", "discard", "reload":
			key := "creative_discard_prompt"
			if f.action == "delete" {
				key = "creative_delete_prompt"
			}
			ui.Text(i18n.T(c, key, "name", f.tab.canvas.Name)).Style(st.FontSize(kit.RowFont))
		}
	}
	actions := func() {
		kit.Secondary(c, i18n.T(c, "settings_cancel")).Key("cancel").OnClick(func() { open.Set(false) })
		if f.action == "copy" {
			kit.PrimaryBusy(c, i18n.T(c, title), false, false).Key("apply").Disabled(func() bool { return strings.TrimSpace(name.Get()) == "" }).OnClick(apply)
		} else {
			label := i18n.T(c, "creative_"+f.action)
			if f.action == "replace" {
				label = replacementLabel(c, "creative_replace_action", f)
			}
			kit.Danger(c, label).Key("confirm").OnClick(apply)
		}
	}
	kit.FormDialog(c, open, i18n.T(c, title), func() { ui.Dynamic(body) }, func() { ui.Dynamic(actions) })
}
