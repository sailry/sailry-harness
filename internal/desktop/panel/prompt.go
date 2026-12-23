package panel

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

type confirm struct {
	open   bool
	target string
	run    func(*ui.Context)
}

type prompt struct {
	open, pending  bool
	confirm        bool
	locked         bool
	title          string
	target, action string
	baseAction     string
	message        string
	detailLabel    string
	detail         string
	labels, values []string
	submit         func([]string, func(bool))
	toggles        []PromptToggle
	identity       *bool
}
type PromptToggle struct {
	Label string
	Value *bool
}

func (pr *Project) LockPrompt(locked bool) { defer pr.Refresh(); pr.prompt.locked = locked }
func (pr *Project) SetPromptAction(key string) {
	defer pr.Refresh()
	pr.prompt.action, pr.prompt.baseAction = key, key
}
func (pr *Project) SetPromptDetail(label, value string) {
	defer pr.Refresh()
	pr.prompt.detailLabel, pr.prompt.detail = label, value
}
func (pr *Project) SetPromptUncertain(uncertain bool) {
	defer pr.Refresh()
	pr.prompt.locked = uncertain
	pr.prompt.action = pr.prompt.baseAction
	if uncertain {
		pr.prompt.action = "files_check_result"
	}
}

func (pr *Project) Confirm(title, target string, submit func(func(bool)), consequence ...string) {
	defer pr.Refresh()
	message := ""
	if len(consequence) > 0 {
		message = consequence[0]
	}
	pr.prompt = prompt{open: true, confirm: true, identity: new(bool), title: title, target: target, action: title, baseAction: title, message: message, submit: func(_ []string, done func(bool)) { submit(done) }}
}

// Prompt opens a required operation form. A failed or uncertain save keeps the
// form values; the controller reports its single outcome through a toast.
func (pr *Project) Prompt(title string, labels, values []string, submit func([]string, func(bool)), toggles ...PromptToggle) {
	defer pr.Refresh()
	pr.prompt = prompt{open: true, identity: new(bool), title: title, labels: append([]string(nil), labels...), values: append([]string(nil), values...), submit: submit, toggles: toggles}
}
func (pr *Project) submitPrompt() {
	defer pr.Refresh()
	form := &pr.prompt
	if !form.open || form.pending || form.submit == nil {
		return
	}
	form.pending = true
	identity := form.identity
	form.submit(append([]string(nil), form.values...), func(success bool) {
		if form.identity != identity {
			return
		}
		defer pr.Refresh()
		form.pending = false
		if success {
			form.open = false
		}
	})
}
func (pr *Project) ActionDialog(c *ui.Context) {
	pr.editorCloseDialog(c)
	pr.editorConflictDialog(c)
	form := &pr.prompt
	ui.DynamicOn(func() *bool {
		pr.updates.read()
		if !form.open || form.confirm && form.pending {
			return nil
		}
		return form.identity
	}, func(id *bool) {
		if id == nil {
			return
		}
		open := ui.NewSignal(true)
		if form.confirm {
			kit.Confirm(c, open, func() kit.Confirmation {
				pr.updates.read()
				var message []string
				if form.message != "" {
					message = append(message, i18n.T(c, form.message))
				}
				if form.target != "" {
					message = append(message, form.target)
				}
				return kit.Confirmation{Title: i18n.T(c, form.title, "branch", form.target), Message: strings.Join(message, "\n\n"), Buttons: []string{i18n.T(c, "settings_cancel"), i18n.T(c, form.action)}, Default: 1}
			}, func(choice int) {
				if id != form.identity || !form.open {
					return
				}
				if choice == 1 {
					pr.submitPrompt()
				} else {
					form.open = false
					pr.Refresh()
				}
			})
			return
		}
		ui.Watch(open.Get, func(show, _ bool) {
			if !show && id == form.identity {
				form.open = false
				pr.Refresh()
			}
		})
		kit.Dialog(c, open, func(panel ui.Element) {
			title := func() string { return i18n.T(c, form.title, "branch", form.target) }
			panel.Style(style.Width(480)).Label(title)
			ui.DynamicOn(title, func(text string) { kit.DialogHeader(c, text) })
			disabled := func() bool { pr.updates.read(); return form.pending || form.locked }
			ui.Column().Key("body").Style(style.Gap(16)).Children(func() {
				foreground := func() style.Color { return theme.Of(c).PopoverForeground }
				if form.message != "" {
					ui.Text(func() string { return i18n.T(c, form.message) }).Style(style.FontSize(kit.RowFont), style.TextColor(foreground))
				}
				if form.target != "" {
					ui.Text(form.target).Style(style.FontSize(kit.RowFont), style.TextColor(foreground))
				}
				for index, key := range form.labels {
					label := func() string { return i18n.T(c, key) }
					// Keep the draft, selection and focus with the mounted input.
					ui.Column().Key(index).Style(style.Gap(8)).Children(func() {
						ui.Text(label).Style(style.FontSize(kit.RowFont), style.TextColor(foreground))
						value := ui.NewSignal(form.values[index])
						input := ui.TextInput(value)
						input.OnSubmit(pr.submitPrompt).OnChange(func() {
							if id == form.identity {
								form.values[index] = value.Peek()
							}
						})
						input.Label(label).Style(style.Width(style.Fill)).Disabled(disabled)
					})
				}
				for _, toggle := range form.toggles {
					if toggle.Value != nil {
						value := ui.NewSignal(*toggle.Value)
						ui.DynamicOn(func() string { return i18n.T(c, toggle.Label) }, func(text string) {
							ui.Checkbox(value, text).Disabled(disabled).OnChange(func() { *toggle.Value = value.Peek() })
						})
					}
				}
				ui.DynamicOn(func() string { pr.updates.read(); return form.detail }, func(detail string) {
					if detail != "" {
						ui.DynamicOn(func() string { return i18n.T(c, form.detailLabel) }, func(text string) { kit.Field(c, "detail", text, "", func() { ui.Text(detail) }) })
					}
				})
			})
			kit.DialogFooter(c, func() {
				ui.DynamicOn(func() string { return i18n.T(c, "settings_cancel") }, func(label string) {
					kit.Secondary(c, label).Disabled(func() bool { pr.updates.read(); return form.pending }).OnClick(func() { open.Set(false) })
				})
				type button struct {
					label string
					busy  bool
				}
				ui.DynamicOn(func() button {
					pr.updates.read()
					label := form.action
					if label == "" {
						label = "settings_save"
					}
					return button{i18n.T(c, label), form.pending}
				}, func(b button) { kit.PrimaryBusy(c, b.label, false, b.busy).OnClick(pr.submitPrompt) })
			})
		})
	})
}
