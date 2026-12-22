package desktop

import (
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func Page() settings.NativePage {
	return settings.NativePage{
		Section: settings.Hooks,
		Group:   "settings_group_tools",
		Icon:    icons.Settings2,
		Order:   500,
		Render: func(c *ui.Context, s *settings.State) {
			m := pageFor(s.Model)
			type listState struct {
				target                               settings.HookTarget
				available, enabled, pending, consent bool
				status, removing, scope              string
			}
			state := settings.ObserveValue(s.Model, func() listState {
				target, available := m.target()
				v := listState{target, available, m.Hooks.Draft.Enabled, m.Hooks.Pending, m.consent.open, m.HooksStatus, m.hook.removing, ""}
				if v.consent {
					v.scope = hookScope(m.Model)
				}
				return v
			})
			type scriptRow struct {
				id, title, command string
				phase              preview.HookPhase
				enabled            bool
			}
			scripts := settings.ObserveRowsBy(s.Model, func() []preview.Hook { return m.Hooks.Draft.Scripts }, func(x preview.Hook) scriptRow {
				v := scriptRow{id: x.ID, title: x.Name, phase: x.Phase, enabled: x.Enabled}
				if x.Name == "" {
					v.command = x.Command
				}
				return v
			})
			ui.Dynamic(func() {
				state()
				scripts()
				m.render(c)
			})
			type editorKey struct {
				open, canSave bool
				node          string
			}
			editor := settings.ObserveValue(m.Model, func() editorKey {
				target, available := m.target()
				return editorKey{m.hook.open && m.hook.binding.target.Node == target.Node, !m.Live || available && m.HooksStatus == "" && m.SaveHooks != nil && !m.Hooks.Pending, target.Node}
			})
			ui.Dynamic(func() {
				if k := editor(); k.open {
					hookDialog(c, m, k.canSave)
				}
			})
		},
	}
}

type page struct {
	*settings.Model
	hook    hookEditor
	consent consent
}

func pageFor(m *settings.Model) *page {
	if p, ok := m.HookPageState.(*page); ok {
		return p
	}
	p := &page{Model: m}
	m.HookPageState = p
	return p
}

var hookMessages = settings.Messages{
	Done: "hooks_saved", Failed: "hooks_failed", Conflict: "hooks_conflict", Uncertain: "hooks_unknown",
}

// phases name the hook phases.
var phases = []string{"hooks_before_tool", "hooks_after_tool", "hooks_turn_end"}

// hookEditor is the hook dialog's draft: the script at index, or a new one at
// -1, and its timeout as typed.
type hookEditor struct {
	open    bool
	index   int
	script  preview.Hook
	timeout string
	binding hookBinding
	// removing is the ID of the script whose removal awaits confirmation.
	removing string
}

// consent is the enabling dialog: the settings that run once the user agrees.
type consent struct {
	open     bool
	settings settings.HookSettings
	binding  hookBinding
}

// hookBinding keeps the original revision and save action across frames.
type hookBinding struct {
	target   settings.HookTarget
	revision uint64
	save     func(settings.HookSettings) bool
}

func (binding hookBinding) submit(c *ui.Context, m *settings.Model, draft settings.HookSettings) bool {
	if !m.Live {
		m.Hooks.Draft = draft
		settings.Report(c, m.Hooks.Commit(), hookMessages)
		return true
	}
	var target settings.HookTarget
	var available bool
	if m.HooksContext != nil {
		target, available = m.HooksContext()
	}
	if !available || m.HooksStatus != "" || m.Hooks.Pending || binding.save == nil ||
		binding.target.Node != target.Node || binding.revision != m.Hooks.Revision || !binding.save(draft) {
		kit.Toast(c, kit.Conflict, i18n.T(c, "hooks_conflict"))
		return false
	}
	return true
}

// Check validates a hook's draft: the i18n key of the problem, or "".
func (e *hookEditor) Check() string {
	ms, err := strconv.Atoi(strings.TrimSpace(e.timeout))
	if strings.TrimSpace(e.script.Command) == "" || err != nil || ms <= 0 || ms > 60000 {
		return "hooks_invalid"
	}
	e.script.TimeoutMS = ms
	return ""
}

func (m *page) target() (settings.HookTarget, bool) {
	if m.Live && m.HooksContext != nil {
		return m.HooksContext()
	}
	return settings.HookTarget{}, !m.Live
}

// render shows hooks on or off, and the scripts, each with its switch, its editor
// and its removal. Turning scripts on asks for consent.
func (m *page) render(c *ui.Context) {
	h := &m.Hooks
	target, available := m.target()
	if m.Live {
		if (m.hook.open || m.hook.removing != "") && m.hook.binding.target.Node != target.Node {
			m.hook = hookEditor{}
		}
		if m.consent.open && m.consent.binding.target.Node != target.Node {
			m.consent = consent{}
		}
		if !available || m.HooksStatus != "" {
			status := m.HooksStatus
			if status == "" {
				status = "unavailable"
			}
			settings.TargetStatus(c, status)
			m.consent, m.hook.removing = consent{}, ""
			return
		}
	}
	// Capture the owner when the user acts. An open editor or prompt
	// keeps that exact revision, while an idle button follows replacements.
	binding := func() hookBinding { return hookBinding{target: target, revision: h.Revision, save: m.SaveHooks} }
	enable := func(s settings.HookSettings) {
		if s.Enabled && slices.ContainsFunc(s.Scripts, func(x preview.Hook) bool { return x.Enabled }) {
			m.consent = consent{open: true, settings: s, binding: binding()}
			return
		}
		binding().submit(c, m.Model, s)
	}
	kit.Group(c, "settings", i18n.T(c, "hooks_settings"), "", nil, func() {
		kit.Card(c, func() {
			on := h.Draft.Enabled
			kit.Row(c, "enabled", i18n.T(c, "hooks_enabled"), "", func() {
				value := ui.NewSignal(on)
				ui.Switch(value, "").Key("switch").Label(i18n.T(c, "hooks_enabled")).Disabled(h.Pending || len(h.Draft.Scripts) == 0).OnChange(func() {
					on := value.Peek()
					defer m.Refresh()

					s := clone(h.Draft)
					s.Enabled = on
					enable(s)
					value.Set(h.Draft.Enabled)
				})
			})
		})
	})
	kit.Group(c, "scripts", i18n.T(c, "hooks_scripts"), "", func() {
		if m.Live && h.Pending {
			kit.BusyAction(c, i18n.T(c, "hooks_add")).Key("add") // the hooks are being read or saved
			return
		}
		kit.Action(c, icons.Plus, i18n.T(c, "hooks_add"), h.Pending).Key("add").OnClick(func() {
			m.hook = hookEditor{open: true, index: -1, script: preview.Hook{Phase: preview.BeforeTool}, timeout: "30000", binding: binding()}
			m.Refresh()
		})
	}, func() {
		if len(h.Draft.Scripts) == 0 {
			kit.Result(c, kit.ResultProps{Icon: icons.Settings2, Title: i18n.T(c, "hooks_empty"), Card: true})
			return
		}
		kit.Card(c, func() {
			for i, x := range h.Draft.Scripts {
				title, detail := x.Name, i18n.T(c, phases[x.Phase])
				if title == "" {
					title, detail = detail, x.Command
				}
				kit.Entry(c, x.ID, func() { kit.Record(c, title, detail) }, func() {
					on := x.Enabled
					value := ui.NewSignal(on)
					ui.Switch(value, "").Key("switch").Label(i18n.T(c, "hooks_enabled") + " " + title).Disabled(h.Pending).OnChange(func() {
						on := value.Peek()
						defer m.Refresh()

						s := clone(h.Draft)
						if i >= len(s.Scripts) || s.Scripts[i].ID != x.ID {
							kit.Toast(c, kit.Conflict, i18n.T(c, "hooks_conflict"))
							return
						}
						defer func() {
							if i < len(h.Draft.Scripts) && h.Draft.Scripts[i].ID == x.ID {
								value.Set(h.Draft.Scripts[i].Enabled)
							}
						}()
						s.Scripts[i].Enabled = on
						if on {
							enable(s)
						} else {
							binding().submit(c, m.Model, s)
						}
					})
				}, func() {
					kit.Action(c, icons.Settings2, i18n.T(c, "hooks_configure"), h.Pending).Key("edit").OnClick(func() {
						if i >= len(h.Draft.Scripts) || h.Draft.Scripts[i].ID != x.ID {
							return
						}
						current := h.Draft.Scripts[i]
						m.hook = hookEditor{open: true, index: i, script: current, timeout: strconv.Itoa(current.TimeoutMS), binding: binding()}
						m.Refresh()
					})
					kit.Action(c, icons.CircleX, i18n.T(c, "hooks_remove"), h.Pending).Key("remove").OnClick(func() {
						m.hook.removing, m.hook.binding = x.ID, binding()
						m.Refresh()
					})
				})
			}
		})
	})
	if i := slices.IndexFunc(h.Draft.Scripts, func(x preview.Hook) bool { return x.ID == m.hook.removing }); m.hook.removing != "" && i >= 0 {
		x := h.Draft.Scripts[i]
		name := x.Name
		if name == "" {
			name = x.Command
		}
		open := true
		settings.Confirm(c, "remove-hook", &open, i18n.T(c, "hooks_remove"), name, i18n.T(c, "hooks_remove"), func(ok bool) {
			m.hook.removing = ""
			defer m.Refresh()
			if !ok {
				return
			}
			s := clone(h.Draft)
			if i >= len(s.Scripts) || s.Scripts[i].ID != x.ID {
				kit.Toast(c, kit.Conflict, i18n.T(c, "hooks_conflict"))
				return
			}
			s.Scripts = slices.Delete(s.Scripts, i, i+1)
			if len(s.Scripts) == 0 {
				s.Enabled = false
			}
			m.hook.binding.submit(c, m.Model, s)
		})
	} else {
		m.hook.removing = ""
	}

	consentDialog(c, m)
}

func clone(s settings.HookSettings) settings.HookSettings {
	s.Scripts = slices.Clone(s.Scripts)
	return s
}

func hookScope(m *settings.Model) string {
	if m.Live && m.HooksSandboxed != nil && !m.HooksSandboxed() {
		return "hooks_scope_windows"
	}
	return "hooks_scope_workspace"
}

// hookDialog is the hook's name, phase, command and timeout. The reference
// saves as it is edited and Close ends the edit; here Close saves the draft
// once it is valid, a problem toasting and keeping the dialog open.
func hookDialog(c *ui.Context, m *page, canSave bool) {
	e := &m.hook
	if !e.open {
		return
	}
	title := i18n.T(c, "hooks_configure")
	open := ui.NewSignal(true)
	ui.Watch(open.Get, func(v, _ bool) {
		if !v {
			e.open = false
			m.Refresh()
		}
	})
	kit.Dialog(c, open, func(panel ui.Element) {
		panel.Key("hook").Style(style.Width(func() float32 { return settings.DialogWidth(c, 600) })).Label(title)
		ui.Dynamic(func() {
			kit.DialogHeader(c, title)
			kit.DialogBody(c).Key("body").Style(style.Grow(1), style.Shrink(1), style.Gap(16)).Children(func() {
				label := i18n.T(c, "hooks_name")
				kit.Field(c, "name", label, "", func() {
					ui.TextInput(draftSignal(&e.script.Name)).Key("input").Label(label).Placeholder(i18n.T(c, "form_name_hint")).Style(style.Width(style.Fill))
				})
				label = i18n.T(c, "hooks_phase")
				kit.Field(c, "phase", label, "", func() {
					phase := int(e.script.Phase)
					settings.Pick(c, "select", label, &phase, settings.Labels(c, phases), e.script.ID == "before_tool" || e.script.ID == "after_tool" || e.script.ID == "turn_end").Style(style.Width(style.Fill), style.Height(style.Fill)).OnChange(func() { e.script.Phase = preview.HookPhase(phase) })
				})
				label = i18n.T(c, "hooks_command")
				kit.Field(c, "command", label, "", func() {
					ui.TextInput(draftSignal(&e.script.Command)).Key("input").Label(label).Style(style.Width(style.Fill), style.Font("monospace"))
				})
				label = i18n.T(c, "hooks_timeout")
				kit.Field(c, "timeout", label, "", func() {
					ui.TextInput(draftSignal(&e.timeout)).Key("input").Label(label).Style(style.Width(style.Fill))
				})
			})
			kit.DialogFooter(c, func() {
				if !canSave {
					kit.Secondary(c, i18n.T(c, "settings_cancel")).Key("cancel").OnClick(func() { open.Set(false) })
					return
				}
				kit.Secondary(c, i18n.T(c, "close")).Key("close").OnClick(func() {
					if problem := e.Check(); problem != "" {
						kit.Toast(c, kit.Failed, i18n.T(c, problem))
						return
					}
					s := clone(m.Hooks.Draft)
					if e.index < 0 {
						e.script.ID = protocol.NewRequestID().String()
						s.Scripts = append(s.Scripts, e.script)
					} else if index := slices.IndexFunc(s.Scripts, func(x preview.Hook) bool { return x.ID == e.script.ID }); index >= 0 {
						s.Scripts[index] = e.script
					} else {
						kit.Toast(c, kit.Conflict, i18n.T(c, "hooks_conflict"))
						return
					}
					if e.binding.submit(c, m.Model, s) {
						open.Set(false)
					}
				})
			})
		})
	})
}

// consentDialog asks before scripts run: what they may do, where, and each
// enabled script's phase, command and timeout.
func consentDialog(c *ui.Context, m *page) {
	k := &m.consent
	if !k.open {
		return
	}
	title := i18n.T(c, "hooks_enable")
	host := k.binding.target.Host
	if host == "" {
		host = "composer_host_local"
	}
	message := []string{i18n.T(c, "hooks_consent", "host", i18n.T(c, host)), i18n.T(c, hookScope(m.Model))}
	for _, x := range k.settings.Scripts {
		if x.Enabled {
			message = append(message, i18n.T(c, phases[x.Phase])+"\n"+x.Command+"\n"+i18n.T(c, "hooks_timeout")+": "+strconv.Itoa(x.TimeoutMS))
		}
	}
	kit.AlertDialog(c, ui.NewSignal(true), title, strings.Join(message, "\n\n"), func(answer int) {
		k.open = false
		if answer == 1 {
			k.binding.submit(c, m.Model, k.settings)
		}
		m.Refresh()
	}, i18n.T(c, "settings_cancel"), title)
}

func draftSignal(field *string) *ui.Signal[string] {
	value := ui.NewSignal(*field)
	ui.Watch(value.Get, func(v, _ string) { *field = v })
	return value
}
