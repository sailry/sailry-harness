package desktop

import (
	"path"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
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
	notify     func()
	open, busy bool
	file       string
	canvases   []model.Summary
	canvas     *model.Canvas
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
	if p.notify != nil {
		p.notify()
	}
	generation := p.generation
	p.Execute(cmd, func(c *ui.Context, out protocol.Output, err error) {
		if p.generation != generation {
			return
		}
		p.busy = false
		if p.notify != nil {
			defer p.notify()
		}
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
