package settings

import (
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

var (
	powerMessages     = Messages{"power_settings_saved", "power_settings_failed", "power_settings_conflict", "power_settings_unknown"}
	telemetryMessages = Messages{"telemetry_saved", "telemetry_failed", "telemetry_conflict", "telemetry_unknown"}
)

// PowerMessages and TelemetryMessages are shared with the live action adapter.
var PowerMessages = powerMessages
var TelemetryMessages = telemetryMessages

// notifications are the notification switches, in Notify's order.
var notifications = []string{"settings_notify_system", "settings_notify_approval", "settings_notify_completed", "settings_notify_failed"}

// general is the language, the power and sidebar switches, the notifications
// and the diagnostics.
func general(c *ui.Context, m *Model) {
	type controls struct {
		language, toast int
		notify          [4]bool
		power           Stored[bool]
		status          string
	}
	values := ui.NewMemo(func() controls {
		m.observe()
		return controls{m.Language, m.Toast, m.Notify, m.Power, m.ExecutionSettingsStatus}
	})
	ui.Dynamic(func() {
		values.Get()
		generalControls(c, m)
	})
	type diagnostics struct {
		draft                                                          Telemetry
		pending, resetting, sending, resetUnavailable, sendUnavailable bool
	}
	actions := ui.NewMemo(func() diagnostics {
		m.observe()
		return diagnostics{m.Telemetry.Draft, m.Telemetry.Pending, m.Busy[BusyTelemetry], m.Busy[BusyDiagnostics],
			m.Live && m.ResetTelemetry == nil, m.Live && m.SendDiagnostics == nil}
	})
	ui.Dynamic(func() { actions.Get(); telemetry(c, m) })
}

func (m *Model) PreferenceChanged() {
	if m.PreferencesChanged != nil {
		m.PreferencesChanged()
	}
}

func generalControls(c *ui.Context, m *Model) {
	kit.Group(c, "general", "", "", nil, func() {
		kit.Card(c, func() {
			// The window takes the language in the frame that saves it, so
			// the choice has no toast.
			choose(c, "language", i18n.T(c, "settings_language"), "", &m.Language, labels(c, Languages), 192, m.PreferenceChanged)
			power := i18n.T(c, "power_prevent_sleep")
			if m.ExecutionSettingsStatus != "" {
				kit.Row(c, "power", power, i18n.T(c, m.ExecutionSettingsStatus), nil)
				return
			}
			Switch(c, "power", power, i18n.T(c, "power_prevent_sleep_description"), &m.Power.Draft, m.Power.Pending).OnChange(func() {
				if m.SavePower != nil {
					m.SavePower()
				} else {
					report(c, m.Power.Commit(), powerMessages)
				}
			})
		})
	})
	kit.Group(c, "notifications", i18n.T(c, "settings_notifications"), "", nil, func() {
		kit.Card(c, func() {
			for i, key := range notifications {
				kit.SwitchRow(c, key, i18n.T(c, key), i18n.T(c, key+"_description"), bind(&m.Notify[i], m.PreferenceChanged))
			}
			var seconds []string
			for _, s := range ToastSeconds {
				seconds = append(seconds, i18n.T(c, "settings_seconds", "count", s))
			}
			choose(c, "toast", i18n.T(c, "settings_toast_duration"), i18n.T(c, "settings_toast_description"), &m.Toast, seconds, 128, m.PreferenceChanged)
		})
	})
}

// telemetry is what diagnostics send, the identity reset and sending
// diagnostics, which the preview does not.
func telemetry(c *ui.Context, m *Model) {
	p := theme.Of(c)
	t := &m.Telemetry
	kit.Group(c, "telemetry", i18n.T(c, "telemetry_title"), "", nil, func() {
		kit.Card(c, func() {
			Switch(c, "errors", i18n.T(c, "telemetry_errors"), i18n.T(c, "telemetry_errors_description"), &t.Draft.Errors, t.Pending).OnChange(func() {
				if m.SaveTelemetry != nil {
					m.SaveTelemetry()
				} else {
					report(c, t.Commit(), telemetryMessages)
				}
			})
			Switch(c, "metrics", i18n.T(c, "telemetry_metrics"), i18n.T(c, "telemetry_metrics_description"), &t.Draft.Metrics, t.Pending).OnChange(func() {
				if m.SaveTelemetry != nil {
					m.SaveTelemetry()
				} else {
					report(c, t.Commit(), telemetryMessages)
				}
			})
			kit.Row(c, "identity", i18n.T(c, "telemetry_identity"), "", func() {
				kit.SecondaryBusy(c, i18n.T(c, "telemetry_reset_action"), m.Busy[BusyTelemetry]).Key("reset").Style(style.Height(28), style.PaddingX(10)).Disabled(m.Live && (m.ResetTelemetry == nil || t.Pending)).OnClick(func() {
					if m.ResetTelemetry != nil {
						m.ResetTelemetry()
					} else {
						notice(c)
					}
				})
			})
			kit.Row(c, "support", i18n.T(c, "telemetry_support"), "", func() {
				// The live source creates a fresh send closure on every lookup.
				// Retain the action bound to the displayed incident until it
				// expires or another incident replaces it.
				type incident struct {
					at   time.Time
					send func()
				}
				recent := ui.NewMemoFunc(func() incident {
					m.observe()
					if m.RecentDiagnostic != nil && t.Saved.Errors {
						if at, send := m.RecentDiagnostic(); send != nil {
							return incident{at, send}
						}
					}
					return incident{}
				}, func(a, b incident) bool { return a.at == b.at && (a.send == nil) == (b.send == nil) })
				ui.Dynamic(func() {
					if item := recent.Get(); item.send != nil {
						kit.Secondary(c, i18n.T(c, "telemetry_send_incident", "time", item.at.Format("15:04:05"))).Key("incident").Disabled(t.Pending).OnClick(item.send)
					}
				})
				kit.SecondaryBusy(c, i18n.T(c, "telemetry_send_action"), m.Busy[BusyDiagnostics]).Key("send").Style(style.Height(28), style.PaddingX(10)).Disabled(m.Live && (m.SendDiagnostics == nil || t.Pending)).OnClick(func() {
					if m.SendDiagnostics != nil {
						m.SendDiagnostics()
					} else {
						notice(c)
					}
				})
			})
		})
		ui.Text(i18n.T(c, "telemetry_excludes")).Style(style.FontSize(kit.CaptionFont), style.LineHeight(1.45), style.Padding(8, 4, 0, 4), style.TextColor(p.Description()))
	})
}

// small is Kit's small outline button.
func small(c *ui.Context, key any, label string) ui.Element {
	return kit.Secondary(c, label).Key(key).Style(style.Height(28), style.PaddingX(10))
}

// Switch uses the standard row composition while a revisioned save owns the
// draft, so another toggle cannot race that save.
func Switch(c *ui.Context, key any, title, description string, on *bool, pending bool) ui.Element {
	value := ui.NewSignal(*on)
	return kit.SwitchRow(c, key, title, description, value).Disabled(pending).OnChange(func() { *on = value.Peek() })
}

// labels translates i18n keys.
func labels(c *ui.Context, keys []string) []string {
	out := make([]string, len(keys))
	for i, k := range keys {
		out[i] = i18n.T(c, k)
	}
	return out
}

func choose(c *ui.Context, key any, title, description string, chosen *int, options []string, width float32, changed func()) {
	kit.Row(c, key, title, description, func() {
		Pick(c, key, title, chosen, options, false).OnChange(changed).Style(style.Width(width), style.MinWidth(0))
	})
}

// Pick builds an indexed select for a settings page. OnChange runs after the index is updated.
func Pick(c *ui.Context, key any, title string, chosen *int, options []string, disabled bool) ui.Element {
	cur := ""
	if *chosen >= 0 && *chosen < len(options) {
		cur = options[*chosen]
	}
	selected := ui.NewSignal(cur)
	b := kit.Select(c, "setting-"+title, title, selected, options, disabled).Key(key)
	ui.Watch(selected.Get, func(v, prev string) {
		if v == cur && *chosen >= 0 && *chosen < len(options) && options[*chosen] == v {
			return
		}
		for i, o := range options {
			if v == o && *chosen != i {
				*chosen = i
				b.SetChanged()
				return
			}
		}
	})
	return b
}
