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
)

// Receipts belong to the project assets gallery, not the composer. Read once
// per mounted set of files; a hidden conversation needs no poll or timer.
type destinationPicker struct {
	shell.OutputContext
	generation uint64
	busy       bool
	paths      []string
	current    *model.Destination
	receipt    *model.OutputReceipt
}

func renderOutputReceipt(c *ui.Context, source shell.ArtifactContext) {
	scope := source.OutputContext
	if scope.App == nil || scope.OwnerNode == "" || scope.OwnerNode != source.Node || scope.Execute == nil {
		return
	}
	box := ui.Column(c.Key("canvas-receipt")).FillWidth().Shrink(0)
	p := ui.Local(box, "receipt", func() destinationPicker { return destinationPicker{} })
	if p.Project != scope.Project || p.Session != scope.Session || p.OwnerNode != scope.OwnerNode || p.App != scope.App || !slices.Equal(source.Paths, p.paths) {
		*p = destinationPicker{OutputContext: scope, paths: slices.Clone(source.Paths), generation: p.generation + 1}
		p.request(model.Request{Action: "get_destination"})
	}
	box.OnUnmount(func() { *p = destinationPicker{generation: p.generation + 1} }).Children(func() {
		r := p.receipt
		if r == nil {
			return
		}
		if r.Status == "failed" {
			ui.Text(c, i18n.T(c, "creative_output_failed")).FontSize(kit.RowFont).TextColor(theme.Of(c).Danger)
			kit.SecondaryIcon(c.Key("retry"), icons.RotateCw, i18n.T(c, "creative_output_retry")).Disabled(p.busy).OnClick(func() { p.retry(r.ID) })
			return
		}
		if r.Status != "placed" {
			return
		}
		ui.Text(c, i18n.T(c, "creative_output_added")).FontSize(kit.RowFont).TextColor(theme.Of(c).SecondaryInk())
		ui.Scroll(c.Key("placed")).MaxHeight(96).Children(func() {
			for _, file := range r.Paths {
				if !model.ValidPath(file) || !slices.Contains(p.paths, file) {
					continue
				}
				b := composer.MenuRow(c, kit.Ghost(c.Key(file), file, false), icons.Dashboard, path.Base(file), theme.Of(c).Foreground, icons.ChevronRight)
				kit.Tooltip(c, b, file)
				b.OnClick(func() { p.reveal(c, r, file) })
			}
		})
	})
}

func (p *destinationPicker) request(req model.Request) {
	if p.busy || p.Session == "" || p.Project == "" || p.Execute == nil {
		return
	}
	req.Project, req.Session = p.Project, p.Session
	cmd, err := model.Command(req)
	if err != nil {
		return
	}
	p.busy = true
	generation := p.generation
	p.Execute(cmd, func(c *ui.Context, out protocol.Output, err error) {
		if generation != p.generation || p.Project != req.Project || p.Session != req.Session {
			return
		}
		p.busy = false
		result, err := decode(out, err)
		if err != nil {
			if req.Action == "retry_output" && p.Report != nil {
				p.Report(c, err)
			}
			return
		}
		p.current, p.receipt = nil, nil
		r := result.Receipt
		if r == nil || !model.ValidID(r.ID) || !model.ValidID(r.CanvasID) || r.FrameID != "" && !model.ValidID(r.FrameID) {
			return
		}
		// A previous manual link may still exist. Only the receipt identifies
		// the target of this delivery, including unlinked automatic placements.
		p.current = &model.Destination{CanvasID: r.CanvasID, FrameID: r.FrameID}
		for _, file := range r.Paths {
			if model.ValidPath(file) && slices.Contains(p.paths, file) {
				p.receipt = r
				break
			}
		}
	})
}

func (p *destinationPicker) retry(id string) {
	if p.current == nil || p.receipt == nil || p.receipt.ID != id || p.receipt.Status != "failed" || p.receipt.CanvasID != p.current.CanvasID || p.receipt.FrameID != p.current.FrameID {
		return
	}
	p.request(model.Request{Action: "retry_output", ReceiptID: id})
}
