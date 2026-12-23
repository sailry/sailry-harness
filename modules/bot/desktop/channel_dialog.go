package botdesktop

import (
	"cmp"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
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

type channelDialogState struct {
	revision *ui.Signal[uint64]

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

func (d *channelDialogState) changed() {
	if d.revision != nil {
		d.revision.Set(d.revision.Peek() + 1)
	}
}

func (d *channelDialogState) resetQR() {
	d.qrToken, d.qrURL, d.qrStatus, d.qrErr = "", "", "", ""
	d.qrBusy = false
	d.qrNextPoll = time.Time{}
	d.qrAttempt++
}

func (d *channelDialogState) close() {
	defer d.changed()
	d.resetQR()
	d.open = false
	d.busy = false
	d.problem = ""
}

func (d *channelDialogState) openNew(recipientKey string) {
	defer d.changed()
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
	defer d.changed()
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
	ui.Column().Key(key).Style(style.Width(style.Fill), style.Gap(kit.FormLabelGap)).Children(func() {
		ui.Text(label).Key("lbl").Style(style.FontSize(kit.RowFont), style.TextColor(func() style.Color { return theme.Of(c).HeadingInk() }))
		body()
	})
}

func (p *controller) renderChannelQRLogin(c *ui.Context, d *channelDialogState, locked bool) {
	pal := theme.Of(c)
	if !locked && d.qrToken != "" && !d.qrBusy && (d.qrStatus == "wait" || d.qrStatus == "scaned") {
		if wait := time.Until(d.qrNextPoll); wait > 0 {
			ui.OnCleanup(c.After(wait, d.changed))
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
					d.changed()
					p.invalidate()
					return
				}
				var res struct {
					Status string            `json:"status"`
					Config map[string]string `json:"config"`
				}
				if json.Unmarshal(raw, &res) != nil {
					d.qrNextPoll = time.Now().Add(qrErrorBackoff)
					d.changed()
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
				d.changed()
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
		defer d.changed()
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
				d.changed()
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
				d.changed()
				p.invalidate()
				return
			}
			d.qrToken, d.qrURL, d.qrStatus, d.qrErr = res.QRToken, res.QRURL, "wait", ""
			d.qrNextPoll = time.Time{}
			d.changed()
			p.invalidate()
		})
	}

	ui.Column().Key("qr-login").Style(style.Width(style.Fill), style.Gap(10), style.Padding(12, 14), style.Radius(pal.Radius), style.BorderWidth(1), style.BorderColor(pal.Primary.Alpha(0.24)), style.Background(pal.Background.Mix(pal.Primary, 0.06))).Children(func() {
		ui.Row().Key("qr-head").Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(12)).Children(func() {
			ui.Column().Key("qr-meta").Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
				ui.Text(i18n.T(c, "bot_channel_qr_login")).Key("qr-title").Style(style.FontSize(kit.RowFont), style.TextColor(pal.Foreground))
				switch {
				case d.qrErr != "":
					ui.Text(d.qrErr).Key("qr-err").Style(style.FontSize(kit.RowFont), style.LineHeight(20.0/14), style.TextColor(pal.Danger))
				case d.qrStatus == "loading":
					ui.Text(i18n.T(c, "bot_channel_qr_loading")).Key("qr-loading").Style(style.FontSize(kit.RowFont), style.LineHeight(20.0/14), style.TextColor(pal.Description()))
				case d.qrStatus == "wait":
					ui.Text(i18n.T(c, "bot_channel_qr_wait")).Key("qr-wait").Style(style.FontSize(kit.RowFont), style.LineHeight(20.0/14), style.TextColor(pal.Description()))
				case d.qrStatus == "scaned":
					ui.Text(i18n.T(c, "bot_channel_qr_scaned")).Key("qr-scaned").Style(style.FontSize(kit.RowFont), style.LineHeight(20.0/14), style.TextColor(pal.Info))
				case d.qrStatus == "expired":
					ui.Text(i18n.T(c, "bot_channel_qr_expired")).Key("qr-expired").Style(style.FontSize(kit.RowFont), style.LineHeight(20.0/14), style.TextColor(pal.Warning))
				case d.qrStatus == "confirmed":
					ui.Text(i18n.T(c, "bot_channel_qr_confirmed")).Key("qr-ok").Style(style.FontSize(kit.RowFont), style.LineHeight(20.0/14), style.TextColor(pal.Success))
				}
			})
			kit.Secondary(c, btnLabel).Key("qr-btn").Style(style.Shrink(0)).Disabled(locked || d.qrStatus == "loading").OnClick(startQR)
		})
		if d.qrURL != "" && d.qrStatus != "confirmed" {
			ui.Column().Key("qr-body").Style(style.Width(style.Fill), style.Align(style.Center), style.Padding(4, 0)).Children(func() {
				kit.QRCode(c, "qr-img", d.qrURL, 180)
			})
		}
	})
}

func (p *controller) renderChannelDialog(c *ui.Context) {
	d := &p.channel
	if d.revision == nil {
		d.revision = ui.NewSignal(uint64(0))
	}
	ui.DynamicOn(func() *bot.ChannelConfig { d.revision.Get(); return d.deleting }, func(src *bot.ChannelConfig) {

		// Delete confirmation dialog.
		if src != nil {
			kit.Confirm(c, ui.NewSignal(true), func() kit.Confirmation {
				name := cmp.Or(strings.TrimSpace(src.Name), i18n.T(c, "bot_channel_driver_"+src.Driver))
				return kit.Confirmation{
					Title:       i18n.T(c, "bot_channel_delete_title"),
					Message:     i18n.T(c, "bot_channel_delete_message", "source", name),
					Buttons:     []string{i18n.T(c, "bot_channel_cancel"), i18n.T(c, "bot_contact_delete")},
					Cancel:      0,
					Default:     0,
					Destructive: []int{1},
				}
			}, func(choice int) {
				if d.deleting != src {
					return
				}
				d.deleting = nil
				d.changed()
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
			})
		}
	})
	type form struct {
		open, busy, connected, confirmed bool
		id, driver                       string
	}
	// Only form changes and localized copy should rebuild the editor.
	// Keep controller publications and QR polling out of the dialog binding.
	editor := ui.NewMemo(func() form {
		p.observe()
		d.revision.Get()
		if !d.open {
			return form{}
		}
		return form{d.open, d.busy, p.connected(), d.qrStatus == "confirmed", d.id, d.driver}
	})
	ui.Dynamic(func() {
		state := editor.Get()
		if !state.open {
			return
		}
		locked := !state.connected || state.busy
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
			if locked || d.busy || !d.open || !p.connected() {
				return
			}
			defer d.changed()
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
			attempt := d.qrAttempt
			p.callBotAction("save_channel", map[string]any{
				"channel":           ch,
				"expected_revision": d.expectedRevision,
			}, func(_ json.RawMessage, err error) {
				if attempt != d.qrAttempt {
					return
				}
				d.busy = false
				if err != nil {
					d.problem = err.Error()
					d.changed()
					p.invalidate()
					return
				}
				d.close()
				p.postToast(kit.Done, savedMsg)
				p.refreshBotState()
			})
		}

		// The dialog mounts its children in a separate scope. Bind the
		// translated field labels there and keep colors on the controls.
		fields := func() {
			driverLabel := i18n.T(c, "bot_channel_driver")
			channelStackField(c, "driver", driverLabel, func() {
				el := kit.SelectField(c, "bot-channel-driver", draftSignal(&d.driver, func() {
					d.config = map[string]string{}
					d.configuredSecrets = nil
					d.problem = ""
					d.resetQR()
					d.changed()
				}), kit.SelectProps{
					Options:  opts,
					Label:    driverLabel,
					Disabled: locked || d.id != "",
				}).Key("driver-sel")
				el.Style(style.Width(style.Fill))

			})

			if drv, ok := bot.BuiltinChannelDriver(d.driver); ok {
				kit.Alert(c, "guide", kit.Info, i18n.T(c, "bot_channel_guide_"+drv.ID), nil)
				if drv.QRLogin {
					ui.Dynamic(func() { d.revision.Get(); p.renderChannelQRLogin(c, d, locked) })
				}
			}

			nameReqLabel := nameFieldLabel + " *"
			channelStackField(c, "name", nameReqLabel, func() {
				ui.TextInput(draftSignal(&d.name)).OnSubmit(submit).Key("name-in").
					Label(nameReqLabel).
					Placeholder(i18n.T(c, "bot_channel_name_placeholder")).Style(style.Width(style.Fill)).Disabled(locked)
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
						ui.TextInput(draftSignal(&val, func() { d.config[fk] = val })).Password(bot.ChannelSecretField(fk)).OnSubmit(submit).Key("in").
							Label(fldLabel).
							Placeholder(placeholder).Style(style.Width(style.Fill)).Disabled(locked)
					})
				}
			}

			targetLabel := i18n.T(c, "bot_channel_target")
			channelStackField(c, "target", targetLabel, func() {
				ui.TextInput(draftSignal(&d.target)).OnSubmit(submit).Key("target-in").
					Label(targetLabel).
					Placeholder(i18n.T(c, "bot_channel_target_placeholder")).Style(style.Width(style.Fill)).Disabled(locked)
			})

			ownerLabel := i18n.T(c, "bot_channel_owner_id")
			channelStackField(c, "owner", ownerLabel, func() {
				ui.TextInput(draftSignal(&d.ownerExternalID)).OnSubmit(submit).Key("owner-in").
					Label(ownerLabel).
					Placeholder(i18n.T(c, "bot_channel_owner_id_placeholder")).Style(style.Width(style.Fill)).Disabled(locked)
			})

			kit.FormSwitch(c, "enabled", i18n.T(c, "bot_channel_enabled"), "", draftSignal(&d.enabled), locked)
			kit.FormSwitch(c, "allow-owner", i18n.T(c, "bot_channel_allow_owner"), "", draftSignal(&d.allowOwnerCommands), locked)
		}
		cancelLabel := i18n.T(c, "bot_channel_cancel")
		saveLabel := i18n.T(c, "bot_channel_save")
		size := c.Size()
		kit.Dialog(c, ui.NewSignal(true), func(panel ui.Element) {
			panel.Key("bot-channel-dialog").Style(style.Width(func() float32 { return min(max(size.Get().Width-64, 320), 540) })).Label(heading)
			kit.DialogHeader(c, heading)
			ui.ScrollView().Key("scroll").Style(style.Width(style.Fill), style.MaxHeight(func() float32 { return max(size.Get().Height-220, 220) })).Children(func() {
				ui.Column().Key("fields").Style(style.Width(style.Fill), style.Gap(kit.FormFieldGap)).Children(func() {
					ui.Dynamic(fields)
				})
			})
			problem := ui.NewMemo(func() string { d.revision.Get(); return d.problem })
			ui.Dynamic(func() {
				if message := problem.Get(); message != "" {
					ui.Text(message).Key("error").Style(style.FontSize(kit.RowFont), style.TextColor(func() style.Color { return theme.Of(c).Danger }))
				}
			})
			kit.DialogFooter(c, func() {
				kit.Secondary(c, cancelLabel).Key("cancel").Disabled(d.busy).OnClick(func() {
					d.close()
				})
				kit.PrimaryBusy(c, saveLabel, locked, d.busy).Key("save").OnClick(submit)
			})
		}, kit.DialogOptions{Close: func() {
			if !d.busy {
				d.close()
			}
		}})
	})
}

func draftSignal[T comparable](field *T, changed ...func()) *ui.Signal[T] {
	value := ui.NewSignal(*field)
	ui.Watch(value.Get, func(next, _ T) {
		if *field == next {
			return
		}
		*field = next
		for _, fn := range changed {
			fn()
		}
	})
	return value
}
