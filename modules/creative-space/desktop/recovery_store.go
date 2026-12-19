package desktop

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

// A private write-ahead snapshot. Keep the base for a real three-way merge
// after a restart. No absolute project paths, credentials or media are stored.
type localDraft struct {
	Canvas    model.Canvas  `json:"canvas"`
	Base      model.Canvas  `json:"base"`
	Selection string        `json:"selection,omitempty"`
	Inflight  *model.Canvas `json:"inflight,omitempty"`
}

func (d localDraft) valid() bool {
	if d.Inflight != nil && (d.Inflight.ID != d.Canvas.ID || d.Inflight.Revision != d.Canvas.Revision || d.Inflight.Validate() != nil) {
		return false
	}
	return d.Canvas.Validate() == nil && (d.Canvas.Revision == 0 ||
		d.Base.ID == d.Canvas.ID && d.Base.Revision == d.Canvas.Revision && d.Base.Validate() == nil)
}

// Only the trusted desktop profile is a filesystem path. Hash all identifiers,
// including IDs that the remote server supplied. Each window writes its own
// record; one window must never erase another window's unsaved work.
func (p *projectState) draftDir() string {
	return fmt.Sprintf("creative-space-drafts/%x", sha256.Sum256([]byte(p.node.String()+"\x00"+p.project)))
}

func draftPrefix(id string) string { return fmt.Sprintf("%x-", sha256.Sum256([]byte(id))) }

func (p *projectState) openDraftDir(create bool) (*os.Root, error) {
	if !filepath.IsAbs(p.profileDir) {
		return nil, os.ErrInvalid
	}
	if create {
		// The first draft can precede the first preferences write.
		if err := os.MkdirAll(p.profileDir, 0700); err != nil {
			return nil, err
		}
	}
	profile, err := os.OpenRoot(p.profileDir)
	if err != nil {
		return nil, err
	}
	defer profile.Close()
	dir := p.draftDir()
	for _, name := range []string{"creative-space-drafts", dir} {
		if create {
			if err := profile.Mkdir(name, 0700); err != nil && !errors.Is(err, os.ErrExist) {
				return nil, err
			}
		}
		info, err := profile.Lstat(name)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			return nil, os.ErrPermission
		}
	}
	return profile.OpenRoot(dir)
}

type draftFile struct {
	name  string
	mu    sync.Mutex
	epoch atomic.Uint64
	timer *time.Timer // UI thread only
}

var openDrafts sync.Map // absolute private filename -> *draftFile

func (p *projectState) claim(name string) *draftFile {
	file := &draftFile{name: name}
	if _, busy := openDrafts.LoadOrStore(filepath.Join(p.profileDir, p.draftDir(), name), file); busy {
		return nil
	}
	return file
}

func (p *projectState) release(f *draftFile) {
	openDrafts.CompareAndDelete(filepath.Join(p.profileDir, p.draftDir(), f.name), f)
}

func (f *draftFile) stop() uint64 {
	if f.timer != nil {
		f.timer.Stop()
		f.timer = nil
	}
	return f.epoch.Add(1)
}

func snapshot(t *canvasTab) localDraft {
	return localDraft{Canvas: t.canvas.Clone(), Base: t.committed, Selection: t.selected, Inflight: t.autosave.inflight}
}

// Local I/O runs off the UI thread. Stop + epoch + the per-file lock ensure a
// late timer cannot overwrite a newer snapshot or resurrect a discarded tab.
func (p *projectState) persist(t *canvasTab) {
	if p.profileDir == "" {
		return
	}
	if !t.dirty() && !t.saving {
		p.forgetLocal(t)
		return
	}
	if t.autosave.file == nil {
		t.autosave.file = p.claim(draftPrefix(t.canvas.ID) + model.NewID() + ".json")
	}
	f := t.autosave.file
	if f == nil {
		t.autosave.localError = true
		return
	}
	epoch := f.stop()
	d := snapshot(t)
	f.timer = time.AfterFunc(120*time.Millisecond, func() {
		err := p.store(f, epoch, d)
		p.post(func(*ui.Context) {
			if f.epoch.Load() == epoch && t.autosave.file == f {
				t.autosave.localError = err != nil
			}
		})
	})
}

func (p *projectState) store(f *draftFile, epoch uint64, d localDraft) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if epoch != f.epoch.Load() {
		return nil
	}
	if !d.valid() {
		return os.ErrInvalid
	}
	data, err := json.Marshal(d)
	if err != nil {
		return err
	}
	return p.writeLocal(f.name, data)
}

func (p *projectState) writeLocal(name string, data []byte) error {
	dir, err := p.openDraftDir(true)
	if err != nil {
		return err
	}
	defer dir.Close()
	tmp := "." + model.NewID()
	file, err := dir.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer dir.Remove(tmp)
	_, err = file.Write(data)
	if err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return dir.Rename(tmp, name)
}

func (p *projectState) forgetLocal(t *canvasTab) {
	f := t.autosave.file
	if f == nil {
		return
	}
	f.stop()
	f.mu.Lock()
	defer f.mu.Unlock()
	dir, err := p.openDraftDir(false)
	if err == nil {
		err = dir.Remove(f.name)
		dir.Close()
	}
	t.autosave.localError = err != nil && !errors.Is(err, os.ErrNotExist)
	p.release(f)
	t.autosave.file = nil
}

func (p *projectState) flushLocal(t *canvasTab) {
	if p.profileDir == "" {
		return
	}
	if !t.dirty() && !t.saving {
		p.forgetLocal(t)
		return
	}
	f := t.autosave.file
	if f == nil {
		f = p.claim(draftPrefix(t.canvas.ID) + model.NewID() + ".json")
	}
	if f != nil {
		t.autosave.localError = p.store(f, f.stop(), snapshot(t)) != nil
		p.release(f)
		t.autosave.file = nil
	}
}

func loadLocal(dir *os.Root, name string) (localDraft, error) {
	var d localDraft
	info, err := dir.Lstat(name)
	const limit = 3*model.MaxCanvasBytes + 4096
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return d, os.ErrInvalid
	}
	file, err := dir.Open(name)
	if err != nil {
		return d, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || len(data) > limit || json.Unmarshal(data, &d) != nil || !d.valid() || !strings.HasPrefix(name, draftPrefix(d.Canvas.ID)) || !model.ValidID(strings.TrimSuffix(strings.TrimPrefix(name, draftPrefix(d.Canvas.ID)), ".json")) {
		return d, os.ErrInvalid
	}
	return d, nil
}

func (p *projectState) readLocal() (map[string]localDraft, error) {
	dir, err := p.openDraftDir(false)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	entries, err := dir.Open(".")
	if err != nil {
		return nil, err
	}
	defer entries.Close()
	names, err := entries.Readdirnames(-1)
	out := make(map[string]localDraft)
	for _, name := range names {
		if !strings.HasSuffix(name, ".json") {
			continue
		}
		d, readErr := loadLocal(dir, name)
		if readErr != nil {
			err = readErr
			continue
		}
		out[name] = d
	}
	return out, err
}

// Remember only a confirmed board ID. The profile directory is scoped to
// the node and project, and the marker is never treated as a draft.
const panelSelection = "last-panel-canvas"

func (p *projectState) readPanelSelection() string {
	dir, err := p.openDraftDir(false)
	if err != nil {
		return ""
	}
	defer dir.Close()
	info, err := dir.Lstat(panelSelection)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 256 {
		return ""
	}
	data, err := dir.ReadFile(panelSelection)
	if err != nil || !model.ValidID(string(data)) {
		return ""
	}
	return string(data)
}

func (p *projectState) rememberPanel(id string) {
	if id == p.lastPanel || !model.ValidID(id) {
		return
	}
	p.lastPanel = id
	if p.profileDir == "" {
		return
	}
	// Serialize writes and drain them on shutdown. A slow earlier write must
	// never win over a later menu selection.
	previous := p.panelWrite
	done := make(chan struct{})
	p.panelWrite = done
	go func() {
		if previous != nil {
			<-previous
		}
		err := p.writeLocal(panelSelection, []byte(id))
		close(done)
		if err != nil {
			p.post(func(c *ui.Context) { p.notice(c, "creative_local_error", true) })
		}
	}()
}

func (p *projectState) restoreDrafts() {
	if p.profileDir == "" {
		return
	}
	p.restoring = true
	go func() {
		drafts, err := p.readLocal()
		last := p.readPanelSelection()
		p.post(func(c *ui.Context) {
			p.restoring = false
			p.lastPanel = last
			if err != nil {
				p.notice(c, "creative_local_error", true)
			}
			for name, d := range drafts {
				if p.tab(d.Canvas.ID) != nil {
					continue
				}
				f := p.claim(name)
				if f == nil {
					continue
				}
				t := &canvasTab{owner: p, canvas: d.Canvas, committed: d.Base, selected: d.Selection}
				t.autosave.file = f
				t.autosave.inflight = d.Inflight
				t.recovery.restored = true
				t.checkSelection()
				p.tabs = append(p.tabs, t)
				if p.active == nil || d.Canvas.ID == last {
					p.active = t
				}
			}
			if p.current == p {
				p.refresh()
			}
		})
	}()
}
