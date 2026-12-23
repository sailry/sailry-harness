package settings

import (
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

// DraftField is a draft dialog's input: its label's and placeholder's i18n
// keys and the value it edits.
type DraftField struct {
	Label, Hint string
	Value       *string
	Secret      bool
}

// DraftDialog is a dialog titled by title holding a column of labeled inputs,
// with Cancel and Save. save returns the i18n key of what is wrong, "" when
// it saved; a problem shows as a toast and the dialog stays open with the
// draft.
func DraftDialog(c *ui.Context, key any, open *bool, title string, fields []DraftField, save func() string) {
	if !*open {
		return
	}
	t := func() string { return i18n.T(c, title) }
	shown := bind(open)
	kit.Dialog(c, shown, func(panel ui.Element) {
		panel.Key(key).Style(style.Width(func() float32 { return DialogWidth(c, 560) })).Label(t)
		ui.Dynamic(func() {
			kit.DialogHeader(c, t())
			kit.DialogBody(c).Key("body").Style(style.Grow(1), style.Shrink(1), style.Gap(16)).Children(func() {
				for _, f := range fields {
					label := i18n.T(c, f.Label)
					kit.Field(c, f.Label, label, "", func() {
						textInput(f.Value).Password(f.Secret).Key("input").Label(label).Placeholder(i18n.T(c, f.Hint)).Style(style.Width(style.Fill))
					})
				}
			})
			DialogFooter(c, i18n.T(c, "settings_save"), func() { shown.Set(false) }, func() {
				if problem := save(); problem != "" {
					kit.Toast(c, kit.Failed, i18n.T(c, problem))
					return
				}
				shown.Set(false)
			})
		})
	})
}

// DialogFooter is a dialog's footer: Cancel and the primary action, at the end.
func DialogFooter(c *ui.Context, action string, cancel, ok func(), pending ...bool) {
	kit.DialogFooter(c, func() {
		kit.Secondary(c, i18n.T(c, "settings_cancel")).Key("cancel").OnClick(cancel)
		kit.PrimaryBusy(c, action, false, slices.Contains(pending, true)).Key("ok").OnClick(ok)
	})
}

// width is the window's width.
func width(c *ui.Context) float32 {
	w := c.Size().Get().Width
	return w
}

// dialogOn tracks the dialog's own labels while limiting model changes to
// the state that determines which form is open.
func dialogOn[T comparable](state func() T, render func(T)) {
	key := ui.NewMemo(state)
	ui.Dynamic(func() { render(key.Get()) })
}

// The popup mounts after the opener. Give its content a binding of its own
// without remounting the animated panel when its labels change.
func settingsDialog(c *ui.Context, open *ui.Signal[bool], key, title string, width func() float32, body func()) {
	kit.Dialog(c, open, func(panel ui.Element) {
		panel.Key(key).Style(style.Width(width)).Label(title)
		ui.Dynamic(body)
	})
}
