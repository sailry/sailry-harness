package desktop

import (
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
	"github.com/sailry/sailry-harness/sdk/desktop/i18n"
	"github.com/sailry/sailry-harness/sdk/desktop/icons"
)

func (t *canvasTab) setParent(id, parent string) {
	n := t.node(id)
	if n == nil || n.Kind == "frame" || n.Parent == parent {
		return
	}
	before := t.canvas.Clone()
	n.Parent = parent
	if parent != "" {
		model.Place(&t.canvas, n)
	}
	if t.canvas.Validate() != nil {
		t.canvas = before
		return
	}
	t.editor.reveal(*n)
	t.checkpoint(before)
}

func (t *canvasTab) toggleEdge(edge model.Edge) {
	next := t.canvas.Clone()
	if i := slices.Index(next.Edges, edge); i >= 0 {
		next.Edges = slices.Delete(next.Edges, i, i+1)
	} else {
		next.Edges = append(next.Edges, edge)
	}
	if next.Validate() != nil {
		return
	}
	before := t.canvas
	t.canvas = next
	t.checkpoint(before)
}

func (p *projectState) selectionMenu(c *ui.Context, t *canvasTab) {
	n := t.node(t.selected)
	if n == nil {
		kit.IconButton(c.Key("selection"), icons.Network, i18n.T(c, "creative_edges"), 28, false).Disabled(true)
		return
	}
	kit.MenuButton(c.Key("selection"), "creative-selection", func(b ui.Element) { kit.IconLook(c, b, icons.Network, i18n.T(c, "creative_edges"), "", 28, false) }, func(m *kit.Menu) {
		if m.Item(i18n.T(c, "workspace_rename")).Icon(icons.Pencil).Chosen() {
			t.beginInline(n.ID, false)
		}
		if m.Item(i18n.T(c, "creative_text")).Icon(icons.FileText).Chosen() {
			t.beginInline(n.ID, true)
		}
		if n.Kind != "frame" {
			m.Submenu(i18n.T(c, "creative_frame"), func(m *kit.Menu) {
				if m.Item(i18n.T(c, "creative_no_frame")).Checked(n.Parent == "").Chosen() {
					t.setParent(n.ID, "")
				}
				for _, f := range t.canvas.Nodes {
					if f.Kind == "frame" && m.Item(f.Name).Checked(f.ID == n.Parent).Chosen() {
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
					t.toggleEdge(edge)
				}
			}
		}
		m.Separator()
		if n.Kind == "frame" {
			if m.Item(i18n.T(c, "creative_ungroup")).Icon(icons.Square).Chosen() {
				t.ungroup()
			}
		} else if m.Item(i18n.T(c, "creative_remove")).Icon(icons.Trash).Chosen() {
			t.removeNode(n.ID)
		}
	})
}
