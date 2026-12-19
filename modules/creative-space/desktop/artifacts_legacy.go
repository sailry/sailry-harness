//go:build !mygo1

package desktop

import (
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

func renderArtifacts(c *ui.Context, source shell.ArtifactContext) {
	if source.Node == "" || source.Project == "" || source.Session == "" || source.Execute == nil || !slices.ContainsFunc(source.Paths, model.ValidPath) {
		return
	}
	box := ui.Column(c.Key("artifact-action")).Shrink(0).Padding(8, 12)
	p := ui.Local(box, "picker", func() artifactPicker { return artifactPicker{} })
	if p.Node != source.Node || p.Project != source.Project || p.Session != source.Session ||
		p.file != "" && !slices.Contains(source.Paths, p.file) {
		// Retire the previous callbacks even if focus later cycles back to this owner.
		*p = artifactPicker{generation: p.generation + 1}
	}
	p.ArtifactContext = source
	box.OnUnmount(func() { *p = artifactPicker{generation: p.generation + 1} }).Children(func() {
		renderOutputReceipt(c, source)
		b := kit.SecondaryIcon(c.Key("add"), icons.Dashboard, i18n.T(c, "creative_artifact_add"))
		b.HasPopup(ui.PopupDialog).Expanded(p.open).Disabled(p.busy).OnClick(func() {
			p.file, p.canvas, p.canvases = "", nil, nil
			p.open = !p.open
		})
		panel := kit.Popover(c, b, &p.open, func() { p.options(c) })
		if panel != (ui.Element{}) {
			kit.Snapped(panel).AttachTo(b, ui.AnchorTopStart, ui.AnchorBottomStart).Margin(0, 0, 8, 0).Padding(8).Width(288).Gap(4)
		}
	})
}

func (p *artifactPicker) options(c *ui.Context) {
	if p.busy {
		kit.Busy(c)
		return
	}
	row := func(id, label string, icon, end *ui.SVG, action func()) {
		b := composer.MenuRow(c, kit.Ghost(c.Key(id), label, false), icon, label, theme.Of(c).Foreground, end)
		b.OnClick(action)
		kit.Tooltip(c, b, label)
	}
	switch {
	case p.file == "":
		ui.Scroll(c.Key("files")).MaxHeight(256).Children(func() {
			for _, file := range p.Paths {
				if model.ValidPath(file) {
					row(file, file, icons.File, icons.ChevronRight, func() {
						p.file = file
						p.request(c, model.Request{Action: "list"}, func(_ *ui.Context, r model.Result) { p.canvases = r.Canvases })
					})
				}
			}
		})
	case p.canvas == nil:
		row("back", p.file, icons.ChevronLeft, nil, func() { p.file = "" })
		if len(p.canvases) == 0 {
			ui.Text(c, i18n.T(c, "creative_destination_empty")).FontSize(kit.RowFont).Padding(8)
		}
		ui.Scroll(c.Key("canvases")).MaxHeight(256).Children(func() {
			for _, canvas := range p.canvases {
				row(canvas.ID, canvas.Name, icons.Dashboard, icons.ChevronRight, func() {
					p.request(c, model.Request{Action: "read", CanvasID: canvas.ID}, func(c *ui.Context, r model.Result) {
						if r.Canvas == nil || r.Canvas.ID != canvas.ID || r.Canvas.Revision == 0 || r.Canvas.Validate() != nil {
							p.failed(c)
							return
						}
						p.canvas = r.Canvas
					})
				})
			}
		})
	default:
		row("back", p.canvas.Name, icons.ChevronLeft, nil, func() { p.canvas = nil })
		ui.Scroll(c.Key("frames")).MaxHeight(256).Children(func() {
			row("root", i18n.T(c, "creative_destination_canvas"), icons.Dashboard, nil, func() { p.add(c, "") })
			for _, node := range p.canvas.Nodes {
				if node.Kind == "frame" {
					row("frame-"+node.ID, node.Name, icons.Square, nil, func() { p.add(c, node.ID) })
				}
			}
		})
	}
}
