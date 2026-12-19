package desktop

import (
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
	"github.com/sailry/sailry-harness/sdk/desktop/i18n"
	"github.com/sailry/sailry-harness/sdk/desktop/icons"
)

func (t *canvasTab) canClear() bool {
	return !t.importing && !t.loading && !t.saving && !t.deleting && !t.recovery.blocked() &&
		(len(t.canvas.Nodes) > 0 || t.inline != nil && t.inline.adding)
}

// Clear only the board graph. The undo entry owns the old slices; no file
// mutation, delete/recreate or destination reassignment is involved.
func (t *canvasTab) clearContents() {
	before := t.canvas
	t.canvas.Nodes, t.canvas.Edges = nil, nil
	t.selected, t.editor.focusNode = "", ""
	t.editor.selectOnly("")
	t.editor.fit()
	t.checkpoint(before)
}

func (p *projectState) canDelete(t *canvasTab) bool {
	return t != nil && p.active == t && p.tab(t.canvas.ID) == t && p.loaded && !p.listFailed &&
		len(p.summaries) > 1 && slices.ContainsFunc(p.summaries, func(s model.Summary) bool { return s.ID == t.canvas.ID }) &&
		!t.dirty() && t.inline == nil && !t.saving && !t.deleting && !t.importing && !t.loading && t.canvas.Revision != 0 && !t.recovery.blocked()
}

func (p *projectState) boardActions(c *ui.Context, t *canvasTab, m *kit.Menu) {
	if m.Item(i18n.T(c, "creative_clear")).Disabled(!t.canClear()).Chosen() && t.finishInline(c, false) && t.canClear() {
		p.dialog = &form{action: "clear", tab: t, revision: t.canvas.Revision}
	}
	if len(p.summaries) > 1 && m.Item(i18n.T(c, "creative_delete")).Icon(icons.Trash).Disabled(!p.canDelete(t)).Chosen() {
		p.dialog = &form{action: "delete", tab: t}
	}
}

func (t *canvasTab) groupAction(c *ui.Context) {
	// Reserve a stable slot so selecting or undoing cards never shifts the
	// import, text or undo targets under a pointer between successive clicks.
	if t.canGroup() {
		kit.IconButton(c.Key("group"), icons.Cards, i18n.T(c, "creative_group"), 28, false).Disabled(t.importing).OnClick(func() { t.group(c) })
	} else if n := t.node(t.selected); n != nil && n.Kind == "frame" {
		kit.IconButton(c.Key("ungroup"), icons.Cards, i18n.T(c, "creative_ungroup"), 28, false).Disabled(t.importing).OnClick(t.ungroup)
	} else {
		kit.IconButton(c.Key("group"), icons.Cards, i18n.T(c, "creative_group"), 28, false).Disabled(true)
	}
}
