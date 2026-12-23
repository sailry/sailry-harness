package desktop

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// mcpEditor is a server's name, transport, command and arguments or URL, and
// its environment or headers.
type mcpEditor struct {
	open      bool
	original  string // the service edited, "" for a new one
	name      string
	transport int
	command   string
	args      []string
	url       string
	slots     []preview.EnvVar
	marks     []slotMark // beside slots: what is saved for each and how it shows
	revision  uint64
	// source is the transport the saved server has: a credential saved for
	// a command does not carry over to a URL, nor one for a URL to a command.
	source                   int
	sourceCommand, sourceURL string
	// declared is a plugin's own server: its name and transport are fixed.
	declared bool
	// loading is the saved configuration being read and unread that the
	// read failed, which leaves the editor locked with Reload. deferred is
	// an editor that opens only once its configuration is read.
	loading, unread, deferred bool
	// uncertain is a save whose outcome is not known: the draft is locked
	// and Save retries that same save. detail is the host's reason for the
	// last failure, shown while details is on.
	uncertain bool
	detail    string
	details   bool
	// request is the save under way: Save waits for it, and the editor that
	// replaced this one has another or none, so a late completion does not
	// close it.
	request *int
	// Preserve the other transport's draft without sending local secrets
	// as HTTP headers or passing HTTP credentials to a subprocess.
	otherSlots []preview.EnvVar
	otherMarks []slotMark
}

// slotMark is a slot's saved credential: the name it is saved under, "" for
// none, whether saving clears it, and whether its typed value shows.
type slotMark struct {
	saved string
	shown bool
}

// mark is the slot's mark, made on first use for a slot added since.
func (e *mcpEditor) mark(i int) *slotMark {
	for len(e.marks) < len(e.slots) {
		e.marks = append(e.marks, slotMark{})
	}
	return &e.marks[i]
}

// kept reports whether saving keeps the slot's saved credential: nothing
// typed over it, under the name and the kind of transport it was saved for.
func (e *mcpEditor) kept(i int) bool {
	return e.pinned(i) && e.sameTarget(e.transport, e.command, e.url)
}

func (e *mcpEditor) sameTarget(transport int, command, url string) bool {
	if transport != e.source {
		return false
	}
	if transport == 0 {
		return command == e.sourceCommand
	}
	return url == e.sourceURL
}

// pinned reports whether the slot still names its saved credential with no
// value typed over it.
func (e *mcpEditor) pinned(i int) bool {
	mark := e.mark(i)
	return mark.saved != "" && mark.saved == strings.TrimSpace(e.slots[i].Key) && e.slots[i].Value == ""
}

// locked reports whether the draft cannot change now: its configuration is
// not read, or a save is under way or uncertain.
func (e *mcpEditor) locked() bool {
	return e.loading || e.unread || e.request != nil || e.uncertain
}

// configureServer opens the editor of a server added by hand. The preview's
// row is the whole server; a live row is not, so its editor opens locked on
// what the row has while the Node reads the saved configuration and which
// slots hold a credential.
func (m *page) configureServer(s *preview.Service) {
	if len(s.Servers) == 0 {
		return
	}
	if !m.Live || m.ConnectorActions == nil || m.ConnectorActions.ConfigureMCP == nil {
		var saved []string
		for _, slot := range s.Servers[0].Env {
			saved = append(saved, slot.Key)
		}
		m.editServer(s, saved)
		return
	}
	m.editServer(s, nil)
	m.mcp.loading = true
	m.ConnectorActions.ConfigureMCP(s.ID)
}

// configurePackage asks for the configuration of a plugin's own servers: its
// settings form when it declares one, else the server's editor once read.
func (m *page) configurePackage(s *preview.Service) {
	m.mcp = mcpEditor{original: s.ID, loading: true, deferred: true}
	m.ConnectorActions.ConfigureMCP(s.ID)
}

// editServer opens the editor on the service's server. The slots named in
// saved hold a credential; no slot carries a value.
func (m *page) editServer(s *preview.Service, saved []string) {
	x := s.Servers[0]
	m.mcp = mcpEditor{open: true, original: s.ID, revision: s.Revision, name: s.Name, transport: x.Transport,
		source: x.Transport, sourceCommand: x.Command, sourceURL: x.URL, command: x.Command, args: slices.Clone(x.Args), url: x.URL}
	for _, slot := range x.Env {
		mark := slotMark{}
		if slices.Contains(saved, slot.Key) {
			mark.saved = slot.Key
		}
		m.mcp.slots = append(m.mcp.slots, preview.EnvVar{Key: slot.Key})
		m.mcp.marks = append(m.mcp.marks, mark)
	}
}

// OpenMCPConfiguration shows the saved configuration in the server's editor.
// Only the editor waiting for this service takes it: one closed while it
// waited, or opened on another service since, is left as it is.
func (m *page) OpenMCPConfiguration(configuration settings.MCPConfiguration) {
	e := &m.mcp
	if !e.loading || e.original != configuration.Service.ID || !e.open && !e.deferred {
		return
	}
	if len(configuration.Service.Servers) == 0 {
		e.loading = false
		return
	}
	m.editServer(&configuration.Service, configuration.Saved)
	m.mcp.declared = configuration.Declared
	m.update()
}

// FailMCPConfiguration leaves the editor waiting for the service unloaded,
// with the reason for its diagnostics: Reload reads again.
func (m *page) FailMCPConfiguration(id, detail string) {
	if m.mcp.loading && m.mcp.original == id {
		m.mcp.loading, m.mcp.unread, m.mcp.detail = false, true, detail
		m.update()
	}
}

// mcpDialog is name, transport, the command and its arguments or the URL,
// then the environment or headers, whose saved credentials stay unless typed
// over or removed; then the last failure's reason when asked for, and
// Reload, Details, Cancel and Save. A connector that authorizes the server is
// the row's, not the editor's. A saved server's editor
// is locked until its configuration is read, and while a save is uncertain.
func mcpDialog(c *ui.Context, m *page) {
	type editor struct {
		open    bool
		service string
	}
	active := ui.NewMemo(func() editor {
		m.observe()
		return editor{m.mcp.open, m.mcp.original}
	})
	ui.Dynamic(func() {
		if active.Get().open {
			serverEditor(c, m)
		}
	})
}

func serverEditor(c *ui.Context, m *page) {
	e := &m.mcp
	t := func(k string, a ...any) string { return i18n.T(c, k, a...) }
	title := t("mcp_add")
	if e.original != "" {
		title = t("mcp_edit")
	}
	live := m.Live && m.ConnectorActions != nil
	kit.CatalogEditor(c, draft(&e.open, m.update), title, "", func() {
		m.observe()
		ui.Icon(icons.Network).Style(style.FontSize(24), style.TextColor(theme.Tints[2][0]))
		if e.loading {
			kit.Busy(c)
		}
	}, func() {
		m.observe()
		locked := e.locked()
		transport := ui.NewSignal(e.transport)
		local := ui.NewSignal(e.transport == 0)
		command, address := draft(&e.command), draft(&e.url)
		sameTarget := ui.NewMemo(func() bool { return e.sameTarget(transport.Get(), command.Get(), address.Get()) })
		ui.Watch(transport.Get, func(next, _ int) {
			previous := e.transport
			e.transport = next
			if (next == 0) != (previous == 0) {
				e.slots, e.otherSlots = e.otherSlots, e.slots
				e.marks, e.otherMarks = e.otherMarks, e.marks
				local.Set(next == 0)
			}
		})
		ui.Column().Key("body").Style(style.Width(style.Fill), style.Gap(16)).Busy(e.loading).Children(func() {
			kit.Field(c, "name", t("settings_name"), "", func() {
				ui.TextInput(draft(&e.name)).Key("input").Label(t("settings_name")).Style(style.Width(style.Fill)).Disabled(locked || e.original != "")
			})
			kit.Field(c, "transport", t("mcp_transport"), "", func() {
				kit.Segmented(c, "tabs", transport, []string{t("plugins_stdio"), t("plugins_http"), t("plugins_sse")}, kit.SegmentedProps{Block: true, Natural: true}).Label(t("mcp_transport")).Disabled(locked || e.declared)
			})
			ui.Dynamic(func() {
				if local.Get() {
					kit.Field(c, "command", t("mcp_command"), "", func() {
						ui.TextInput(command).Key("input").Label(t("mcp_command")).Placeholder(t("mcp_command_hint")).Style(style.Width(style.Fill), style.Font("monospace")).Disabled(locked)
					})
					e.arguments(c)
				} else {
					kit.Field(c, "url", t("mcp_url"), "", func() {
						ui.TextInput(address).Key("input").Label(t("mcp_url")).Placeholder(t("mcp_url_hint")).Style(style.Width(style.Fill)).Disabled(locked)
					})
				}
				e.credentials(c, sameTarget.Get)
			})
		})
		if e.details && e.detail != "" {
			ui.Text(e.detail).Key("detail").Style(style.FontSize(kit.RowFont), style.TextColor(theme.Of(c).MutedForeground)).Selectable()
		}
	}, nil, func() {
		m.observe()
		reload := func() {
			defer m.update()
			if live && m.ConnectorActions.ConfigureMCP != nil && !e.loading {
				e.loading = true
				m.ConnectorActions.ConfigureMCP(e.original)
			}
		}
		save := func() {
			defer m.update()
			if e.request != nil || e.loading || e.unread {
				return
			}
			if problem := e.Check(); problem != "" {
				kit.Toast(c, kit.Failed, t(problem))
				return
			}
			if live && m.ConnectorActions.SaveMCP != nil {
				request := new(int)
				e.request = request
				draft := e.draft()
				draft.Failed = func(uncertain bool, detail string) {
					if e.request == request {
						e.uncertain, e.detail = uncertain, detail
					}
				}
				m.ConnectorActions.SaveMCP(draft, func(ok bool) {
					if e.request != request {
						return
					}
					defer m.update()
					e.request = nil
					if ok {
						e.open = false
					}
				})
				return
			}
			e.save(m)
			kit.Toast(c, kit.Done, t("mcp_configuration_saved"))
			e.open = false
		}
		kit.DialogFooter(c, func() {
			if e.unread {
				kit.Secondary(c, t("plugins_settings_reload")).Key("reload").Disabled(e.loading).OnClick(reload)
			}
			if e.detail != "" {
				kit.TextAction(c, t("plugins_settings_diagnostics"), false).Key("diagnostics").OnClick(func() { e.details = !e.details; m.update() })
			}
			kit.Secondary(c, t("settings_cancel")).Key("cancel").OnClick(func() { e.open = false; m.update() })
			// A save whose outcome is unknown is asked for again as it was.
			action := t("settings_save")
			if e.uncertain {
				action = t("plugins_retry")
			}
			pendingButton(c, "ok", action, e.loading || e.unread, e.request != nil).OnClick(save)
		})
	})
}

// Slice growth may move the editor's storage. Resolve the field again on
// each write so an already mounted input still edits the current draft.
func mcpValue[T comparable](field func() *T) *ui.Signal[T] {
	value := ui.NewSignal(*field())
	ui.Watch(value.Get, func(next, _ T) { *field() = next })
	return value
}

// Keep the add action in one place. Appending focuses just the new row.
// Rows shifted by removal get fresh edit histories at their new indices.
func (e *mcpEditor) rows(c *ui.Context, title, field, add, remove string, count int, appendItem func(), deleteItem func(int), fields func(int) ui.Element) {
	locked := e.locked()
	type row struct{ index, version int }
	keys := make([]row, count)
	for i := range keys {
		keys[i].index = i
	}
	items := ui.NewSignalFunc(keys, slices.Equal[[]row])
	focus := -1
	ui.Column().Key(title).Style(style.Gap(8), style.Width(style.Fill)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
			label := i18n.T(c, title)
			ui.Text(label).Style(style.FontSize(kit.RowFont), style.MinWidth(0), style.Shrink(1))
			if !strings.EqualFold(label, field) {
				kit.Tag(c, field)
			}
			kit.Action(c, icons.Plus, i18n.T(c, add), locked).Key("add").Style(style.Margin(0, 0, 0, style.AutoMargin)).OnClick(func() {
				appendItem()
				before := items.Peek()
				focus = len(before)
				items.Set(append(slices.Clone(before), row{index: focus}))
			})
		})
		ui.For(items.Get, func(r row) row { return r }, func(r row) {
			i := r.index
			ui.Dynamic(func() {
				ui.Row().Key(r).Style(style.Width(style.Fill), style.Align(style.Center), style.Gap(8)).Children(func() {
					input := fields(i)
					if focus == i {
						input.AutoFocus()
						focus = -1
					}
					kit.Action(c, icons.Close, i18n.T(c, remove), locked).Key("remove").OnClick(func() {
						deleteItem(i)
						before := items.Peek()
						next := slices.Clone(before[:len(before)-1])
						for j := i; j < len(next); j++ {
							next[j].version++
						}
						items.Set(next)
					})
				})
			})
		})
	})
}

func (e *mcpEditor) arguments(c *ui.Context) {
	e.rows(c, "mcp_arguments", "args", "mcp_add_argument", "mcp_remove_argument", len(e.args), func() {
		e.args = append(e.args, "")
	}, func(i int) {
		e.args = slices.Delete(e.args, i, i+1)
	}, func(i int) ui.Element {
		input := ui.TextInput(mcpValue(func() *string { return &e.args[i] }))
		input.Key("input").Label(i18n.T(c, "mcp_argument")).Style(style.Grow(1), style.MinWidth(0), style.Font("monospace")).Disabled(e.locked())
		return input.Element
	})
}

func (e *mcpEditor) credentials(c *ui.Context, sameTarget func() bool) {
	title, field, add, example := "mcp_environment", "env", "mcp_add_environment", "API_KEY"
	if e.transport != 0 {
		title, field, add, example = "mcp_headers", "headers", "mcp_add_header", "Authorization"
	}
	e.rows(c, title, field, add, "mcp_remove_slot", len(e.slots), func() {
		e.slots = append(e.slots, preview.EnvVar{})
	}, func(i int) {
		e.slots = slices.Delete(e.slots, i, i+1)
		e.marks = slices.Delete(e.marks, i, i+1)
	}, func(i int) ui.Element {
		locked := e.locked()
		key := mcpValue(func() *string { return &e.slots[i].Key })
		name := ui.TextInput(key)
		name.Key("name").Label(i18n.T(c, "mcp_slot_name")).Placeholder(example).Style(style.Width(style.Percent(34)), style.MinWidth(0)).Disabled(locked)
		saved := e.mark(i).saved

		ui.Box().Key("value").Style(style.Grow(1), style.MinWidth(0)).Children(func() {
			value := mcpValue(func() *string { return &e.slots[i].Value })
			shown := mcpValue(func() *bool { return &e.mark(i).shown })
			input := kit.SecretInput(c, value, shown, kit.SecretInputProps{Label: i18n.T(c, "mcp_slot_value"), Disabled: locked})
			input.Placeholder(func() string {
				if saved != "" && sameTarget() && strings.TrimSpace(key.Get()) == saved && value.Get() == "" {
					return i18n.T(c, "mcp_secret_saved")
				}
				return i18n.T(c, "form_secret_hint")
			})
		})
		return name.Element
	})
}

// draft is the server as it is saved: its slots under their trimmed names,
// and the ones whose saved credential stays.
func (e *mcpEditor) draft() settings.MCPDraft {
	name := strings.TrimSpace(e.name)
	draft := settings.MCPDraft{Service: e.original, Name: name, Revision: e.revision,
		Server: preview.Server{Name: name, Transport: e.transport, Command: e.command, Args: slices.Clone(e.args), URL: e.url}}
	for i, slot := range e.slots {
		key := strings.TrimSpace(slot.Key)
		draft.Server.Env = append(draft.Server.Env, preview.EnvVar{Key: key, Value: slot.Value})
		if e.kept(i) {
			draft.Keep = append(draft.Keep, key)
		}
	}
	return draft
}

// Check validates the server: the i18n key of the problem, or "". A saved
// server's name is not the draft's to change.
func (e *mcpEditor) Check() string {
	n := strings.TrimSpace(e.name)
	ok := n != ""
	for _, r := range n {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '.' || r == '-') {
			ok = false
		}
	}
	if !ok && e.original == "" {
		return "mcp_invalid"
	}
	if e.transport == 0 && strings.TrimSpace(e.command) == "" {
		return "mcp_invalid"
	}
	if e.transport != 0 && !strings.HasPrefix(e.url, "http://") && !strings.HasPrefix(e.url, "https://") {
		return "mcp_invalid"
	}
	for _, s := range e.slots {
		if strings.TrimSpace(s.Key) == "" {
			return "mcp_invalid"
		}
	}
	return ""
}

func (e *mcpEditor) save(m *page) {
	name := strings.TrimSpace(e.name)
	x := preview.Server{Name: "mcp-" + name, Transport: e.transport, Command: e.command, Args: e.args, URL: e.url, Allowed: true, State: preview.ServerStarting}
	for _, s := range e.slots {
		x.Env = append(x.Env, preview.EnvVar{Key: s.Key}) // values are never kept
	}
	desc := e.url
	if e.transport == 0 {
		desc = strings.TrimSpace(e.command + " " + strings.Join(e.args, " "))
	}
	if s := m.service(e.original); s != nil {
		s.Name, s.Description, s.Servers = name, desc, []preview.Server{x}
		return
	}
	m.Services = append(m.Services, preview.Service{ID: fmt.Sprintf("mcp-%s-%d", name, len(m.Services)), Name: name, Description: desc, Manual: true, Servers: []preview.Server{x}})
}
