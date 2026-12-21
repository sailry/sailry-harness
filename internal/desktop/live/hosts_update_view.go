package live

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (r *Runtime) hostUpdateChanged() {
	if r.App != nil {
		r.App.Notify()
	}
}

func (r *Runtime) hostUpdateFrame(c *ui.Context, state *liveHost) {
	type dialog struct {
		update *hostUpdate
		trust  *settings.HostTrust
	}
	current := func() dialog {
		r.App.Observe()
		if state.update == nil || !state.update.form {
			return dialog{}
		}
		d := dialog{update: state.update}
		if op := state.install; op != nil && op.trusting && r.App.Settings.HostTrust == op.prompt {
			d.trust = op.prompt
		}
		return d
	}
	ui.DynamicOn(current, func(d dialog) {
		if d.update == nil {
			return
		}
		open := ui.NewSignal(true)
		if trust := d.trust; trust != nil {
			title := i18n.T(c, "ssh_trust_title")
			if trust.Changed {
				title = i18n.T(c, "ssh_key_changed")
			}
			kit.AlertDialog(c, open, title, trust.Host+"\n"+trust.Algorithm+"\n"+trust.Fingerprint, func(answer int) {
				if current() != d {
					return
				}
				r.App.Settings.HostTrust = nil
				if answer == 1 {
					trust.Confirm()
				}
				r.App.Notify()
			}, i18n.T(c, "settings_cancel"), i18n.T(c, "ssh_trust"))
			return
		}
		ui.Watch(open.Get, func(shown, was bool) {
			if was && !shown && current() == d {
				r.closeHostUpdate(state)
				r.App.Notify()
			}
		})
		kit.Dialog(c, open, func(panel ui.Element) {
			title := i18n.T(c, "host_update")
			panel.Key("host-update-credentials-"+state.view.ID).Label(title).Style(style.Width(520), style.Gap(16))
			kit.DialogHeader(c, title)
			ui.Text(i18n.T(c, "host_update_restart")).Style(style.FontSize(kit.RowFont))
			// Keep editors mounted while unrelated host data changes.
			type form struct {
				pending, recovery bool
				stage             string
				saved             *protocol.SshProfile
			}
			ui.DynamicOn(func() form {
				r.App.Observe()
				op := state.install
				if op == nil {
					return form{}
				}
				return form{op.active || op.running, op.uncertain || op.partial || op.networkFix != nil, op.stage, op.profile}
			}, func(f form) {
				if f.pending {
					stage := i18n.T(c, sshProgressKey(f.stage))
					ui.Dynamic(func() { kit.Shimmer(c, stage, kit.RowFont, theme.Of(c).MutedForeground) })
					ui.ProgressBar(-1).Key("progress").Style(style.Width(style.Fill), style.Height(4)).Label(stage)
				} else if !f.recovery {
					kit.DialogBody(c).Key("credentials").Style(style.Gap(16), style.Shrink(1)).Children(func() {
						r.sshCredentialFields(c, &d.update.draft, f.saved)
					})
				}
				kit.DialogFooter(c, func() {
					kit.Secondary(c, i18n.T(c, "settings_cancel")).Key("cancel").OnClick(func() { open.Set(false) })
					label := i18n.T(c, "live_update_apply")
					if f.recovery {
						label = i18n.T(c, "live_update_retry")
					}
					kit.Primary(c, label, f.pending).Key("apply").Children(func() {
						ui.Text(label).Style(style.FontSize(kit.RowFont))
					}).OnClick(func() {
						if open.Peek() && current() == d {
							r.submitHostUpdate(c, state)
							r.App.Notify()
						}
					})
				})
			})
		})
	})
}
