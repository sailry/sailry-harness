//go:build !mygo1

package live

import (
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func (r *Runtime) hostUpdateChanged() {}

func (r *Runtime) hostUpdateFrame(c *ui.Context, state *liveHost) {
	update := state.update
	if !update.form {
		return
	}
	title := i18n.T(c, "host_update")
	pending := state.install != nil && (state.install.active || state.install.running)
	recovery := state.install != nil && (state.install.uncertain || state.install.partial || state.install.networkFix != nil)
	if state.install != nil && state.install.trusting && r.App.Settings.HostTrust == state.install.prompt && state.install.prompt != nil {
		trust := r.App.Settings.HostTrust
		trustTitle := i18n.T(c, "ssh_trust_title")
		if trust.Changed {
			trustTitle = i18n.T(c, "ssh_key_changed")
		}
		open := true
		if kit.AlertDialog(c.Key("host-update-key-"+state.view.ID), &open, trustTitle, trust.Host+"\n"+trust.Algorithm+"\n"+trust.Fingerprint, i18n.T(c, "settings_cancel"), i18n.T(c, "ssh_trust")) == 1 {
			r.App.Settings.HostTrust = nil
			trust.Confirm()
		}
		if !open {
			r.App.Settings.HostTrust = nil
		}
		return
	}
	width, _ := c.Size()
	open := true
	kit.Dialog(c.Key("host-update-credentials-"+state.view.ID), &open, func() {
		kit.DialogHeader(c, title)
		ui.Text(c, i18n.T(c, "host_update_restart")).FontSize(kit.RowFont)
		if pending {
			stage := sshProgressKey(state.install.stage)
			kit.Shimmer(c, i18n.T(c, stage), 14, theme.Of(c).MutedForeground)
			ui.Progress(c.Key("progress"), -1).FillWidth().Height(4).Label(i18n.T(c, stage))
		} else if !recovery {
			var saved *protocol.SshProfile
			if state.install != nil {
				saved = state.install.profile
			}
			r.sshCredentialFields(c, &update.draft, saved)
		}
		kit.DialogFooter(c, func() {
			kit.Secondary(c.Key("cancel"), i18n.T(c, "settings_cancel")).OnClick(func() {
				r.closeHostUpdate(state)
			})
			label := i18n.T(c, "live_update_apply")
			if recovery {
				label = i18n.T(c, "live_update_retry")
			}
			// The stage and the bar above show the progress: the button only looks disabled.
			kit.Primary(c.Key("apply"), label, pending).Children(func() { ui.Text(c, label).FontSize(kit.RowFont) }).OnClick(func() {
				r.submitHostUpdate(c, state)
			})
		})
	}).Width(min(520, width-48)).Gap(16).Label(title)
	if !open {
		r.closeHostUpdate(state)
	}
}
