package settings

import (
	"fmt"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

var sandboxMessages = Messages{"sandbox_settings_saved", "sandbox_settings_failed", "sandbox_settings_conflict", "sandbox_settings_unknown"}

var PersonalInstructionsMessages = Messages{Failed: "settings_custom_prompt_failed", Conflict: "settings_custom_prompt_conflict", Uncertain: "settings_custom_prompt_unknown"}

// PersonalInstructions holds the editor draft for one settings host.
type PersonalInstructions struct {
	Saved, Draft                      string
	Known, Pending, Failed, Uncertain bool
	// focus is the editor's focus binding; edited is an edit not yet
	// handed to the save, which leaving the editor does (SettleEdits).
	focus, edited bool
}

func conversation(c *ui.Context, m *Model) {
	kit.Group(c, "execution", i18n.T(c, "settings_execution"), "", nil, func() {
		// These settings belong to the user even on a host where only
		// administrators can manage the execution environment.
		kit.Card(c, func() { conversationLimits(c, m) })
		status := ObserveValue(m, func() string { return m.ExecutionSettingsStatus })
		ui.Dynamic(func() {
			if status() != "" {
				settingsTargetStatus(c, status())
				return
			}
			kit.Card(c, func() {
				type switchState struct {
					node            string
					draft, disabled bool
				}
				sandbox := ObserveValue(m, func() switchState {
					return switchState{m.ManagedNode, m.Sandbox.Draft, m.Live && m.SaveSandbox == nil || m.Sandbox.Pending}
				})
				ui.Dynamic(func() {
					Switch(c, "sandbox", i18n.T(c, "settings_command_sandbox"), i18n.T(c, "settings_command_sandbox_description"), &m.Sandbox.Draft, sandbox().disabled).OnChange(func() {
						if m.Live {
							if m.SaveSandbox != nil {
								m.SaveSandbox()
							}
						} else {
							report(c, m.Sandbox.Commit(), sandboxMessages)
						}
					})
				})
				// Native contributions own opaque state with no revision.
				// Keep their refresh local to the contributed rows.
				ui.Show(ObserveValue(m, func() bool { return len(m.ExecutionSettings) > 0 }), func() {
					ui.Dynamic(func() {
						m.observe()
						for _, row := range m.ExecutionSettings {
							row.Render(c)
						}
					})
				})
			})
		})
	})
	type editorKey struct {
		host   string
		editor *PersonalInstructions
		status string
	}
	owner := ObserveValue(m, func() editorKey {
		return editorKey{m.ManagedNode, m.PersonalInstructions, m.ExecutionSettingsStatus}
	})
	ui.Dynamic(func() { owner(); personalInstructions(c, m) })
	kit.Group(c, "messages", i18n.T(c, "settings_messages"), "", nil, func() {
		kit.Card(c, func() {
			kit.SegmentedRow(c, "display", i18n.T(c, "settings_message_display"), i18n.T(c, "settings_message_display_description"),
				bind(&m.MessageDisplay, m.PreferenceChanged), i18n.T(c, "message_display_detailed"), i18n.T(c, "message_display_compact"))
			kit.SegmentedRow(c, "send-mode", i18n.T(c, "settings_message_send_mode"), i18n.T(c, "settings_message_send_mode_description"),
				bind(&m.MessageSendMode, m.PreferenceChanged), i18n.T(c, "message_send_mode_tab"), i18n.T(c, "message_send_mode_enter"))
		})
	})
}

func conversationLimits(c *ui.Context, m *Model) {
	slider := func(label string, field *Stored[float64], low, high, step float64, format string, readOnly func() bool, save *func()) {
		type sliderState struct {
			node                        string
			unavailable, disabled, busy bool
		}
		state := ObserveValue(m, func() sliderState {
			return sliderState{m.ManagedNode, m.Live && field.Saved == 0, readOnly() || field.Pending || m.Live && *save == nil, m.Live && field.Pending}
		})
		ui.Dynamic(func() {
			control := state()
			if control.unavailable {
				ui.Text(i18n.T(c, "unavailable")).Style(style.FontSize(kit.RowFont), style.TextColor(theme.Of(c).MutedForeground))
				return
			}
			ui.Row().Style(style.Width(240), style.Gap(12)).Children(func() {
				shown := func() float64 { return min(high, max(low, field.Draft)) }
				value := ui.NewSignal(shown())
				ui.Watch(ObserveValue(m, shown), func(next, _ float64) { value.Set(next) })
				ui.StepSlider(value, low, high, step).Key("slider").Label(label).Style(style.Grow(1)).Disabled(control.disabled).OnChange(func() {
					field.Draft = value.Peek()
					if m.Live {
						if *save != nil {
							(*save)()
						}
					} else {
						field.Commit()
					}
				})
				if control.busy {
					kit.Busy(c)
				}
				ui.Text(func() string { return fmt.Sprintf(format, value.Get()) }).Style(style.FontSize(kit.RowFont), style.Width(40), style.TextAlign(style.End))
			})
		})
	}
	compaction := i18n.T(c, "settings_compaction_threshold")
	kit.Row(c, "compaction", compaction, "", func() {
		slider(compaction, &m.Compaction, 50, 95, 5, "%.0f%%", func() bool { return false }, &m.SaveCompaction)
	})
	concurrency := i18n.T(c, "teams_concurrency")
	kit.Row(c, "concurrency", concurrency, i18n.T(c, "teams_concurrency_description"), func() {
		slider(concurrency, &m.Concurrency, 1, 16, 1, "%.0f", func() bool { return m.ConcurrencyReadOnly }, &m.SaveConcurrency)
	})
}

func personalInstructions(c *ui.Context, m *Model) {
	if m.ExecutionSettingsStatus != "" {
		return
	}
	e := m.PersonalInstructions
	label := i18n.T(c, "settings_custom_prompt")
	kit.Group(c, "personal-instructions", label, i18n.T(c, "settings_custom_prompt_description"), func() {
		action := ObserveValue(m, func() string {
			if e == nil || e.Pending {
				return ""
			}
			if !e.Known && m.ReadPersonalInstructions != nil {
				return "reload"
			}
			if m.RetryPersonalInstructions != nil {
				if e.Uncertain {
					return "files_check_result"
				}
				if e.Failed && e.Draft != e.Saved {
					return "settings_retry"
				}
			}
			return ""
		})
		ui.Dynamic(func() {
			if key := action(); key == "reload" {
				kit.Secondary(c, i18n.T(c, "settings_retry")).Key("reload").OnClick(func() {
					if fn := m.ReadPersonalInstructions; fn != nil {
						fn()
					}
				})
			} else if key != "" {
				kit.Secondary(c, i18n.T(c, key)).Key("retry").OnClick(func() {
					if fn := m.RetryPersonalInstructions; fn != nil {
						fn()
					}
				})
			}
		})
	}, func() {
		if e == nil {
			return
		}
		// A Kit surface like the settings cards: their frost, border and
		// corners, with the input's focus and hover borders.
		draft := ui.NewSignal(e.Draft)
		ui.Watch(func() string { m.observe(); return e.Draft }, func(v, _ string) {
			if !e.focus {
				draft.Set(v)
			}
		})
		area := ui.TextArea(draft).Key(m.ManagedNode).Label(label).Placeholder(i18n.T(c, "settings_custom_prompt_placeholder")).
			Disabled(func() bool {
				m.observe()
				return !e.Known || e.Uncertain || m.Live && m.EditPersonalInstructions == nil
			}).Style(style.Width(style.Fill), style.Height(120), style.FontSize(14), style.Padding(12, 16), style.BorderWidth(1), style.Background(style.Color{}), style.Dynamic(func() style.Attr {
			p := theme.Of(c)
			return style.Of(style.Radius(p.RadiusLg), style.BorderColor(p.Border), style.TextColor(p.SurfaceForeground))
		})).OnFocus(func(focused bool) {
			e.focus = focused
			if !focused {
				SettleEdits(c, m)
			}
		})
		ui.OnCleanup(func() { e.focus = false; SettleEdits(c, m) })
		kit.FrostFunc(c, area, func(p *theme.Palette) style.Color { return p.Surface }, kit.CardTint).OnChange(func() {
			e.Draft = draft.Peek()
			if m.Live {
				e.edited = true
			} else {
				e.Saved = e.Draft
			}
		})
	})
}

// Detach releases the editor from the page: it drops a waiting focus request
// and reports whether an edit still waits for its save.
func (e *PersonalInstructions) Detach() bool {
	edited := e.edited
	e.edited, e.focus = false, false
	return edited
}

// SettleEdits hands the custom prompt's edit to its save once the editor
// loses focus: another control, another window, or another page that no
// longer builds it. The shell calls it every frame, whichever page shows.
func SettleEdits(c *ui.Context, m *Model) {
	e := m.PersonalInstructions
	if e == nil || !e.edited || e.focus {
		return
	}
	e.edited = false
	if m.EditPersonalInstructions != nil {
		m.EditPersonalInstructions()
	}
}
