package settings

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/kit/crychic"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// keyButtonHeight is a key button's height, Kit's small control size: the
// cap with room for the hover fill around it.
const keyButtonHeight = 28

// shortcuts is the global commands, each a row whose button shows its key and
// records a new one when clicked, then the fixed commands' keys, which record
// nothing. Every key is one key cap written as
// menus write it, so a chord reads as one cap and a command's alternatives as
// caps side by side. While recording, the page takes every key: Escape
// cancels, another key is saved or refused, and the reset and clear buttons
// follow the button; when recording ends here, the focus returns to the
// button. Kit and CrychicUI have no shortcut recorder (CrychicUI's
// ShortcutButton fires a shortcut, it does not record one); this is MyGo's
// buttons over a focusable column taking raw keys.
func shortcuts(c *ui.Context, k *Keys) {
	if k.changed == nil {
		k.changed = ui.NewSignal(uint64(0))
	}
	page := ui.Column().Key("shortcuts").Focusable().FocusRing(false).OnKey(func(ev ui.KeyEvent) bool {
		if !k.Recording() {
			return false
		}
		id := k.Active
		switch {
		case ev.Key == ui.KeyEscape && ev.Mods == 0:
			k.Cancel()
			k.refocus = id
		case ev.Repeat, ev.Key == ui.KeyUnknown:
		default:
			k.Take(Chord{ev.Mods, ev.Key})
		}
		return true
	})
	page.OnFocusLeave(func() {
		if k.Recording() {
			page.Focus()
		}
	})
	// Both recorded keys and menu commands can queue feedback. Publish the
	// toast from the watcher, including a refusal pending at mount.
	ui.Watch(k.changed.Get, func(_, _ uint64) {
		if k.problem != "" {
			kit.Toast(c, kit.Failed, i18n.T(c, k.problem))
			k.problem = ""
		}
	})
	page.Children(func() {
		kit.Group(c, "commands", i18n.T(c, "settings_global_commands"), "", nil, func() {
			kit.Card(c, func() {
				ui.DynamicOn(func() string {
					k.changed.Get()
					var ids string
					for s := range k.commands {
						ids += s.ID + "\x00" + s.Label + "\x00"
					}
					return ids
				}, func(string) {
					for s := range k.commands {
						type keyState struct {
							active           bool
							chord, effective Chord
							reserved         bool
						}
						key := ui.NewMemo(func() keyState {
							k.changed.Get()
							return keyState{k.Active == s.ID, k.Chord(s), k.Effective(s), k.Reserved(s)}
						})
						ui.Dynamic(func() {
							state := key.Get()
							description := ""
							if !state.active && (state.reserved || panelShortcut(s.ID) && state.chord.Key != 0 && state.effective.Key == 0) {
								description = i18n.T(c, "shortcut_reserved")
							}
							kit.WideRow(c, s.ID, i18n.T(c, s.Label), description, func() { shortcutControl(c, k, s, page) })
						})
					}
				})
			})
		})
		kit.Group(c, "panes", i18n.T(c, "settings_pane_commands"), "", nil, func() {
			kit.Card(c, func() {
				for _, l := range Listed {
					kit.WideRow(c, l.Label, i18n.T(c, l.Label), "", func() { listedControl(c, l) })
				}
			})
		})
	})
	// The cap of a key just taken pressed once; it rests from the next build.
	k.landed = ""
}

// listedControl is a fixed command's keys: muted caps, no button, wrapping
// right-aligned inside the row's control width.
func listedControl(c *ui.Context, l ListedKeys) {
	ui.Row().Key("caps").Style(style.Grow(1), style.MinWidth(0), style.MinHeight(keyButtonHeight), style.Wrap(true), style.Justify(style.End), style.Align(style.Center), style.Gap(6), style.TextColor(theme.Of(c).MutedForeground)).Children(func() {
		for _, ch := range l.Chords {
			crychic.KeyCap(c, kit.KeyText(ch.Mods, ch.Key), false)
		}
	})
}

// shortcutControl is a shortcut's key button, then while recording reset and
// clear. The ghost button provides the hit target and keyboard focus. Assistive technology
// reads the command as the button's name and what the cap shows as its
// value, so the buttons of unset shortcuts stay apart.
func shortcutControl(c *ui.Context, k *Keys, s Shortcut, page ui.Element) {
	p := theme.Of(c)
	recording := k.Active == s.ID
	configured := k.Chord(s)
	ch := configured
	panel := panelShortcut(s.ID)
	if panel {
		ch = k.Effective(s)
	}
	label := i18n.T(c, "shortcut_disabled")
	switch {
	case recording:
		label = i18n.T(c, "shortcut_record")
	case ch.Key != 0:
		label = kit.KeyText(ch.Mods, ch.Key)
	}

	b := kit.GhostLook(c, ui.ButtonBase().Key("key").Label(i18n.T(c, s.Label)).Value(label), false).Style(style.MinHeight(keyButtonHeight), style.MinWidth(keyButtonHeight), style.PaddingX(2), style.Shrink(0))
	switch {
	case recording:
		b.Style(style.TextColor(p.Primary))
	case ch.Key == 0:
		b.Style(style.TextColor(p.MutedForeground))
	case k.Reserved(s):
		b.Style(style.TextColor(p.Warning))
	}
	b.Children(func() {
		if panel && ch.Key == 0 && !recording {
			ui.Text(label).Style(style.FontSize(kit.CaptionFont), style.Shrink(0))
			return
		}
		crychic.KeyCap(c, label, recording || k.landed == s.ID)
	})
	if !recording {
		kit.Tooltip(c, b, i18n.T(c, "shortcut_edit"))
	}
	b.OnClick(func() {
		k.Record(s.ID)
		page.Focus()
	})
	if k.refocus == s.ID && !k.Recording() {
		k.refocus = ""
		c.Post(func() {
			if b.Valid() && !k.Recording() {
				b.Focus()
			}
		})
	}
	if !recording {
		return
	}
	_, custom := k.set[s.ID]
	kit.Action(c, icons.RotateCw, i18n.T(c, "shortcut_reset"), !custom).Key("reset").OnClick(func() {
		k.Reset()
		k.refocus = s.ID
	})
	kit.Action(c, icons.Close, i18n.T(c, "shortcut_clear"), configured.Key == 0).Key("clear").OnClick(func() {
		k.Clear()
		k.refocus = s.ID
	})
}
