//go:build !mygo1

package botdesktop

import (
	"cmp"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	bot "github.com/sailry/sailry-harness/modules/bot/service"
)

const (
	qrPollInterval = 1500 * time.Millisecond
	qrErrorBackoff = 3 * time.Second
)

type channelDialogKey struct{}

type channelDialogState struct {
	open               bool
	busy               bool
	problem            string
	id                 string
	expectedRevision   uint64
	driver             string
	name               string
	target             string
	targetRecipient    string
	enabled            bool
	allowOwnerCommands bool
	ownerExternalID    string
	config             map[string]string
	configuredSecrets  []string
	deleting           *bot.ChannelConfig

	qrToken    string
	qrURL      string
	qrStatus   string
	qrErr      string
	qrBusy     bool
	qrAttempt  int
	qrNextPoll time.Time
}

func channelDialogOf(c *ui.Context) *channelDialogState {
	return ui.Local(c.Root(), channelDialogKey{}, func() channelDialogState {
		return channelDialogState{config: map[string]string{}}
	})
}

func (d *channelDialogState) resetQR() {
	d.qrToken, d.qrURL, d.qrStatus, d.qrErr = "", "", "", ""
	d.qrBusy = false
	d.qrNextPoll = time.Time{}
	d.qrAttempt++
}

func (d *channelDialogState) close() {
	d.resetQR()
	d.open = false
	d.busy = false
	d.problem = ""
}

func (d *channelDialogState) openNew(recipientKey string) {
	d.resetQR()
	d.open = true
	d.busy = false
	d.problem = ""
	d.id = ""
	d.expectedRevision = 0
	d.driver = "feishu"
	d.name = ""
	d.target = ""
	d.targetRecipient = recipientKey
	d.enabled = true
	d.allowOwnerCommands = true
	d.ownerExternalID = ""
	d.config = map[string]string{}
	d.configuredSecrets = nil
}

func (d *channelDialogState) openEdit(ch bot.ChannelConfig) {
	d.resetQR()
	d.open = true
	d.busy = false
	d.problem = ""
	d.id = ch.ID
	d.expectedRevision = ch.Revision
	d.driver = ch.Driver
	d.name = ch.Name
	d.target = ch.Target
	d.targetRecipient = ch.TargetRecipient
	d.enabled = ch.Enabled
	d.allowOwnerCommands = ch.AllowOwnerCommands
	d.ownerExternalID = ch.OwnerExternalID
	d.config = maps.Clone(ch.Config)
	if d.config == nil {
		d.config = map[string]string{}
	}
	d.configuredSecrets = slices.Clone(ch.ConfiguredSecrets)
}

func channelStackField(c *ui.Context, key, label string, body func()) {
	pal := theme.Of(c)
	ui.Column(c.Key(key)).FillWidth().Gap(kit.FormLabelGap).Children(func() {
		ui.Text(c.Key("lbl"), label).FontSize(kit.RowFont).TextColor(pal.HeadingInk())
		body()
	})
}

func (p *controller) renderChannelQRLogin(c *ui.Context, d *channelDialogState, locked bool) {
	pal := theme.Of(c)
	if !locked && d.qrToken != "" && !d.qrBusy && (d.qrStatus == "wait" || d.qrStatus == "scaned") {
		if wait := time.Until(d.qrNextPoll); wait > 0 {
			c.After(wait)
		} else {
			d.qrBusy = true
			attempt := d.qrAttempt
			token := d.qrToken
			driver := d.driver
			p.callBotAction("poll_channel_qr", map[string]any{
				"driver":   driver,
				"qr_token": token,
			}, func(raw json.RawMessage, err error) {
				if d.qrAttempt != attempt {
					return
				}
				d.qrBusy = false
				if err != nil {
					d.qrErr = err.Error()
					d.qrNextPoll = time.Now().Add(qrErrorBackoff)
					p.invalidate()
					return
				}
				var res struct {
					Status string            `json:"status"`
					Config map[string]string `json:"config"`
				}
				if json.Unmarshal(raw, &res) != nil {
					d.qrNextPoll = time.Now().Add(qrErrorBackoff)
					p.invalidate()
					return
				}
				d.qrErr = ""
				d.qrStatus = res.Status
				switch res.Status {
				case "confirmed":
					if d.config == nil {
						d.config = map[string]string{}
					}
					for k, v := range res.Config {
						if tv := strings.TrimSpace(v); tv != "" {
							if k == "owner_external_id" {
								d.ownerExternalID = tv
								if d.expectedRevision == 0 {
									d.allowOwnerCommands = true
								}
							} else {
								d.config[k] = tv
							}
						}
					}
					d.qrToken, d.qrURL = "", ""
					d.qrNextPoll = time.Time{}
					d.problem = ""
				case "expired":
					d.qrToken = ""
					d.qrNextPoll = time.Time{}
				case "wait", "scaned":
					d.qrNextPoll = time.Now().Add(qrPollInterval)
				}
				p.invalidate()
			})
		}
	}

	invalidQRMsg := i18n.T(c, "bot_channel_qr_invalid")
	btnLabel := i18n.T(c, "bot_channel_qr_fetch")
	if d.qrURL != "" || d.qrStatus == "expired" || d.qrStatus == "confirmed" {
		btnLabel = i18n.T(c, "bot_channel_qr_refresh")
	}
	startQR := func() {
		if locked {
			return
		}
		d.resetQR()
		d.qrStatus = "loading"
		d.qrBusy = true
		attempt := d.qrAttempt
		p.callBotAction("start_channel_qr", map[string]any{"driver": d.driver}, func(raw json.RawMessage, err error) {
			if d.qrAttempt != attempt {
				return
			}
			d.qrBusy = false
			if err != nil {
				d.qrStatus = ""
				d.qrErr = err.Error()
				p.invalidate()
				return
			}
			var res struct {
				QRToken string `json:"qr_token"`
				QRURL   string `json:"qr_url"`
			}
			if json.Unmarshal(raw, &res) != nil || res.QRToken == "" || res.QRURL == "" {
				d.qrStatus = ""
				d.qrErr = invalidQRMsg
				p.invalidate()
				return
			}
			d.qrToken, d.qrURL, d.qrStatus, d.qrErr = res.QRToken, res.QRURL, "wait", ""
			d.qrNextPoll = time.Time{}
			p.invalidate()
		})
	}

	ui.Column(c.Key("qr-login")).FillWidth().Gap(10).Padding(12, 14).Radius(pal.Radius).
		Border(1, pal.Primary.Alpha(0.24)).Background(pal.Background.Mix(pal.Primary, 0.06)).Children(func() {
		ui.Row(c.Key("qr-head")).FillWidth().AlignItems(ui.Center).Gap(12).Children(func() {
			ui.Column(c.Key("qr-meta")).Grow(1).MinWidth(0).Gap(4).Children(func() {
				ui.Text(c.Key("qr-title"), i18n.T(c, "bot_channel_qr_login")).FontSize(kit.RowFont).TextColor(pal.Foreground)
				switch {
				case d.qrErr != "":
					ui.Text(c.Key("qr-err"), d.qrErr).FontSize(kit.RowFont).LineHeight(20.0 / 14).TextColor(pal.Danger)
				case d.qrStatus == "loading":
					ui.Text(c.Key("qr-loading"), i18n.T(c, "bot_channel_qr_loading")).FontSize(kit.RowFont).LineHeight(20.0 / 14).TextColor(pal.Description())
				case d.qrStatus == "wait":
					ui.Text(c.Key("qr-wait"), i18n.T(c, "bot_channel_qr_wait")).FontSize(kit.RowFont).LineHeight(20.0 / 14).TextColor(pal.Description())
				case d.qrStatus == "scaned":
					ui.Text(c.Key("qr-scaned"), i18n.T(c, "bot_channel_qr_scaned")).FontSize(kit.RowFont).LineHeight(20.0 / 14).TextColor(pal.Info)
				case d.qrStatus == "expired":
					ui.Text(c.Key("qr-expired"), i18n.T(c, "bot_channel_qr_expired")).FontSize(kit.RowFont).LineHeight(20.0 / 14).TextColor(pal.Warning)
				case d.qrStatus == "confirmed":
					ui.Text(c.Key("qr-ok"), i18n.T(c, "bot_channel_qr_confirmed")).FontSize(kit.RowFont).LineHeight(20.0 / 14).TextColor(pal.Success)
				}
			})
			kit.Secondary(c.Key("qr-btn"), btnLabel).Shrink(0).Disabled(locked || d.qrStatus == "loading").OnClick(startQR)
		})
		if d.qrURL != "" && d.qrStatus != "confirmed" {
			ui.Column(c.Key("qr-body")).FillWidth().AlignItems(ui.Center).Padding(4, 0).Children(func() {
				kit.QRCode(c, "qr-img", d.qrURL, 180)
			})
		}
	})
}

func (p *controller) renderChannelDialog(c *ui.Context) {
	d := channelDialogOf(c)

	// Delete confirmation dialog.
	if src := d.deleting; src != nil {
		open := true
		name := cmp.Or(strings.TrimSpace(src.Name), i18n.T(c, "bot_channel_driver_"+src.Driver))
		choice := kit.Confirm(c.Key("bot-channel-delete-confirm"), &open, kit.Confirmation{
			Title:       i18n.T(c, "bot_channel_delete_title"),
			Message:     i18n.T(c, "bot_channel_delete_message", "source", name),
			Buttons:     []string{i18n.T(c, "bot_channel_cancel"), i18n.T(c, "bot_contact_delete")},
			Cancel:      0,
			Default:     0,
			Destructive: []int{1},
		})
		if choice == 1 && p.connected() {
			deletedMsg := i18n.T(c, "bot_channel_deleted")
			p.deleteChannel(*src, func(err error) {
				if err == nil {
					p.postToast(kit.Done, deletedMsg)
				} else {
					p.postToast(kit.Failed, err.Error())
				}
			})
		}
		if choice >= 0 || !open {
			d.deleting = nil
		}
	}

	if !d.open {
		return
	}
	pal := theme.Of(c)
	locked := !p.connected() || d.busy
	heading := i18n.T(c, "bot_channel_add")
	if d.id != "" {
		heading = i18n.T(c, "bot_channel_edit")
	}

	opts := make([]kit.SelectOption, 0, len(p.builtinDrivers))
	for _, drv := range p.builtinDrivers {
		opts = append(opts, kit.SelectOption{
			Value: drv.ID,
			Label: i18n.T(c, "bot_channel_driver_"+drv.ID),
		})
	}

	savedMsg := i18n.T(c, "bot_channel_saved")
	nameFieldLabel := i18n.T(c, "bot_channel_name")
	nameRequiredMsg := i18n.T(c, "bot_channel_required_field", "field", nameFieldLabel)
	fieldRequiredMsgs := make(map[string]string)
	if drv, ok := bot.BuiltinChannelDriver(d.driver); ok {
		for _, fk := range drv.Fields {
			fieldRequiredMsgs[fk] = i18n.T(c, "bot_channel_required_field", "field", i18n.T(c, "bot_channel_field_"+fk))
		}
	}
	submit := func() {
		if locked {
			return
		}
		if strings.TrimSpace(d.name) == "" {
			d.problem = nameRequiredMsg
			return
		}
		if drv, ok := bot.BuiltinChannelDriver(d.driver); ok {
			for _, fieldKey := range drv.Fields {
				retained := bot.ChannelSecretField(fieldKey) && slices.Contains(d.configuredSecrets, fieldKey)
				if strings.TrimSpace(d.config[fieldKey]) == "" && !retained {
					d.problem = fieldRequiredMsgs[fieldKey]
					return
				}
			}
		}
		d.busy = true
		d.problem = ""
		cfg := make(map[string]string, len(d.config))
		for k, v := range d.config {
			if tv := strings.TrimSpace(v); tv != "" {
				cfg[k] = tv
			}
		}
		ch := bot.ChannelConfig{
			ID:                 d.id,
			Kind:               bot.ChannelKindBuiltin,
			Driver:             d.driver,
			Name:               strings.TrimSpace(d.name),
			Target:             strings.TrimSpace(d.target),
			TargetRecipient:    d.targetRecipient,
			Enabled:            d.enabled,
			AllowOwnerCommands: d.allowOwnerCommands,
			OwnerExternalID:    strings.TrimSpace(d.ownerExternalID),
			Config:             cfg,
		}
		if ch.OwnerExternalID != "" {
			ch.ExternalMembers = []bot.ExternalMember{{
				ID:   ch.OwnerExternalID,
				Role: bot.ExternalMemberOwner,
			}}
		}
		p.callBotAction("save_channel", map[string]any{
			"channel":           ch,
			"expected_revision": d.expectedRevision,
		}, func(_ json.RawMessage, err error) {
			d.busy = false
			if err != nil {
				d.problem = err.Error()
				p.invalidate()
				return
			}
			d.close()
			p.postToast(kit.Done, savedMsg)
			p.refreshBotState()
		})
	}

	open := true
	w, h := c.Size()
	width := min(max(w-64, 320), float32(540))
	maxBodyH := max(h-220, 220)
	kit.Dialog(c.Key("bot-channel-dialog"), &open, func() {
		kit.DialogHeader(c, heading)
		ui.Scroll(c.Key("scroll")).FillWidth().MaxHeight(maxBodyH).Children(func() {
			ui.Column(c.Key("fields")).FillWidth().Gap(kit.FormFieldGap).Children(func() {
				driverLabel := i18n.T(c, "bot_channel_driver")
				channelStackField(c, "driver", driverLabel, func() {
					el, changed := kit.SelectField(c.Key("driver-sel"), "bot-channel-driver", &d.driver, kit.SelectProps{
						Options:  opts,
						Label:    driverLabel,
						Disabled: locked || d.id != "",
					})
					el.FillWidth()
					if changed {
						d.config = map[string]string{}
						d.configuredSecrets = nil
						d.problem = ""
						d.resetQR()
					}
				})

				if drv, ok := bot.BuiltinChannelDriver(d.driver); ok {
					kit.Alert(c, "guide", kit.Info, i18n.T(c, "bot_channel_guide_"+drv.ID), nil)
					if drv.QRLogin {
						p.renderChannelQRLogin(c, d, locked)
					}
				}

				nameReqLabel := nameFieldLabel + " *"
				channelStackField(c, "name", nameReqLabel, func() {
					ui.TextInput(c.Key("name-in"), &d.name).
						Label(nameReqLabel).
						Placeholder(i18n.T(c, "bot_channel_name_placeholder")).
						FillWidth().Disabled(locked).OnSubmit(submit)
				})

				if drv, ok := bot.BuiltinChannelDriver(d.driver); ok {
					for _, fieldKey := range drv.Fields {
						fk := fieldKey
						retained := bot.ChannelSecretField(fk) && slices.Contains(d.configuredSecrets, fk)
						fldLabel := i18n.T(c, "bot_channel_field_"+fk)
						if !retained {
							fldLabel += " *"
						}
						placeholder := i18n.T(c, "bot_channel_field_"+fk+"_placeholder")
						if retained {
							placeholder = i18n.T(c, "bot_channel_keep_secret")
						}
						val := d.config[fk]
						channelStackField(c, "fld-"+fk, fldLabel, func() {
							in := ui.TextInput(c.Key("in"), &val).
								Label(fldLabel).
								Placeholder(placeholder).
								FillWidth().Disabled(locked).OnSubmit(submit)
							if bot.ChannelSecretField(fk) {
								in.Password()
							}
						})
						d.config[fk] = val
					}
				}

				targetLabel := i18n.T(c, "bot_channel_target")
				channelStackField(c, "target", targetLabel, func() {
					ui.TextInput(c.Key("target-in"), &d.target).
						Label(targetLabel).
						Placeholder(i18n.T(c, "bot_channel_target_placeholder")).
						FillWidth().Disabled(locked).OnSubmit(submit)
				})

				ownerLabel := i18n.T(c, "bot_channel_owner_id")
				channelStackField(c, "owner", ownerLabel, func() {
					ui.TextInput(c.Key("owner-in"), &d.ownerExternalID).
						Label(ownerLabel).
						Placeholder(i18n.T(c, "bot_channel_owner_id_placeholder")).
						FillWidth().Disabled(locked).OnSubmit(submit)
				})

				kit.FormSwitch(c, "enabled", i18n.T(c, "bot_channel_enabled"), "", &d.enabled, locked)
				kit.FormSwitch(c, "allow-owner", i18n.T(c, "bot_channel_allow_owner"), "", &d.allowOwnerCommands, locked)
			})
		})
		if d.problem != "" {
			ui.Text(c.Key("error"), d.problem).FontSize(kit.RowFont).TextColor(pal.Danger)
		}
		kit.DialogFooter(c, func() {
			kit.Secondary(c.Key("cancel"), i18n.T(c, "bot_channel_cancel")).Disabled(d.busy).OnClick(func() {
				d.close()
			})
			kit.PrimaryBusy(c.Key("save"), i18n.T(c, "bot_channel_save"), locked, d.busy).OnClick(submit)
		})
	}, kit.DialogOptions{Close: func() {
		if !d.busy {
			d.close()
		}
	}}).Width(width).Label(heading)
	if !open && !d.busy {
		d.close()
	}
}
