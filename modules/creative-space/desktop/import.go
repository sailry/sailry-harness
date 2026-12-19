package desktop

import (
	"context"
	"math"
	"path"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
	kit "github.com/sailry/sailry-harness/sdk/desktop/controls"
	"github.com/sailry/sailry-harness/sdk/desktop/i18n"
	"github.com/sailry/sailry-harness/sdk/desktop/native"
	"github.com/sailry/sailry-harness/sdk/desktop/view"
)

const importDirectory = "Creative Space/Imports"

type importPoint struct {
	x, y  float64
	frame string
}

func importAt(t *canvasTab, x, y float64) importPoint {
	at := importPoint{x: x, y: y}
	for _, n := range t.canvas.Nodes {
		if n.Kind == "frame" && x >= n.X && y >= n.Y && x <= n.X+n.W && y <= n.Y+n.H {
			at.frame = n.ID
		}
	}
	return at
}

func importCenter(t *canvasTab) importPoint {
	x, y := t.editor.center()
	// Picker actions have no drop coordinate. Aim at a selected frame's
	// own center, never a potentially far-away viewport center inside it.
	if frame := t.node(t.selected); frame != nil && frame.Kind == "frame" {
		return importPoint{x: frame.X + frame.W/2, y: frame.Y + frame.H/2, frame: frame.ID}
	}
	return importAt(t, x, y)
}

type importedFile struct{ name, path string }

// Build on the live draft (not a snapshot from before the picker) and make a
// whole batch a single undo step. Undo never deletes a published project file.
func (t *canvasTab) addImports(at importPoint, files []importedFile) bool {
	if len(files) == 0 || t.deleting {
		return false
	}
	draft := t.canvas.Clone()
	// A frame can be removed while a transfer is in flight. Keep the files
	// on the canvas without restoring the deleted frame.
	frameIndex := -1
	if at.frame != "" {
		for i, n := range draft.Nodes {
			if n.ID == at.frame && n.Kind == "frame" {
				frameIndex = i
				break
			}
		}
		if frameIndex < 0 {
			at.frame = ""
		}
	}
	const width, height, gap = 208.0, 144.0, 16.0
	left, top := at.x-width/2, at.y-height/2
	right := left + 4*(width+gap) - gap
	if frameIndex >= 0 {
		frame := draft.Nodes[frameIndex]
		left = max(frame.X+gap, min(left, frame.X+frame.W-gap-width))
		top = max(frame.Y+44, top)
		right = max(left+width, frame.X+frame.W-gap)
	} else if t.editor.zoom > 0 && t.editor.width > 0 {
		edge, _ := t.editor.worldAt(t.editor.width, 0)
		right = max(left+width, min(right, edge-gap))
	}
	// Keep the first row anchored to the drop, then wrap at the frame or
	// viewport edge. Advance past the blocking edge, not one pixel at a time.
	x, y := left, top
	blockers := t.canvas.Nodes // The monotonically advancing batch cannot overlap itself.
	for _, f := range files {
		for {
			if x+width > right {
				x, y = left, y+height+gap
			}
			next, bottom := x, math.Inf(1)
			for _, b := range blockers {
				if b.ID != at.frame && x < b.X+b.W+gap && x+width+gap > b.X && y < b.Y+b.H+gap && y+height+gap > b.Y {
					next = max(next, b.X+b.W+gap)
					bottom = min(bottom, b.Y+b.H+gap)
				}
			}
			if next == x {
				break
			}
			if x == left && next+width > right {
				// A tall obstacle covers the entire row. Skip it in one step.
				y = bottom
				continue
			}
			x = next
		}
		n := model.Node{ID: model.NewID(), Kind: model.FileKind(f.path), Name: f.name, Path: f.path, Parent: at.frame,
			X: x, Y: y, W: width, H: height}
		if frameIndex >= 0 {
			model.ExpandFrame(&draft.Nodes[frameIndex], n)
		}
		draft.Nodes = append(draft.Nodes, n)
		x += width + gap
	}
	if draft.Validate() != nil {
		return false
	}
	before := t.canvas
	t.canvas, t.selected = draft, draft.Nodes[len(draft.Nodes)-1].ID
	t.editor.selectOnly(t.selected)
	for _, n := range draft.Nodes[len(before.Nodes):] {
		t.editor.selected[n.ID] = true
	}
	t.checkpoint(before)
	return true
}

func importTree(ctx context.Context, services view.Services, key scope) protocol.WorktreeID {
	if services.Snapshot == nil || key.node == (protocol.NodeID{}) {
		return protocol.WorktreeID{}
	}
	return previewTree(ctx, services, key, importDirectory)
}

// The tree owns the path. Never reinterpret it as a path on this desktop.
func (p *projectState) importReference(t *canvasTab, at importPoint, d native.FileDrag) bool {
	if d.Source == nil || d.Directory || !model.ValidPath(d.Path) || d.Source.FileDirectory.Node != p.node {
		return false
	}
	tree := importTree(p.ctx, p.services, p.scope)
	if tree == (protocol.WorktreeID{}) || d.Source.ID != tree.String() {
		return false
	}
	if _, dirty := d.Source.FileDraft(d.Path); dirty {
		return false
	}
	return t.addImports(at, []importedFile{{path.Base(d.Path), d.Path}})
}

type importInput struct {
	paths []string
	image []byte
	ext   string
}

// An empty input means show the native multi-select picker. A cancelled picker
// is not a failed import. Keep all confirmed files when another selection fails.
func importFiles(ctx context.Context, services view.Services, key scope, in importInput) ([]importedFile, bool) {
	if services.ImportFile == nil {
		return nil, false
	}
	tree := importTree(ctx, services, key)
	if tree == (protocol.WorktreeID{}) {
		return nil, false
	}
	if len(in.paths) == 0 && len(in.image) == 0 {
		if services.PickFiles == nil {
			return nil, false
		}
		paths, err := services.PickFiles(ctx)
		if err != nil {
			return nil, false
		}
		in.paths = paths
	}
	var files []importedFile
	complete := true
	publish := func(name, source string, data []byte) {
		// Prefix the basename rather than trusting a local directory. The Node
		// enforces exclusive creation even on a name collision or racing write.
		destination := importDirectory + "/" + model.NewID() + "-" + name
		if ctx.Err() != nil || strings.TrimSpace(name) == "" || !model.ValidPath(name) || path.Base(name) != name || len(path.Base(destination)) > 255 ||
			services.ImportFile(ctx, key.node, view.FileImport{Worktree: tree, Path: destination, Source: source, Data: data}) != nil {
			complete = false
			return
		}
		files = append(files, importedFile{name, destination})
	}
	if len(in.image) > 0 {
		publish("Clipboard."+in.ext, "", in.image)
	}
	for _, source := range in.paths {
		if !filepath.IsAbs(source) {
			complete = false
			continue
		}
		publish(filepath.Base(source), source, nil)
	}
	return files, complete
}

func (p *projectState) startImport(c *ui.Context, t *canvasTab, at importPoint, in importInput) {
	if t.importing {
		p.notice(c, "creative_import_busy", true)
		return
	}
	if t.loading || t.deleting || t.recovery.blocked() || p.dialog != nil || p.picker != nil || p.current != p || p.active != t {
		p.notice(c, "creative_import_failed", true)
		return
	}
	var failure string
	if c != nil {
		failure = i18n.T(c, "creative_import_failed")
	}
	t.importing = true
	key, id, services := p.scope, t.canvas.ID, p.services
	go func() {
		files, complete := importFiles(p.ctx, services, key, in)
		p.post(func(c *ui.Context) {
			t.importing = false
			if len(files) != 0 && (p.scope != key || p.tab(id) != t || !t.addImports(at, files)) {
				complete = false
			}
			if !complete && c != nil {
				// A transfer can finish in another project. Identify the original
				// canvas and where to check for unconfirmed publications.
				c.AddToast(ui.Toast{ID: "creative-import-" + id, Type: "error", Timeout: kit.ToastDuration(c),
					Title: failure + ": " + p.name + " / " + t.canvas.Name + " (" + importDirectory + ")"})
			}
		})
	}()
}
