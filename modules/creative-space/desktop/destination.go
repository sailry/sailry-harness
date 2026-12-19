package desktop

import (
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

// Receipts belong to the project assets gallery, not the composer. Read once
// per mounted set of files; a hidden conversation needs no poll or timer.
type destinationPicker struct {
	shell.OutputContext
	generation uint64
	notify     func()
	busy       bool
	paths      []string
	current    *model.Destination
	receipt    *model.OutputReceipt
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
	if p.notify != nil {
		p.notify()
	}
	generation := p.generation
	p.Execute(cmd, func(c *ui.Context, out protocol.Output, err error) {
		if generation != p.generation || p.Project != req.Project || p.Session != req.Session {
			return
		}
		p.busy = false
		if p.notify != nil {
			defer p.notify()
		}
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
