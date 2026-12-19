//go:build !mygo1

package view

import (
	"encoding/json"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/plugins"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
)

type templateSlots struct {
	title       header
	left, right func(*ui.Context) error
}

func (m *Mount) bindSlots(_ *ui.Context) {
	m.widgets.Theme = func() json.RawMessage {
		if m.active != nil {
			return plugins.ThemeSnapshot(theme.Of(m.active))
		}
		return json.RawMessage("null")
	}
	m.widgets.Header = func(raw json.RawMessage) error { return json.Unmarshal(raw, &m.title) }
	m.widgets.Navigation = func(draw func(*ui.Context) error) { m.left = draw }
	m.widgets.Details = func(draw func(*ui.Context) error) {
		changed := (m.right == nil) != (draw == nil)
		m.right = draw
		if changed {
			m.services.Wake()
		}
	}
}

func (m *Mount) Render(c *ui.Context) {
	m.frame(c, func(c *ui.Context) error {
		c = c.Key(m)
		m.measureLaunch(c)
		_, err := m.view.Render(c)
		return err
	})
}

func (m *Mount) fillSlots(slots *shell.WorkspaceSlots) {
	wrap := func(draw func(*ui.Context) error) func(*ui.Context) {
		if draw == nil {
			return nil
		}
		return func(c *ui.Context) { m.frame(c, func(c *ui.Context) error { return draw(c.Key(m)) }) }
	}
	slots.Navigation, slots.Details, slots.DetailsHeader = wrap(m.left), wrap(m.right), wrap(m.widgets.DetailsHeading())
	slots.Title, slots.Header = wrap(m.renderTitle), wrap(m.renderHeader)
}

func (m *Mount) renderTitle(c *ui.Context) error {
	if tabs := m.title.Tabs; tabs != nil && len(tabs.Items) != 0 && m.tabs.Render != nil {
		_, err := m.renderTabs(c.Key("title-tabs"), tabs)
		return err
	}
	ui.Text(c.Key("title"), m.title.Title).FontSize(14).SingleLine().Shrink(1).TextColor(theme.Of(c).Foreground)
	return nil
}

func (m *Mount) renderHeader(c *ui.Context) error {
	if len(m.title.Actions) == 0 {
		return nil
	}
	ui.Row(c.Key("header")).Shrink(0).Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Row(c.Key("actions")).Shrink(0).Gap(shell.ButtonGap).AlignItems(ui.Center).Children(func() {
			for _, action := range m.title.Actions {
				icon, _ := icons.Plugin(action.Icon)
				kit.IconButton(c.Key(action.ID), icon, action.Label, shell.HeaderButton, false).Disabled(action.Disabled).
					OnClick(func() { m.widgets.EmitHeaderAction(action.ID) })
			}
		})
	})
	return nil
}
