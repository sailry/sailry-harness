package desktop

import (
	"path"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
	"github.com/sailry/sailry-harness/sdk/desktop/native"
)

func registerArtifacts(assembly *native.Assembly) {
	for i := range assembly.WorkspacePages {
		if page := &assembly.WorkspacePages[i]; page.Page == PageID {
			page.ArtifactAction = renderArtifacts
			return
		}
	}
}

// This one-shot action is separate from the session's output destination.
// Neither a link nor an open workspace tab is needed to choose a target.
type artifactPicker struct {
	shell.ArtifactContext
	generation uint64
	open, busy bool
	file       string
	canvases   []model.Summary
	canvas     *model.Canvas
}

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

func (p *artifactPicker) request(c *ui.Context, req model.Request, done func(*ui.Context, model.Result)) {
	if p.busy || !p.open || p.Execute == nil || !slices.Contains(p.Paths, p.file) {
		return
	}
	req.Project, req.Session = p.Project, p.Session
	cmd, err := model.Command(req)
	if err != nil {
		p.failed(c)
		return
	}
	p.busy = true
	generation := p.generation
	p.Execute(cmd, func(c *ui.Context, out protocol.Output, err error) {
		if p.generation != generation {
			return
		}
		p.busy = false
		result, err := decode(out, err)
		if err != nil {
			p.open = false
			if p.Report != nil {
				p.Report(c, err)
			} else {
				p.failed(c)
			}
			return
		}
		done(c, result)
	})
}

func (p *artifactPicker) failed(c *ui.Context) {
	p.open = false
	if c != nil {
		kit.Toast(c, kit.Failed, i18n.T(c, "creative_failed"))
	}
}

func (p *artifactPicker) add(c *ui.Context, frame string) {
	if p.canvas == nil || !model.ValidPath(p.file) {
		return
	}
	next := p.canvas.Clone()
	n := model.Node{ID: model.NewID(), Name: path.Base(p.file), Kind: model.FileKind(p.file), Path: p.file, Parent: frame}
	model.Place(&next, &n)
	next.Nodes = append(next.Nodes, n)
	if next.Validate() != nil {
		p.failed(c)
		return
	}
	p.request(c, model.Request{Action: "save", CanvasID: next.ID, Expected: next.Revision, Canvas: &next}, func(c *ui.Context, r model.Result) {
		if r.Canvas == nil || r.Canvas.ID != next.ID || r.Canvas.Revision <= next.Revision || !slices.Contains(r.Canvas.Nodes, n) {
			p.failed(c)
			return
		}
		p.open = false
		if c != nil {
			kit.Toast(c, kit.Done, i18n.T(c, "creative_artifact_added"))
		}
	})
}
