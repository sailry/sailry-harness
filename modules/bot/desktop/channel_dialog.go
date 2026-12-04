package botdesktop

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	bot "github.com/sailry/sailry-harness/modules/bot/service"
)

type channelDialogKey struct{}

type channelDialogState struct {
	open               bool
	busy               bool
	errText            string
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
	qrToken            string
	qrURL              string
	qrStatus           string
}

func channelDialogOf(c *ui.Context) *channelDialogState {
	return ui.Local(c.Root(), channelDialogKey{}, func() channelDialogState {
		return channelDialogState{config: map[string]string{}}
	})
}

func (d *channelDialogState) openNew(recipientKey string) {
	d.open = true
	d.busy = false
	d.errText = ""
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
	d.qrToken, d.qrURL, d.qrStatus = "", "", ""
}

func (d *channelDialogState) openEdit(ch bot.ChannelConfig) {
	d.open = true
	d.busy = false
	d.errText = ""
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
	d.qrToken, d.qrURL, d.qrStatus = "", "", ""
}

func (p *controller) renderChannelDialog(c *ui.Context) {
	d := channelDialogOf(c)
	if !d.open {
		return
	}
	pal := theme.Of(c)
	title := i18n.T(c, "bot_channel_add")
	if d.id != "" {
		title = i18n.T(c, "bot_channel_edit")
	}
	opts := make([]kit.SelectOption, 0, len(p.builtinDrivers))
	for _, drv := range p.builtinDrivers {
		opts = append(opts, kit.SelectOption{
			Value: drv.ID,
			Label: i18n.T(c, "bot_channel_driver_"+drv.ID),
		})
	}
	savedMsg := i18n.T(c, "bot_channel_saved")
	submit := func() {
		if d.busy {
			return
		}
		d.busy = true
		d.errText = ""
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
			Config:             maps.Clone(d.config),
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
				d.errText = err.Error()
				p.invalidate()
				return
			}
			d.open = false
			kit.Toast(c, kit.Done, savedMsg)
			p.refreshBotState()
		})
	}

	kit.Dialog(c.Key("bot-channel-dialog"), &d.open, func() {
		ui.Column(c.Key("form")).Width(420).Gap(10).Children(func() {
			ui.Text(c.Key("title"), title).FontSize(16).FontWeight(600).TextColor(pal.Foreground)
			if d.errText != "" {
				kit.Alert(c, "err", kit.Negative, d.errText, nil)
			}
			if _, changed := kit.SelectField(c.Key("driver"), "bot-channel-driver", &d.driver, kit.SelectProps{
				Options:  opts,
				Label:    i18n.T(c, "bot_channel_driver"),
				Disabled: d.busy || d.id != "",
			}); changed {
				d.config = map[string]string{}
				d.configuredSecrets = nil
				d.qrToken, d.qrURL, d.qrStatus = "", "", ""
			}
			ui.TextInput(c.Key("name"), &d.name).
				Label(i18n.T(c, "bot_channel_name")).
				Placeholder(i18n.T(c, "bot_channel_name_placeholder")).
				FillWidth().Disabled(d.busy).OnSubmit(submit)

			if drv, ok := bot.BuiltinChannelDriver(d.driver); ok {
				if drv.QRLogin {
					ui.Row(c.Key("qr-row")).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
						kit.Secondary(c.Key("qr-btn"), i18n.T(c, "bot_channel_qr_start")).Disabled(d.busy).OnClick(func() {
							p.callBotAction("start_channel_qr", map[string]any{"driver": d.driver}, func(raw json.RawMessage, err error) {
								if err != nil {
									d.errText = err.Error()
									p.invalidate()
									return
								}
								var res struct {
									QRToken string `json:"qr_token"`
									QRURL   string `json:"qr_url"`
								}
								if json.Unmarshal(raw, &res) == nil {
									d.qrToken, d.qrURL, d.qrStatus = res.QRToken, res.QRURL, "wait"
									p.invalidate()
								}
							})
						})
						if d.qrStatus != "" {
							ui.Text(c.Key("qr-st"), i18n.T(c, "bot_channel_qr_waiting")).FontSize(13).TextColor(pal.MutedForeground)
						}
					})
				}
				for _, fieldKey := range drv.Fields {
					val := d.config[fieldKey]
					placeholder := ""
					if bot.ChannelSecretField(fieldKey) && slices.Contains(d.configuredSecrets, fieldKey) {
						placeholder = i18n.T(c, "bot_channel_keep_secret")
					}
					ui.TextInput(c.Key("fld-"+fieldKey), &val).
						Label(i18n.T(c, "bot_channel_field_"+fieldKey)).
						Placeholder(placeholder).
						FillWidth().Disabled(d.busy).OnSubmit(submit)
					d.config[fieldKey] = val
				}
			}

			ui.TextInput(c.Key("target"), &d.target).
				Label(i18n.T(c, "bot_channel_target")).
				FillWidth().Disabled(d.busy).OnSubmit(submit)

			ui.TextInput(c.Key("owner-id"), &d.ownerExternalID).
				Label(i18n.T(c, "bot_channel_owner_id")).
				FillWidth().Disabled(d.busy).OnSubmit(submit)

			kit.SwitchRow(c, "enabled", i18n.T(c, "bot_channel_enabled"), "", &d.enabled)
			kit.SwitchRow(c, "allow-owner", i18n.T(c, "bot_channel_allow_owner"), "", &d.allowOwnerCommands)

			ui.Row(c.Key("actions")).FillWidth().Justify(ui.End).Gap(8).Padding(6, 0, 0, 0).Children(func() {
				kit.Secondary(c.Key("cancel"), i18n.T(c, "bot_channel_cancel")).Disabled(d.busy).OnClick(func() {
					d.open = false
				})
				kit.Primary(c.Key("save"), i18n.T(c, "bot_channel_save"), d.busy).OnClick(submit)
			})
		})
	}, kit.DialogOptions{Close: func() { d.open = false }})
}
