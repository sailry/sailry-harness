package conversation

import (
	"strings"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// edit is the text of the message a conversation edits in its bubble. The
// backend owns whether a turn is edited (Turn.Editing); the view owns what is
// typed.
type edit struct {
	turn, text string
}

// editor is a sent message's bubble as its editor: the text in a field of 1
// to 12 lines, Cancel and Save under it. Enter or Save replaces the turn;
// Escape, Cancel or the focus leaving the editor restores the bubble. While
// the replacement is in flight the field and Save are disabled and nothing
// cancels.
func (s *State) editor(c *ui.Context, session string, t *Turn, actions Actions) {
	p := theme.Of(c)
	e := s.edits[session]
	if e == nil || e.turn != t.ID {
		if s.edits == nil {
			s.edits = map[string]*edit{}
		}
		e = &edit{turn: t.ID, text: t.Editing.Text}
		s.edits[session] = e
	}
	pending := func() bool { return t.Editing.Pending }
	if row := s.cache; row != nil && row.index != nil {
		m := row.mount
		pending = ui.NewMemo(func() bool {
			m.revision.Get()
			i := row.index()
			if i < 0 || i >= len(m.turns) || m.turns[i].ID != t.ID || m.turns[i].Editing == nil {
				return true
			}
			return m.turns[i].Editing.Pending
		}).Get
	}
	draft := ui.NewSignal(e.text)
	ui.Watch(draft.Get, func(v, _ string) { e.text = v })
	empty := func() bool { return strings.TrimSpace(draft.Get()) == "" && len(t.Images) == 0 && len(t.Files) == 0 }
	save := func() {
		if !ui.Untrack(pending) && !empty() {
			actions.SaveEdit(t.ID, draft.Peek())
		}
	}
	cancel := func() {
		if !ui.Untrack(pending) {
			delete(s.edits, session)
			actions.CancelEdit(t.ID)
		}
	}
	ui.Row().Style(st.Justify(st.End)).Children(func() {
		box := ui.Column().Key("message-editor").Style(st.Width(bubbleMax), st.MaxWidth(bubbleMax), st.Shrink(1), st.Padding(6, 8)).Style(st.Gap(6))
		bubble(c, box).Children(func() {
			area := ui.TextAreaBase(draft).Lines(1, 12).ReadOnly(pending)
			area.Key("message-input").Label(i18n.T(c, "message_edit")).Style(st.FontSize(textSize(c)), st.LineHeight(1.6), st.Padding(3, 6)).AutoFocus()
			area.OnTextKey(func(k ui.TextKey) bool {
				switch {
				case k.Key == ui.KeyEnter && k.Mods == 0 && !area.Composing():
					save()
					return true
				case k.Key == ui.KeyEscape && k.Mods == 0:
					cancel()
					return true
				}
				return false
			})
			box.OnFocusLeave(cancel)
			// Pressing an action keeps the field's focus, so only leaving the
			// editor cancels.
			ui.Row().Key("message-actions").Style(st.Width(st.Fill), st.Gap(8), st.Justify(st.End), st.Align(st.Center)).KeepFocus().Children(func() {
				ui.Show(pending, func() { kit.Loader(c, 14) })
				kit.Ghost(c, i18n.T(c, "settings_cancel"), false).Style(st.Height(28), st.PaddingX(12), st.Radius(14), st.BorderWidth(1), st.BorderColor(p.Border)).
					Disabled(pending).Children(func() { ui.Text(i18n.T(c, "settings_cancel")).Style(st.FontSize(kit.RowFont)) }).OnClick(cancel)
				kit.Primary(c, i18n.T(c, "queue_save"), false).Disabled(func() bool { return pending() || empty() }).Style(st.Height(28), st.Radius(14)).
					Children(func() { ui.Text(i18n.T(c, "queue_save")).Style(st.FontSize(kit.RowFont)) }).OnClick(save)
			})

		})
	})
}
