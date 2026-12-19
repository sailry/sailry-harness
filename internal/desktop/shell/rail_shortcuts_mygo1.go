//go:build mygo1

package shell

import (
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
)

// The saved order includes unavailable and unpinned pages. Only rendered
// features take positions, with More immediately after the last one.
func (a *App) pinnedFeatures(yield func(Feature) bool) {
	for _, id := range a.features {
		if f, ok := a.lookupFeature(id); ok && !a.unpinned[id] && !yield(f) {
			return
		}
	}
}

func (a *App) openRailPosition(c *ui.Context, position int) {
	for f := range a.pinnedFeatures {
		if position == 0 {
			a.more = false
			a.openFeature(c, f.ID)
			return
		}
		position--
	}
	if position == 0 {
		a.more = !a.more
	}
}

func (a *App) railHint(position int) string {
	if a.shortcutHints != nil {
		a.shortcutHints.Get()
	}
	if position >= len(a.railHints) {
		return ""
	}
	return a.railHints[position]
}

const railHintDelay = 500 * time.Millisecond

func (a *App) railShortcuts(c *ui.Context) {
	a.shortcutHints = ui.NewSignal(uint64(0))
	active := c.WindowActive()
	held := ui.NewMemo(func() bool {
		a.Observe()
		return active.Get() && !a.Settings.Keys.Recording() && !a.dialog() && c.Modifiers() == ui.Cmd
	})
	show := ui.NewSignal(false)
	ui.Effect(func() {
		if !held.Get() {
			a.railHeldSince = time.Time{}
			show.Set(false)
			return
		}
		if a.railHeldSince.IsZero() {
			a.railHeldSince = c.Now()
		}
		if left := railHintDelay - c.Now().Sub(a.railHeldSince); left > 0 {
			ui.OnCleanup(c.After(left, func() { show.Set(true) }))
		} else {
			show.Set(true)
		}
	})
	ui.Dynamic(func() {
		a.Observe()
		a.bindRailPositions(c, active.Get(), show.Get())
	})
}

func (a *App) bindRailPositions(c *ui.Context, active, show bool) {
	old, chat, panel := a.railHints, a.Sidebar.NewChatHint, a.panelHint
	defer func() {
		// Releasing modifiers during a pointer press must not replace the
		// pressed control (or refresh the entire active panel).
		if old != a.railHints || panel != a.panelHint {
			a.shortcutHints.Notify()
		}
		if chat != a.Sidebar.NewChatHint {
			a.Sidebar.Refresh()
		}
	}()
	a.railHints = [10]string{}
	a.Sidebar.NewChatHint = ""
	a.panelHint = ""
	if !active || a.Settings.Keys.Recording() || a.dialog() {
		return
	}
	// Keep explicit bindings ahead of positional shortcuts, including panel
	// resources. A claimed digit stays empty rather than shifting the others.
	var reserved [10]bool
	for _, s := range Shortcuts {
		if b, ok := a.binding(s); ok && b.Mods == ui.Cmd {
			if b.Key >= ui.Key0 && b.Key <= ui.Key9 {
				reserved[b.Key-ui.Key0] = true
			}
			if show {
				switch b.ID {
				case "conversation.new":
					if a.projectsEnabled {
						a.Sidebar.NewChatHint = kit.KeyName(b.Key)
					}
				case "panel.toggle":
					a.panelHint = kit.KeyName(b.Key)
				}
			}
		}
	}
	for s := range a.panelShortcuts {
		ch := a.Settings.Keys.Chord(s)
		if ch.Mods == ui.Cmd && ch.Key >= ui.Key0 && ch.Key <= ui.Key9 {
			if _, ok := a.binding(s); ok {
				reserved[ch.Key-ui.Key0] = true
			}
		}
	}
	count := 1 // More
	for range a.pinnedFeatures {
		count++
		if count == len(a.railHints) {
			break
		}
	}
	for position := 0; position < count; position++ {
		digit := (position + 1) % 10
		if reserved[digit] {
			continue
		}
		key := ui.Key0 + ui.Key(digit)
		if show {
			a.railHints[position] = kit.KeyName(key)
		}
		// Zoom owns Cmd+0 and routes it here only while the tenth hint is up.
		if digit != 0 {
			ui.Shortcut(ui.Cmd, key, func() {
				if !c.ShortcutRepeated() && !a.dialog() && !a.Settings.Keys.Recording() {
					a.openRailPosition(c, position)
					a.Notify()
				}
			})
		}
	}
}
