package desktop

import (
	"runtime"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// methodLabels name SSH authentication methods within the installation flow.
var methodLabels = []string{"host_pairing_mode", "ssh_password", "ssh_private_key", "ssh_key_file", "ssh_agent_short", "host_wsl"}

// hostOS is the system the methods are offered for.
var hostOS = runtime.GOOS

// sshMethods are the authentication methods this Node can use to install a
// Host.
func sshMethods() []settings.Method {
	return []settings.Method{settings.ByPassword, settings.ByPrivateKey, settings.ByKeyFile}
}

// installable reports whether the form has the inputs required by its method.
func installable(draft settings.ConnectionDraft) bool {
	switch method := draft.Method; {
	case method == settings.ByPairing:
		return len(draft.Code) == 6
	case method == settings.ByWSL:
		return draft.Distribution != ""
	}
	return true
}

// relayOptions are the connection servers: the public network, the named
// relays, and a custom address.
func relayOptions(c *ui.Context, relays []string) []string {
	options := []string{i18n.T(c, "pairing_relay_direct")}
	for _, label := range relays {
		options = append(options, relayName(c, label))
	}
	return append(options, i18n.T(c, "pairing_relay_custom"))
}

func relayName(c *ui.Context, label string) string {
	label = strings.TrimSpace(label)
	if label == "" {
		return i18n.T(c, "pairing_relay_selected")
	}
	// Presets can carry a hostname alongside a region or a latency.
	for _, field := range strings.Fields(label) {
		field = strings.Trim(field, "()")
		if strings.Contains(field, "://") || strings.HasPrefix(field, "/") ||
			strings.Contains(field, ":") && !strings.HasSuffix(field, ":") ||
			strings.Contains(field, ".") && !strings.HasSuffix(field, ".") {
			return i18n.T(c, "pairing_relay_selected")
		}
	}
	return label
}

// addHost offers a desktop-issued invitation or the product's installer.
func addHost(c *ui.Context, m *settings.Model) {
	pr := m.ConnectionForm()
	if !pr.AddOpen {
		m.ConnectionFailure = nil
		return
	}
	title := i18n.T(c, "host_add")
	type addState struct {
		method, saved                                                      settings.Method
		pending, recovery, sshUnavailable, wslUnavailable, loading, loaded bool
	}
	state := settings.ObserveValue(m, func() addState {
		status := pr.Status
		return addState{pr.Method, status.Saved, m.ConnectionPending, status.Recovery, status.SSHUnavailable, status.WSLUnavailable, status.DistributionsLoading, status.DistributionsLoaded}
	})
	distributions := settings.ObserveRows(m, func() []string { return pr.Status.Distributions })
	type report struct {
		stage   string
		failure settings.ConnectionFailure
		failed  bool
	}
	progress := settings.ObserveValue(m, func() report {
		if m.ConnectionPending && pr.Method != settings.ByPairing {
			return report{stage: m.ConnectionStage}
		}
		if m.ConnectionFailure != nil {
			return report{failed: true, failure: *m.ConnectionFailure}
		}
		return report{}
	})
	var tabs float32
	code := draft(&pr.Code)
	ui.Watch(settings.ObserveValue(m, func() string { return pr.Code }), func(next, _ string) { code.Set(next) })
	draw := func() {
		current := state()
		locked := current.pending || current.recovery
		if current.method == settings.ByWSL {
			distributions()
		}
		tabs = 0
		if pr.Status.WSLUnavailable && pr.Method == settings.ByWSL || pr.Status.SSHUnavailable && pr.Method.SSH() {
			pr.Method = settings.ByPairing
		}
		kit.DialogHeader(c, title)
		kit.DialogBody(c).Key("body").Style(style.Grow(1), style.Shrink(1), style.Gap(16)).Children(func() {
			modes := []settings.Method{settings.ByPairing}
			names := []string{i18n.T(c, "host_pairing_mode")}
			if !pr.Status.SSHUnavailable {
				modes = append(modes, settings.ByPassword)
				names = append(names, i18n.T(c, "host_ssh_mode"))
			}
			if hostOS == "windows" && !pr.Status.WSLUnavailable {
				modes = append(modes, settings.ByWSL)
				names = append(names, i18n.T(c, "host_wsl"))
			}
			choice := 0
			for index, mode := range modes {
				if mode == pr.Method || mode.SSH() && pr.Method.SSH() {
					choice = index
					break
				}
			}
			props := kit.SegmentedProps{Block: true, Natural: true}
			if len(names) > 1 {
				tabs = kit.SegmentedWidth(c, names, props)
				kit.Segmented(c, "mode", draft(&choice, func() {
					switch selected := modes[choice]; {
					case selected == settings.ByPairing:
						pr.Method = settings.ByPairing
					case selected.SSH():
						if !pr.Authentication.SSH() {
							pr.Authentication = settings.ByPassword
						}
						pr.Method = pr.Authentication
					case selected == settings.ByWSL:
						pr.Method = settings.ByWSL
					}
					m.Refresh()
				}), names, props).Disabled(locked).Label(i18n.T(c, "connection"))
			}
			switch method := pr.Method; {
			case method == settings.ByPairing:
				kit.InputOTP(c, "input", code, kit.InputOTPProps{Length: 6, Size: kit.SizeLarge, Fill: true}).Disabled(m.ConnectionPending).Label(i18n.T(c, "host_pairing_mode"))
			case method == settings.ByWSL:
				connectionRelayFields(c, m, &pr.Relay, &pr.Address, &m.ConnectionRelays, locked, false)
				wslFields(c, pr, locked)
			default:
				connectionRelayFields(c, m, &pr.Relay, &pr.Address, &m.ConnectionRelays, locked, false)
				offered := sshMethods()
				names := make([]string, len(offered))
				for index, method := range offered {
					names[index] = i18n.T(c, methodLabels[method])
				}
				choice := max(slices.Index(offered, method), 0)
				label := i18n.T(c, "ssh_authentication")
				kit.Field(c, "authentication", label, "", func() {
					tabs = max(tabs, kit.SegmentedWidth(c, names, props))
					kit.Segmented(c, "method", draft(&choice, func() { pr.Authentication = offered[choice]; pr.Method = pr.Authentication; m.Refresh() }), names, props).Disabled(locked).Label(label)
				})
				pr.Authentication = offered[choice]
				pr.Method = pr.Authentication
				sshFields(c, pr, m, locked)
			}
			ui.Dynamic(func() {
				progress()
				switch failure := m.ConnectionFailure; {
				case m.ConnectionPending && pr.Method != settings.ByPairing:
					installProgress(c, m.ConnectionStage, !pr.Status.Recovery)
				case failure != nil:
					text := i18n.T(c, failure.Title)
					if failure.Detail != "" {
						text += "\n" + failure.Detail
					}
					kit.Alert(c, "failure", failure.Tone, text, nil)
				}
			})
		})
		action := i18n.T(c, "host_install")
		if pr.Method == settings.ByPairing {
			action = i18n.T(c, "pairing_connect")
		} else if pr.Status.Recovery {
			action = i18n.T(c, "host_check_status")
		}
		kit.DialogFooter(c, func() {
			kit.Secondary(c, i18n.T(c, "settings_cancel")).Key("cancel").OnClick(func() { pr.AddOpen = false; m.Refresh() })
			// A step under way shows in its button, which cannot start another.
			kit.PrimaryBusy(c, action, false, m.ConnectionPending).Key("ok").Disabled(func() bool {
				if pr.Method == settings.ByPairing {
					return m.ConnectionPending || len(code.Get()) != 6
				}
				return m.ConnectionPending || !pr.Status.Recovery && !installable(m.ConnectionDraft())
			}).OnClick(func() {
				defer m.Refresh()
				m.ConnectionFailure = nil
				if m.ConnectionActions == nil || m.ConnectionActions.Add == nil {
					kit.Message(c, i18n.T(c, "preview_notice"))
					return
				}
				draft := m.ConnectionDraft()
				generation := m.ConnectionGeneration()
				completed := func(ok bool) {
					current := m.ConnectionDraft()
					current.Relay = draft.Relay
					if ok && generation == m.ConnectionGeneration() && draft == current {
						pr.AddOpen = false
						m.Refresh()
					}
				}
				// Checking asks the host what became of the installation
				// already sent; it never sends another.
				if pr.Method != settings.ByPairing && pr.Status.Recovery {
					if m.ConnectionActions.CheckStatus != nil {
						m.ConnectionActions.CheckStatus(completed)
					}
					return
				}
				m.ConnectionActions.Add(draft, completed)
			})
		})
	}
	kit.Dialog(c, draft(&pr.AddOpen, m.Refresh), func(panel ui.Element) {
		ui.Dynamic(draw)
		panel.Key("add-host").Style(style.Width(func() float32 {
			return min(max(pairingWidth, tabs+2*kit.DialogInset), c.Size().Get().Width-48)
		})).Label(title)
	})
}

// installSteps are an installation's stages in order, by the keys its
// progress reports (live sshProgressKey) and the label each shows as a step.
var installSteps = [...][2]string{
	{"connection_connecting", "host_step_connect"},
	{"host_install_detecting", "host_install_detecting"},
	{"host_install_installing", "host_install_installing"},
	{"host_install_pairing", "host_step_pair"},
}

// installProgress is the attempt under way: an installation's steps, those
// done checked, the current one turning and those ahead faint, in a muted
// panel; pairing or checking an installation, its one stage turning.
func installProgress(c *ui.Context, stage string, installing bool) {
	p := theme.Of(c)
	if stage == "" {
		stage = "connection_connecting"
	}
	current := -1
	for index, step := range installSteps {
		if step[0] == stage {
			current = index
		}
	}
	ui.Column().Key("progress").Style(style.Width(style.Fill), style.Gap(10), style.Padding(12), style.Radius(p.Radius), style.Background(p.Muted)).Role(ui.RoleStatus).Children(func() {
		row := func(key any, label string, state int) {
			ui.Row().Key(key).Style(style.Gap(10), style.Align(style.Center)).Children(func() {
				ui.Box().Key("mark").Style(style.Size(16, 16), style.Shrink(0), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
					switch {
					case state < 0:
						ui.Icon(icons.Check).Style(style.FontSize(14), style.TextColor(p.Success))
					case state == 0:
						kit.BusySized(c, 14)
					default:
						ui.Box().Style(style.Size(6, 6), style.Radius(3), style.Background(p.MutedForeground.Alpha(0.4)))
					}
				})
				color := p.Foreground
				if state != 0 {
					color = p.MutedForeground
				}
				ui.Text(label).Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.TextColor(color))
			})
		}
		if !installing || current < 0 {
			row("stage", i18n.T(c, stage), 0)
			return
		}
		for index, step := range installSteps {
			row(step[0], i18n.T(c, step[1]), index-current)
		}
	})
}

// sshFields are the name, the host and port on one row, the user, then the
// method's secret; the agent has none. A secret left blank keeps the one the
// dialog already saved for the same method.
func sshFields(c *ui.Context, pr *settings.ConnectionForm, m *settings.Model, locked bool) {
	p := theme.Of(c)
	field := func(key string, value *string) {
		label := i18n.T(c, key)
		kit.Field(c, key, label, "", func() {
			ui.TextInput(draft(value)).Key("input").Disabled(locked).Label(label).Style(style.Width(style.Fill))
		})
	}
	field("settings_name", &pr.Name)
	ui.Row().Key("address").Style(style.Gap(12)).Children(func() {
		ui.Column().Key("host").Style(style.Grow(1), style.MinWidth(0)).Children(func() { field("ssh_host", &pr.Host) })
		ui.Column().Key("port").Style(style.Width(96), style.Shrink(0)).Children(func() { field("ssh_port", &pr.Port) })
	})
	field("ssh_username", &pr.Username)
	keep := ""
	if pr.Status.Saved == pr.Method {
		keep = i18n.T(c, "ssh_keep_credential")
	}
	switch pr.Method {
	case settings.ByPassword:
		label := i18n.T(c, "ssh_password")
		kit.Field(c, "secret", label, keep, func() {
			ui.TextInput(draft(&pr.Password)).Password(true).Key("input").Disabled(locked).Label(label).Style(style.Width(style.Fill))
		})
	case settings.ByPrivateKey:
		label := i18n.T(c, "ssh_private_key")
		kit.Field(c, "key", label, keep, func() {
			ui.TextArea(draft(&pr.Key)).Key("input").Disabled(locked).Label(label).Placeholder(i18n.T(c, "form_private_key_hint")).Style(style.Width(style.Fill), style.Height(96), style.Font("monospace"))
		})
	case settings.ByKeyFile:
		label := i18n.T(c, "ssh_key_path")
		kit.Field(c, "path", label, keep, func() {
			ui.Row().Style(style.Gap(6)).Children(func() {
				key := draft(&pr.Key)
				ui.Watch(settings.ObserveValue(m, func() string { return pr.Key }), func(next, _ string) { key.Set(next) })
				ui.TextInput(key).Key("input").Disabled(locked).Label(label).Placeholder("~/.ssh/id_ed25519").Style(style.Grow(1))
				// Choosing the file reads the disk.
				kit.IconButton(c, icons.FolderOpen, i18n.T(c, "ssh_key_file"), 32, false).Key("browse").Disabled(locked).Style(style.BorderWidth(1), style.BorderColor(p.Input)).OnClick(func() {
					if m.ConnectionActions != nil && m.ConnectionActions.BrowseKey != nil {
						generation, key := m.ConnectionGeneration(), pr.Key
						m.ConnectionActions.BrowseKey(func(path string) {
							if m.Adding() && generation == m.ConnectionGeneration() && pr.Method == settings.ByKeyFile && pr.Key == key {
								pr.Key = path
								m.Refresh()
							}
						})
					} else {
						kit.Message(c, i18n.T(c, "preview_notice"))
					}
				})
			})
		})
	}
	if method := pr.Method; method == settings.ByPrivateKey || method == settings.ByKeyFile {
		label := i18n.T(c, "ssh_passphrase")
		kit.Field(c, "passphrase", label, "", func() {
			ui.TextInput(draft(&pr.Passphrase)).Password(true).Key("input").Disabled(locked).Label(label).Placeholder(i18n.T(c, "form_passphrase_hint")).Style(style.Width(style.Fill))
		})
	}
}

// wslFields are the distribution the Host is installed in, of those the
// Node found.
func wslFields(c *ui.Context, pr *settings.ConnectionForm, locked bool) {
	p := theme.Of(c)
	label := i18n.T(c, "host_wsl_distribution")
	status := pr.Status
	kit.Field(c, "distribution", label, i18n.T(c, "host_wsl_requirement"), func() {
		switch {
		case status.DistributionsLoading:
			kit.Shimmer(c, i18n.T(c, "host_runtime_loading"), 14, p.MutedForeground)
		case len(status.Distributions) > 0:
			settings.Pick(c, "distribution", label, &pr.DistributionChoice, status.Distributions, locked).Style(style.Width(style.Fill))
		case status.DistributionsLoaded:
			ui.Text(i18n.T(c, "host_wsl_empty")).Style(style.FontSize(kit.RowFont), style.TextColor(p.MutedForeground))
		}
	})
}

func connectPhone(c *ui.Context, m *settings.Model) {
	pr := m.ConnectionForm()
	if !pr.PhoneOpen {
		return
	}
	invitationDialog(c, m, &pr.PhoneOpen, "phone", i18n.T(c, "connections_connect_phone"), true)
}

func invitationDialog(c *ui.Context, m *settings.Model, open *bool, key, title string, phone bool) {
	pr := m.ConnectionForm()
	kit.Dialog(c, draft(open, m.Refresh), func(panel ui.Element) {
		panel.Key(key).Style(style.Width(func() float32 { return min(pairingWidth, c.Size().Get().Width-48) })).Label(title)
		ui.Dynamic(func() {
			kit.DialogHeader(c, title)
			kit.DialogBody(c).Key("body").Style(style.Gap(16)).Children(func() {
				connectionRelayFields(c, m, &pr.Relay, &pr.Address, &m.ConnectionRelays, false, true)
				share := settings.ObserveValue(m, func() settings.ShareState { return m.Share })
				ui.Dynamic(func() { share(); invitation(c, m, phone) })
			})
		})
	})
}

func invitation(c *ui.Context, m *settings.Model, phone bool) {
	p := theme.Of(c)
	panel := func(children func()) {
		if !phone {
			codePanel(c, children)
			return
		}
		ui.Column().Key("code").Style(style.Width(style.Fill), style.Padding(20, 20, 18, 20), style.Gap(14), style.Align(style.Center), style.Radius(p.RadiusLg), style.Background(p.Foreground.Alpha(0.03)), style.BorderWidth(1), style.BorderColor(p.Border)).Children(children)
	}
	panel(func() {
		ready := m.Live && m.Share.Kind == "ready" && len(m.Share.Code) == 6
		if phone && ready && m.Share.PhoneQR != "" {
			ui.DynamicOn(func() float32 {
				return min(184, max(96, c.Size().Get().Width-150))
			}, func(size float32) {
				kit.QRCode(c, "phone-qr", m.Share.PhoneQR, size)
			})
			ui.Text(i18n.T(c, "pairing_phone_scan_hint")).Key("scan-hint").Style(style.FontSize(kit.RowFont), style.TextColor(p.BodyInk()), style.TextAlign(style.Center))
		}
		if !phone || ready {
			code := ""
			if ready {
				code = m.Share.Code
			}
			ui.ButtonBase().Key("copy").Label(i18n.T(c, "menu_copy")).Disabled(!ready).Style(style.AlignSelf(style.Stretch), style.Padding(0)).OnClick(func() { c.Clipboard().SetText(code) }).Children(func() {
				kit.DisplayOTP(c, "digits", code)
			})
		}
		switch {
		case !m.Live:
			ui.Text(i18n.T(c, "pairing_preview_disabled")).Style(style.FontSize(kit.RowFont), style.TextColor(p.SecondaryInk()), style.TextAlign(style.Center))
		case m.Share.Kind == "failed":
			kit.Secondary(c, i18n.T(c, "update_retry")).Key("retry").OnClick(func() {
				if m.ConnectionActions != nil && m.ConnectionActions.RetryShare != nil {
					m.ConnectionActions.RetryShare()
				}
			})
		case ready:
			ui.Text(i18n.T(c, "pairing_refresh_hint")).Key("refresh-hint").Style(style.FontSize(kit.RowFont), style.TextColor(p.SecondaryInk()), style.TextAlign(style.Center))
		default:
			key := "pairing_preparing"
			if m.Share.Kind == "checking" {
				key = "pairing_relay_checking"
			}
			kit.Shimmer(c, i18n.T(c, key), 14, p.SecondaryInk())
		}
	})
}

// joinExecutor shares this computer as an executor by displaying a 6-digit
// pairing code that another desktop enters under Add executor.
func joinExecutor(c *ui.Context, m *settings.Model) {
	pr := m.ConnectionForm()
	if !pr.JoinOpen {
		return
	}
	invitationDialog(c, m, &pr.JoinOpen, "join-executor", i18n.T(c, "connections_join_executor"), false)
}

const pairingWidth = 440

// codePanel holds the code across the dialog with its status centered below.
func codePanel(c *ui.Context, children func()) {
	ui.Column().Key("code").Style(style.Width(style.Fill), style.PaddingY(12), style.Gap(12), style.Align(style.Center)).Children(children)
}

// relayField is a relay control under its label, or alone where the
// dialog says what it is for (bare): the control still names itself.
func relayField(c *ui.Context, key, label string, bare bool, control func()) {
	if bare {
		ui.Column().Key(key).Children(control)
		return
	}
	kit.Field(c, key, label, "", control)
}

// Relay measurements arrive independently from pairing and SSH input.
// Compare the reported duration, not the address of the latest sample.
func connectionRelayFields(c *ui.Context, m *settings.Model, relay *int, address *string, choices *[]settings.RelayChoice, disabled, bare bool) {
	type choice struct {
		label, key                string
		custom, pending, measured bool
		millis                    uint64
	}
	options := settings.ObserveRowsBy(m, func() []settings.RelayChoice { return *choices }, func(r settings.RelayChoice) choice {
		v := choice{label: r.Label, key: r.LabelKey, custom: r.Custom, pending: r.Pending}
		if !r.Pending && r.Millis != nil {
			v.measured, v.millis = true, *r.Millis
		}
		return v
	})
	fallback := settings.ObserveRows(m, func() []string { return m.Relays })
	selected := ui.NewSignal(*relay)
	ui.Watch(settings.ObserveValue(m, func() int { return *relay }), func(next, _ int) { selected.Set(next) })
	ui.Dynamic(func() {
		// A host may switch presets after loading the relay catalog.
		selected.Get()
		rows := options()
		var labels []string
		if len(rows) == 0 {
			labels = relayOptions(c, fallback())
		} else {
			labels = make([]string, len(rows))
			for i, row := range rows {
				label := relayName(c, row.label)
				if row.key != "" {
					label = i18n.T(c, row.key)
				}
				if row.measured {
					label += "  " + i18n.T(c, "usage_duration_ms", "value", row.millis)
				}
				labels[i] = label
			}
		}
		title := i18n.T(c, "pairing_relay_server")
		relayField(c, "relay", title, bare, func() {
			settings.Pick(c, "relay", title, relay, labels, disabled).Style(style.Width(style.Fill)).OnChange(func() { selected.Set(*relay) })
		})
	})
	ui.Show(func() bool {
		index, rows := selected.Get(), options()
		if len(rows) == 0 {
			return index == len(fallback())+1
		}
		return index >= 0 && index < len(rows) && rows[index].custom
	}, func() {
		value := draft(address)
		ui.Watch(settings.ObserveValue(m, func() string { return *address }), func(next, _ string) { value.Set(next) })
		ui.Dynamic(func() {
			title := i18n.T(c, "pairing_relay_address")
			relayField(c, "address", title, bare, func() {
				ui.TextInput(value).Key("input").Disabled(disabled).Label(title).Placeholder(i18n.T(c, "pairing_relay_address_hint")).Style(style.Width(style.Fill))
			})
		})
	})
}

func connectionDialogs(c *ui.Context, m *settings.Model) {
	network := settings.ObserveValue(m, func() *settings.NetworkEditor { return m.NetworkEditor })
	ui.Dynamic(func() {
		editor := network()
		if editor == nil {
			return
		}
		type networkState struct{ loading, pending, locked, unavailable, retry bool }
		state := settings.ObserveValue(m, func() networkState {
			return networkState{editor.Loading, editor.Pending, editor.Locked, editor.Unavailable, editor.Retry}
		})
		open := ui.NewSignal(true)
		title := i18n.T(c, "host_network_edit")
		draw := func() {
			state()
			kit.DialogHeader(c, title)
			if editor.Loading {
				kit.Shimmer(c, i18n.T(c, "host_runtime_loading"), 14, theme.Of(c).MutedForeground)
			} else {
				connectionRelayFields(c, m, &editor.Relay, &editor.Address, &editor.Relays, editor.Pending || editor.Locked || editor.Unavailable, false)
			}
			kit.DialogFooter(c, func() {
				kit.Secondary(c, i18n.T(c, "settings_cancel")).Key("cancel").Disabled(editor.Pending).OnClick(func() { m.NetworkEditor = nil; m.Refresh() })
				label := i18n.T(c, "settings_save")
				if editor.Retry {
					label = i18n.T(c, "settings_retry")
				}
				kit.PrimaryBusy(c, label, editor.Loading || editor.Unavailable, editor.Pending).Key("save").OnClick(func() {
					if m.ConnectionActions != nil && m.ConnectionActions.SaveNetwork != nil {
						m.ConnectionActions.SaveNetwork(editor)
						m.Refresh()
					}
				})
			})
		}
		kit.Dialog(c, open, func(panel ui.Element) {
			panel.Key("network-editor").Style(style.Width(func() float32 { return min(420, c.Size().Get().Width-48) })).Label(title)
			ui.Dynamic(draw)
		})
		// A save under way keeps its editor, as its Cancel says.
		ui.Watch(open.Get, func(shown, _ bool) {
			if shown || m.NetworkEditor != editor {
				return
			}
			if editor.Pending {
				open.Set(true)
				return
			}
			m.NetworkEditor = nil
			m.Refresh()
		})
	})
	prompt := settings.ObserveValue(m, func() *settings.HostTrust { return m.HostTrust })
	ui.Dynamic(func() {
		trust := prompt()
		if trust == nil {
			return
		}
		open := true
		title := i18n.T(c, "ssh_trust_title")
		if trust.Changed {
			title = i18n.T(c, "ssh_key_changed")
		}
		body := trust.Host + "\n" + trust.Algorithm + "\n" + trust.Fingerprint
		// Trusting closes the prompt and the connection goes on, still
		// pending; any other way out of the prompt ends it.
		settings.Confirm(c, "host-key", &open, title, body, i18n.T(c, "ssh_trust"), func(ok bool) {
			if m.HostTrust != trust {
				return
			}
			m.HostTrust = nil
			defer m.Refresh()
			if ok {
				trust.Confirm()
			} else {
				m.ConnectionPending = false
			}
		})
	})
}
