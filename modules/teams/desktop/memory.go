package desktop

import (
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

type memoryEditor struct {
	open, pending, loaded, conflict, showSaved bool
	bot                                        viewmodel.Role
	note                                       protocol.BotMemory
	draft                                      string
}

type previewNote struct {
	note protocol.BotMemory
	undo []string
}

func (m *page) openMemory(bot viewmodel.Role) {
	e := &memoryEditor{open: true, bot: bot}
	m.memory = e
	m.loadMemory(e, false)
}

func (m *page) loadMemory(e *memoryEditor, keepDraft bool) {
	if m.Live && (m.TeamActions == nil || m.TeamActions.ReadBotMemory == nil) {
		return
	}
	e.pending = true
	done := func(note protocol.BotMemory, out kit.Outcome) {
		if m.memory != e || !e.open {
			return
		}
		e.pending = false
		if out != kit.Done {
			return
		}
		e.showSaved = keepDraft && e.note.Text != note.Text && e.draft != note.Text
		e.note, e.loaded, e.conflict = note, true, false
		if !keepDraft {
			e.draft = note.Text
		}
	}
	if m.Live {
		m.TeamActions.ReadBotMemory(e.bot.ID, done)
		return
	}
	done(m.notes[e.bot.ID].note, kit.Done)
}

func (m *page) changeMemory(e *memoryEditor, undo bool) {
	if e.pending || !e.loaded || e.conflict {
		return
	}
	submitted := e.draft
	e.pending = true
	done := func(note protocol.BotMemory, out kit.Outcome) {
		if m.memory != e || !e.open {
			return
		}
		e.pending = false
		if out == kit.Done {
			e.note, e.showSaved = note, false
			if e.draft == submitted {
				e.draft = note.Text
			}
		}
		if out == kit.Conflict || out == kit.Uncertain {
			e.conflict = true
		}
	}
	if m.Live {
		if m.TeamActions == nil || undo && m.TeamActions.UndoBotMemory == nil || !undo && m.TeamActions.SaveBotMemory == nil {
			done(e.note, kit.Failed)
			return
		}
		if undo {
			m.TeamActions.UndoBotMemory(e.note, done)
		} else {
			m.TeamActions.SaveBotMemory(e.note, e.draft, done)
		}
		return
	}
	if m.notes == nil {
		m.notes = make(map[string]previewNote)
	}
	prev := m.notes[e.bot.ID]
	if undo && len(prev.undo) > 0 {
		prev.note.Text = prev.undo[len(prev.undo)-1]
		prev.undo = slices.Delete(prev.undo, len(prev.undo)-1, len(prev.undo))
	} else if !undo {
		prev.undo = append(prev.undo, prev.note.Text)
		prev.note.Text = e.draft
	}
	prev.note.Revision++
	prev.note.CanUndo = len(prev.undo) > 0
	m.notes[e.bot.ID] = prev
	done(prev.note, kit.Done)
}

func (m *page) memoryDialog(c *ui.Context) {
	e := m.memory
	if e == nil || !e.open {
		return
	}
	t := func(k string) string { return i18n.T(c, k) }
	title := i18n.T(c, "bot_memory_title", "name", e.bot.Name)
	kit.Dialog(c.Key("bot-memory"), &e.open, func() {
		kit.DialogHeader(c, title)
		if e.showSaved {
			kit.Field(c, "saved", t("bot_memory_saved_note"), "", func() {
				ui.Scroll(c.Key("saved")).FillWidth().MaxHeight(100).Children(func() { ui.Text(c, e.note.Text).FillWidth().FontSize(14) })
			})
		}
		ui.TextArea(c.Key("note"), &e.draft).Label(t("bot_memory")).FillWidth().MinHeight(150).Disabled(!e.loaded || e.pending)
		kit.DialogFooter(c, func() {
			if e.conflict || !e.loaded {
				kit.Secondary(c.Key("reload"), t("bot_memory_reload")).Disabled(e.pending).OnClick(func() { m.loadMemory(e, e.loaded && e.draft != e.note.Text) })
			} else {
				kit.Secondary(c.Key("undo"), t("bot_memory_undo")).Disabled(e.pending || !e.note.CanUndo || e.draft != e.note.Text).OnClick(func() { m.changeMemory(e, true) })
			}
			ui.Spacer(c)
			kit.Secondary(c.Key("close"), t("close")).OnClick(func() { e.open = false })
			kit.PrimaryBusy(c.Key("save"), t("settings_save"), !e.loaded || e.conflict || e.note.Text == e.draft, e.pending).OnClick(func() { m.changeMemory(e, false) })
		})
	}).Width(settings.DialogWidth(c, 540)).Label(title)
}
