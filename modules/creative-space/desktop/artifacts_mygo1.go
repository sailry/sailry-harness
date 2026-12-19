//go:build mygo1

package desktop

import (
	"slices"

	st "github.com/egoist/mygo/style"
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
	box := ui.Column().Key("artifact-action").Style(st.Shrink(0), st.Padding(8, 12))
	open := ui.NewSignal(false)
	revision := ui.NewSignal(0)
	p := &artifactPicker{ArtifactContext: source}
	p.notify = func() {
		open.Set(p.open)
		revision.Set(revision.Peek() + 1)
	}
	ui.Watch(open.Get, func(show, _ bool) { p.open = show })
	// This owner captures a single gallery. Late callbacks cannot revive it.
	ui.OnCleanup(func() { *p = artifactPicker{generation: p.generation + 1} })
	box.Children(func() {
		renderOutputReceipt(c, source)
		b := kit.SecondaryIcon(c, icons.Dashboard, i18n.T(c, "creative_artifact_add")).Key("add")
		b.HasPopup(ui.PopupDialog).Expanded(open).Disabled(func() bool { revision.Get(); return p.busy }).OnClick(func() {
			p.file, p.canvas, p.canvases = "", nil, nil
			p.open = !open.Peek()
			p.notify()
		})
		kit.Popover(c, b, open, func(panel ui.Element) {
			kit.Snapped(panel).Style(st.Padding(8), st.Width(288), st.Gap(4))
			ui.Dynamic(func() { revision.Get(); p.options(c) })
		}, ui.Placement{Side: ui.SideTop, Offset: 8})
	})
}

func (p *artifactPicker) options(c *ui.Context) {
	if p.busy {
		kit.Busy(c)
		return
	}
	row := func(id, label string, icon, end *ui.SVG, action func()) {
		b := composer.MenuRow(c, kit.Ghost(c, label, false).Key(id), icon, label, theme.Of(c).Foreground, end)
		b.OnClick(func() {
			action()
			if p.notify != nil {
				p.notify()
			}
		})
		kit.Tooltip(c, b, label)
	}
	switch {
	case p.file == "":
		ui.ScrollView().Key("files").Style(st.MaxHeight(256)).Children(func() {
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
			ui.Text(i18n.T(c, "creative_destination_empty")).Style(st.FontSize(kit.RowFont), st.Padding(8))
		}
		ui.ScrollView().Key("canvases").Style(st.MaxHeight(256)).Children(func() {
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
		ui.ScrollView().Key("frames").Style(st.MaxHeight(256)).Children(func() {
			row("root", i18n.T(c, "creative_destination_canvas"), icons.Dashboard, nil, func() { p.add(c, "") })
			for _, node := range p.canvas.Nodes {
				if node.Kind == "frame" {
					row("frame-"+node.ID, node.Name, icons.Square, nil, func() { p.add(c, node.ID) })
				}
			}
		})
	}
}
