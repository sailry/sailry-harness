package live

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (r *Runtime) sshCredentialFields(c *ui.Context, draft *settings.ConnectionDraft, saved *protocol.SshProfile) {
	labels := []string{i18n.T(c, "ssh_password"), i18n.T(c, "ssh_private_key"), i18n.T(c, "ssh_key_file")}
	index := func() int { return min(max(int(draft.Method)-1, 0), len(labels)-1) }
	method := ui.NewSignal(index())
	ui.Watch(func() int { r.App.Observe(); return index() }, func(v, _ int) { method.Set(v) })
	kit.Segmented(c, "authentication", method, labels, kit.SegmentedProps{Block: true}).Label(i18n.T(c, "connection"))
	ui.Watch(method.Get, func(index, _ int) {
		if next := settings.Method(index + 1); next != draft.Method {
			draft.Method = next
			r.App.Notify()
		}
	})
	// A picker result arrives on the UI queue. Preserve focus and the native
	// editor's selection when the draft hasn't changed underneath it.
	bind := func(field *string) *ui.Signal[string] {
		value := ui.NewSignal(*field)
		ui.Watch(func() string { r.App.Observe(); return *field }, func(v, _ string) { value.Set(v) })
		return value
	}
	input := func(field *string, label string) *ui.TextInputElement {
		value := bind(field)
		in := ui.TextInput(value).OnChange(func() {
			*field = value.Peek()
			r.App.Notify()
		})
		in.Key("input").Label(label)
		return in
	}
	field := func(key string, target *string, secret bool, hint string) {
		label := i18n.T(c, key)
		kit.Field(c, key, label, hint, func() {
			input(target, label).Password(secret).Style(style.Width(style.Fill))
		})
	}
	field("settings_name", &draft.Name, false, "")
	ui.Row().Key("address").Style(style.Gap(12)).Children(func() {
		ui.Column().Key("host").Style(style.Grow(1), style.MinWidth(0)).Children(func() { field("ssh_host", &draft.Host, false, "") })
		ui.Column().Key("port").Style(style.Width(96), style.Shrink(0)).Children(func() { field("ssh_port", &draft.Port, false, "") })
	})
	field("ssh_username", &draft.Username, false, "")
	ui.DynamicOn(method.Get, func(index int) {
		kind := settings.Method(index + 1)
		keep := ""
		if saved != nil && string(saved.Authentication) == sshAuthentication(kind) {
			keep = i18n.T(c, "ssh_keep_credential")
		}
		switch kind {
		case settings.ByPassword:
			field("ssh_password", &draft.Password, true, keep)
			return
		case settings.ByPrivateKey:
			label := i18n.T(c, "ssh_private_key")
			kit.Field(c, "key", label, keep, func() {
				value := bind(&draft.Key)
				ui.TextArea(value).Key("input").Label(label).Placeholder(i18n.T(c, "form_private_key_hint")).Style(style.Width(style.Fill), style.Height(96), style.Font("monospace")).OnChange(func() {
					draft.Key = value.Peek()
					r.App.Notify()
				})
			})
		case settings.ByKeyFile:
			label := i18n.T(c, "ssh_key_path")
			kit.Field(c, "path", label, keep, func() {
				ui.Row().Style(style.Gap(6)).Children(func() {
					input(&draft.Key, label).Style(style.Grow(1), style.MinWidth(0))
					kit.IconButton(c, icons.FolderOpen, i18n.T(c, "ssh_key_file"), 32, false).Key("browse").OnClick(func() {
						r.pickSSHCredential(c, draft)
					})
				})
			})
		}
		field("ssh_passphrase", &draft.Passphrase, true, "")
	})
}
