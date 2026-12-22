package desktop

import (
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
	"github.com/sailry/sailry-harness/sdk/desktop/i18n"
	"github.com/sailry/sailry-harness/sdk/desktop/icons"
)

func (p *projectState) selectionMenu(c *ui.Context, t *canvasTab) {
	actions := func(m *kit.Menu) {
		n := t.node(t.selected)
		if n == nil {
			return
		}
		if m.Item(i18n.T(c, "workspace_rename")).Icon(icons.Pencil).Chosen() {
			defer p.publish()
			t.beginInline(n.ID, false)
		}
		if m.Item(i18n.T(c, "creative_text")).Icon(icons.FileText).Chosen() {
			defer p.publish()
			t.beginInline(n.ID, true)
		}
		if n.Kind != "frame" {
			m.Submenu(i18n.T(c, "creative_frame"), func(m *kit.Menu) {
				if m.Item(i18n.T(c, "creative_no_frame")).Checked(n.Parent == "").Chosen() {
					defer p.publish()
					t.setParent(n.ID, "")
				}
				for _, f := range t.canvas.Nodes {
					if f.Kind == "frame" && m.Item(f.Name).Checked(f.ID == n.Parent).Chosen() {
						defer p.publish()
						t.setParent(n.ID, f.ID)
					}
				}
			})
		}
		if len(t.canvas.Nodes) > 1 {
			m.Separator()
			for _, kind := range []string{"reference", "derived", "sequence"} {
				m.Submenu(i18n.T(c, "creative_"+kind), func(m *kit.Menu) {
					for _, target := range t.canvas.Nodes {
						if target.ID == n.ID {
							continue
						}
						edge := model.Edge{From: n.ID, To: target.ID, Kind: kind}
						if m.Item(target.Name).Checked(slices.Contains(t.canvas.Edges, edge)).Chosen() {
							defer p.publish()
							t.toggleEdge(edge)
						}
					}
				})
			}
			for _, edge := range t.canvas.Edges {
				if edge.To != n.ID {
					continue
				}
				if src := t.node(edge.From); src != nil && m.Item(i18n.T(c, "creative_unlink")+": "+src.Name+" → "+i18n.T(c, "creative_"+edge.Kind)).Chosen() {
					defer p.publish()
					t.toggleEdge(edge)
				}
			}
		}
		m.Separator()
		if n.Kind == "frame" {
			if m.Item(i18n.T(c, "creative_ungroup")).Icon(icons.Square).Chosen() {
				defer p.publish()
				t.ungroup()
			}
		} else if m.Item(i18n.T(c, "creative_remove")).Icon(icons.Trash).Chosen() {
			defer p.publish()
			t.removeNode(n.ID)
		}
	}
	available := ui.NewMemo(func() bool { p.watch(); return t.node(t.selected) != nil })
	ui.Dynamic(func() {
		if !available.Get() {
			kit.IconButton(c, icons.Network, i18n.T(c, "creative_edges"), 28, false).Key("selection").Disabled(true)
			return
		}
		kit.MenuButton(c, "creative-selection", func(b ui.Element) { kit.IconLook(c, b, icons.Network, i18n.T(c, "creative_edges"), "", 28, false) }, actions)
	})
}
