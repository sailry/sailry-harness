package shell

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/preview"
	"github.com/sailry/sailry-harness/internal/desktop/settings"
)

// selection is the selected text dialog of the system shortcut: the text
// another app had selected, to read aloud or quote into the conversation it
// was captured over.
type selection struct {
	open bool
	text string
	chat string // the conversation shown as it was captured, "" for none
}

// SystemShortcuts are the system-wide shortcuts on the keys they have now, by
// accelerator: their commands go to Do. cmd/sailry-desktop registers them
// with the system as the app starts.
func (a *App) SystemShortcuts() map[string]string {
	out := map[string]string{}
	for _, s := range settings.Registry {
		if !s.System {
			continue
		}
		if b, ok := a.binding(s); ok && b.Key != 0 {
			out[Accelerator(b.Mods, b.Key)] = s.ID
		}
	}
	return out
}

// captureSelection is the selection shortcut (dispatch "system.selection"):
// the preview reads no other app, so it shows the preview's sample text. The
// live controller reads the front app and answers through ShowSelection.
func (a *App) captureSelection() {
	if !a.Preview {
		if a.Hooks.CaptureSelection != nil {
			a.Hooks.CaptureSelection()
		}
		return
	}
	if a.dialog() {
		return
	}
	a.selected = selection{open: true, text: preview.Selection, chat: a.FocusedConversation()}
}

// ShowSelection presents text captured by the controller's native integration.
func (a *App) ShowSelection(text string) {
	if a.dialog() || text == "" {
		return
	}
	a.selected = selection{open: true, text: text, chat: a.FocusedConversation()}
	a.Notify()
}

// selectionDialog is the dialog: the title, the text up to 260 high,
// selectable, then Read aloud and Quote, which adds it to the captured
// conversation's draft and closes, disabled without one.
func (a *App) selectionDialog(c *ui.Context) {
	s := &a.selected
	open := ui.NewSignal(s.open)
	ui.Watch(func() bool { a.Observe(); return s.open }, func(on, _ bool) { open.Set(on) })
	ui.Watch(open.Get, func(on, _ bool) {
		if s.open != on {
			s.open = on
			a.Notify()
		}
	})
	size := c.Size()
	kit.Dialog(c, open, func(panel ui.Element) {
		title := i18n.T(c, "selection_title")
		panel.Key("selection").Label(title).Style(style.Width(func() float32 { return min(480, size.Get().Width-48) }))
		kit.DialogHeader(c, title)
		ui.ScrollView().Key("text").Style(style.MaxHeight(260)).Children(func() {
			ui.Text(func() string { a.Observe(); return s.text }).Style(style.FontSize(kit.RowFont)).Selectable()
		})
		kit.DialogFooter(c, func() {
			// Keep the pressed button mounted through unrelated window updates.
			reader := ui.NewMemo(func() string {
				a.Observe()
				if a.Demo() && (a.Preview || a.Hooks.ReadSelection == nil) {
					return ""
				}
				if a.Hooks.ReaderActive != nil && a.Hooks.ReaderActive("selection/"+s.chat) {
					return "reader_stop"
				}
				return "reader_read"
			})
			ui.Dynamic(func() {
				label := reader.Get()
				if label == "" {
					return
				}
				icon := icons.Volume
				if label == "reader_stop" {
					icon = icons.Square
				}
				kit.IconButton(c, icon, i18n.T(c, label), 32, false).Key("read").OnClick(a.action(func() {
					if !a.Preview && a.Hooks.ReadSelection != nil {
						a.Hooks.ReadSelection(s.chat, s.text)
					} else {
						a.notice(c)
					}
				}))
			})
			kit.Secondary(c, i18n.T(c, "message_quote")).Key("quote").Disabled(func() bool {
				a.Observe()
				return s.chat == "" || a.Data.Find(s.chat) == nil
			}).DimDisabled(false).Style(style.Disabled(style.Opacity(.5))).OnClick(func() {
				comp := a.Composer(s.chat)
				if comp.Draft != "" {
					comp.Draft += "\n\n"
				}
				comp.Draft += strings.TrimRight(conversation.Quote(s.text), "\n")
				comp.Refresh(composer.DraftPart)
				open.Set(false)
			})
		})
	})
}
