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
	enabled := ui.NewMemo(func() bool {
		a.Observe()
		a.Settings.Keys.Observe()
		// Recording may cancel a vanished resource's binding. Only read here.
		return active.Get() && a.Settings.Keys.Active == "" && !a.dialog()
	})
	show := ui.NewSignal(false)
	// Measure the physical hold independently of recording. Rebinding a key
	// hides hints temporarily but does not release the modifier.
	ui.Watch(func() bool { return active.Get() && c.Modifiers() == ui.Cmd }, func(held, _ bool) {
		if !held {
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
	positions := ui.NewMemo(func() railPositions {
		if !enabled.Get() {
			return railPositions{}
		}
		a.Observe()
		a.Settings.Keys.Observe()
		return a.railPositions(show.Get())
	})
	ui.Watch(positions.Get, func(next, _ railPositions) {
		// Releasing modifiers during a pointer press must not replace the
		// pressed control (or refresh the entire active panel).
		if a.railHints != next.hints || a.panelHint != next.panel {
			a.railHints, a.panelHint = next.hints, next.panel
			a.shortcutHints.Notify()
		}
		if a.Sidebar.NewChatHint != next.chat {
			a.Sidebar.NewChatHint = next.chat
			a.Sidebar.Refresh()
		}
	})
	// Keep registrations in a render scope so changing the keys removes the old shortcuts.
	ui.DynamicOn(func() [10]ui.Key { return positions.Get().keys }, func(keys [10]ui.Key) {
		for position, key := range keys {
			if key == 0 {
				continue
			}
			ui.Shortcut(ui.Cmd, key, func() {
				if !c.ShortcutRepeated() && !a.dialog() && !a.Settings.Keys.Recording() {
					a.openRailPosition(c, position)
					a.Notify()
				}
			})
		}
	})
}

type railPositions struct {
	keys        [10]ui.Key
	hints       [10]string
	chat, panel string
}

func (a *App) railPositions(show bool) railPositions {
	var out railPositions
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
						out.chat = kit.KeyName(b.Key)
					}
				case "panel.toggle":
					out.panel = kit.KeyName(b.Key)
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
		if count == len(out.hints) {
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
			out.hints[position] = kit.KeyName(key)
		}
		// Zoom owns Cmd+0 and routes it here only while the tenth hint is up.
		if digit != 0 {
			out.keys[position] = key
		}
	}
	return out
}
