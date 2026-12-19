package desktop

import (
	"context"
	"path"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/picker"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

// Each opening owns a fresh browser. Project-relative names never share the
// host picker's history, clipboard, remembered directory or filesystem source.
type projectPicker struct {
	browser picker.State
	ctx     context.Context
	cancel  context.CancelFunc
	key     scope
	tree    protocol.WorktreeID
	tab     *canvasTab
	id      string
	at      importPoint
	failed  bool
}

func (p *projectState) closeProjectPicker() {
	if q := p.picker; q != nil {
		p.picker = nil
		q.cancel()
		q.browser.Close()
	}
}

func (p *projectState) canPick(t *canvasTab) bool {
	return p.current == p && t != nil && p.active == t && p.tab(t.canvas.ID) == t &&
		p.dialog == nil && !t.loading && !t.deleting && !t.importing && !t.recovery.blocked()
}

func (q *projectPicker) valid(p *projectState) bool {
	return p.picker == q && q.ctx.Err() == nil && p.scope == q.key && p.canPick(q.tab) && q.tab.canvas.ID == q.id
}

func (p *projectState) openProjectPicker(c *ui.Context, t *canvasTab) {
	if p.picker != nil || !p.canPick(t) {
		return
	}
	tree := importTree(p.ctx, p.services, p.scope)
	if tree == (protocol.WorktreeID{}) {
		p.notice(c, "creative_import_failed", true)
		return
	}
	ctx, cancel := context.WithCancel(p.ctx)
	q := &projectPicker{ctx: ctx, cancel: cancel, key: p.scope, tree: tree, tab: t, id: t.canvas.ID, at: importCenter(t)}
	p.picker = q
	s := p.services
	o := picker.Options{
		Mode: picker.Files, BrowseOnly: true, Title: "creative_file", Confirm: "settings_add",
		Projects: []picker.Location{{Name: p.name, Path: "/"}},
		Valid:    func() bool { return q.valid(p) },
		Source: picker.Source{Browse: func(dir string, done func(picker.Listing, string)) {
			if s.PrepareOn == nil || s.ExecuteOn == nil || s.Post == nil {
				done(picker.Listing{}, "directory_host_unavailable")
				return
			}
			go func() {
				listing, problem := q.list(s, dir)
				if ctx.Err() == nil {
					p.post(func(*ui.Context) {
						if q.valid(p) {
							done(listing, problem)
						}
					})
				}
			}()
		}},
		Choose: func(paths []string) bool {
			q.failed = !q.add(p, paths)
			return !q.failed
		},
	}
	if s.PickFiles != nil && s.ImportFile != nil {
		o.AlternateLabel = "files_upload"
		o.Alternate = func(c *ui.Context) {
			if q.valid(p) && importTree(ctx, s, q.key) == tree {
				p.closeProjectPicker()
				p.startImport(c, t, q.at, importInput{})
			}
		}
	}
	q.browser.Open(o)
}

func (p *projectState) renderProjectPicker(c *ui.Context) {
	q := p.picker
	if q == nil {
		return
	}
	if !q.valid(p) || importTree(q.ctx, p.services, q.key) != q.tree {
		p.closeProjectPicker()
		return
	}
	q.browser.View(c.Key(q))
	if q.failed {
		q.failed = false
		p.notice(c, "creative_import_failed", true)
	}
	if p.picker == q && !q.browser.Showing() {
		p.closeProjectPicker()
	}
}

// picker.Files resolves only ordinary file entries from the visible listing.
// Strip exactly the virtual root, never normalize an untrusted path into scope.
func (q *projectPicker) add(p *projectState, paths []string) bool {
	// Placement searches for an empty slot per card. Keep a single UI edit
	// bounded even if Select All targets a very large directory.
	if len(paths) > protocol.MAX_DIRECTORY_ENTRIES || !q.valid(p) || importTree(q.ctx, p.services, q.key) != q.tree {
		return false
	}
	files := make([]importedFile, 0, len(paths))
	for _, name := range paths {
		rel, ok := strings.CutPrefix(name, "/")
		if !ok || !model.ValidPath(rel) {
			return false
		}
		files = append(files, importedFile{path.Base(rel), rel})
	}
	return q.tab.addImports(q.at, files)
}
