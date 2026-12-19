//go:build mygo1

package view

import (
	"encoding/json"
	"reflect"
	"slices"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/plugins"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

// The renderer publishes new callbacks as it decodes a snapshot. Only the
// corresponding shell slot should remount, not the page that produced it.
type slotDraw func(*ui.Context) error

type templateSlots struct {
	label                *ui.Signal[string]
	bar                  *ui.Signal[*headerTabs]
	actions              *ui.Signal[*[]headerAction]
	left, right, heading *ui.Signal[*slotDraw]
}

func (m *Mount) bindSlots(c *ui.Context) {
	// A script may query the window theme on a later retained snapshot.
	m.widgets.Theme = func() json.RawMessage { return plugins.ThemeSnapshot(theme.Of(c)) }
	m.label = ui.NewSignal("").OwnedWrite()
	m.bar = ui.NewSignal[*headerTabs](nil).OwnedWrite()
	m.actions = ui.NewSignal(&[]headerAction{}).OwnedWrite()
	m.left = ui.NewSignal[*slotDraw](nil).OwnedWrite()
	m.right = ui.NewSignal[*slotDraw](nil).OwnedWrite()
	m.heading = ui.NewSignal[*slotDraw](nil).OwnedWrite()
	m.widgets.Release = func() {
		m.left.Set(nil)
		m.right.Set(nil)
		m.heading.Set(nil)
		m.label.Set("")
		m.bar.Set(nil)
		m.actions.Set(&[]headerAction{})
	}
	m.widgets.Header = func(raw json.RawMessage) error {
		var next header
		if err := json.Unmarshal(raw, &next); err != nil {
			return err
		}
		m.label.Set(next.Title)
		if !reflect.DeepEqual(m.bar.Peek(), next.Tabs) {
			m.bar.Set(next.Tabs)
		}
		if !slices.Equal(*m.actions.Peek(), next.Actions) {
			m.actions.Set(&next.Actions)
		}
		return nil
	}
	m.widgets.Navigation = func(draw func(*ui.Context) error) { setSlot(m.left, draw) }
	m.widgets.Details = func(draw func(*ui.Context) error) {
		changed := (m.right.Peek() == nil) != (draw == nil)
		if draw == nil {
			setSlot(m.right, nil)
			setSlot(m.heading, nil)
		} else {
			setSlot(m.right, func(c *ui.Context) error {
				err := draw(c)
				setSlot(m.heading, m.widgets.DetailsHeading())
				return err
			})
		}
		if changed {
			m.services.Wake()
		}
	}
}

func setSlot(slot *ui.Signal[*slotDraw], draw slotDraw) {
	if draw == nil {
		slot.Set(nil)
	} else {
		slot.Set(&draw)
	}
}

func (m *Mount) Render(c *ui.Context) {
	m.frame(c, func(c *ui.Context) error {
		if m.services.TerminalLaunch != nil {
			ui.Watch(func() *theme.Palette { return theme.Of(c) }, func(_, _ *theme.Palette) {
				if m.ctx.Err() == nil {
					m.measureLaunch(c)
				}
			})
		}
		_, err := m.view.Render(c)
		return err
	})
}

// An unbatched host Post can synchronously publish new slots while frame
// already holds the mount lock. Slot effects run on that same UI thread.
func (m *Mount) drawSlot(c *ui.Context, draw slotDraw) {
	if m.ctx.Err() != nil {
		return
	}
	if m.active != c {
		m.frame(c, draw)
		return
	}
	if m.err != nil {
		return
	}
	if err := draw(c); err != nil {
		m.failLocked(err)
	}
}

func (m *Mount) fillSlots(slots *shell.WorkspaceSlots) {
	wrap := func(slot *ui.Signal[*slotDraw]) func(*ui.Context) {
		if slot.Peek() == nil {
			return nil
		}
		return func(c *ui.Context) {
			ui.DynamicOn(slot.Get, func(draw *slotDraw) {
				if draw != nil {
					m.drawSlot(c, *draw)
				}
			})
		}
	}
	slots.Navigation, slots.Details, slots.DetailsHeader = wrap(m.left), wrap(m.right), wrap(m.heading)
	slots.Title, slots.Header = m.renderTitle, m.renderHeader
}

func (m *Mount) renderTitle(c *ui.Context) {
	ui.DynamicOn(m.bar.Get, func(tabs *headerTabs) {
		m.drawSlot(c, func(c *ui.Context) error {
			if tabs != nil && len(tabs.Items) != 0 && m.tabs.Render != nil {
				bar, err := m.renderTabs(c, tabs)
				if err == nil {
					bar.Key("title-tabs")
				}
				return err
			}
			ui.Text(m.label).Key("title").Style(style.FontSize(kit.RowFont), style.SingleLine(true), style.Shrink(1),
				style.TextColor(func() style.Color { return theme.Of(c).Foreground }))
			return nil
		})
	})
}

func (m *Mount) renderHeader(c *ui.Context) {
	ui.DynamicOn(m.actions.Get, func(actions *[]headerAction) {
		if len(*actions) == 0 {
			return
		}
		m.drawSlot(c, func(c *ui.Context) error {
			ui.Row().Key("header").Style(style.Shrink(0), style.Gap(12), style.Align(style.Center)).Children(func() {
				ui.Row().Key("actions").Style(style.Shrink(0), style.Gap(shell.ButtonGap), style.Align(style.Center)).Children(func() {
					for _, action := range *actions {
						icon, _ := icons.Plugin(action.Icon)
						kit.IconButton(c, icon, action.Label, shell.HeaderButton, false).Key(action.ID).Disabled(action.Disabled).
							OnClick(func() { m.widgets.EmitHeaderAction(action.ID) })
					}
				})
			})
			return nil
		})
	})
}
