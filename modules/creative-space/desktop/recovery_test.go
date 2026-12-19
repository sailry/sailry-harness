package desktop

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
)

func TestCreativeMergeMovementAndReturnedMedia(t *testing.T) {
	p, tab := fixture(t)
	base := tab.canvas.Clone()
	tab.canvas.Nodes[1].X = 120
	tab.checkpoint(base.Clone())
	remote := base.Clone()
	remote.Revision++
	remote.Nodes[1].Path = "art/hero-v2.png"
	remote.Nodes = append(remote.Nodes, model.Node{ID: "audio", Kind: "audio", Name: "Music", Path: "audio/theme.wav", Parent: "cover", W: 240, H: 160})
	remote.Edges = append(remote.Edges, model.Edge{From: "hero", To: "audio", Kind: "sequence"})
	p.receive(tab, remote)
	if tab.recovery.blocked() || !tab.dirty() || tab.canvas.Revision != 3 || tab.canvas.Nodes[1].X != 120 || tab.canvas.Nodes[1].Path != "art/hero-v2.png" || len(tab.canvas.Nodes) != 3 || len(tab.canvas.Edges) != 2 {
		t.Fatalf("lost disjoint edit: %+v", tab.canvas)
	}
	if tab.committed.Nodes[1].X != 0 || len(tab.undo) != 0 {
		t.Fatal("base or undo could overwrite AI result")
	}
	r := remote.Clone()
	r.Revision++
	r.Nodes[1].X = 240
	p.receive(tab, r)
	if tab.recovery.remote == nil || tab.canvas.Nodes[1].X != 120 || tab.canvas.Revision != 3 {
		t.Fatal("overlap silently resolved")
	}
	local := base.Clone()
	local.Nodes = local.Nodes[1:]
	local.Nodes[0].Parent = ""
	local.Edges = nil
	if _, ok := mergeCanvas(base, local, remote); ok {
		t.Fatal("missing frame accepted")
	}
}

func TestCreativeRecoveryReopen(t *testing.T) {
	profile := t.TempDir()
	p, tab := fixture(t)
	p.profileDir = profile
	tab.canvas.Nodes[0].X = 103
	tab.checkpoint(tab.committed.Clone())
	if tab.autosave.file == nil {
		t.Fatal("no draft file allocated")
	}
	name := tab.autosave.file.name
	p.close() // close before the local debounce fires
	file := filepath.Join(profile, p.draftDir(), name)
	if info, err := os.Stat(file); err != nil || info.Mode().Perm()&0077 != 0 {
		t.Fatalf("snapshot not private: %v %v", info, err)
	}
	for _, change := range []func(*projectState){func(q *projectState) { q.project += "other" }, func(q *projectState) { q.node[0]++ }, func(q *projectState) { q.profileDir = t.TempDir() }} {
		q, _ := fixture(t)
		q.profileDir = profile
		change(q)
		if drafts, err := q.readLocal(); err != nil || len(drafts) != 0 {
			t.Fatal("leaked local draft outside original profile, node or project")
		}
	}
	q, _ := fixture(t)
	q.profileDir = profile
	q.tabs = nil
	q.active = nil
	q.current = nil
	posted := make(chan func(*ui.Context), 8)
	q.services.Post = func(fn func(*ui.Context)) bool { posted <- fn; return true }
	q.restoreDrafts()
	select {
	case fn := <-posted:
		fn(nil)
	case <-time.After(2 * time.Second):
		t.Fatal("restore did not complete")
	}
	restored := q.active
	if restored == nil || !restored.recovery.restored || restored.canvas.Nodes[0].X != 103 || !restored.dirty() || restored.committed.Nodes[0].X != 0 {
		t.Fatal("missing restored draft/base")
	}
	q.receive(restored, tab.committed.Clone())
	if restored.recovery.blocked() || !restored.dirty() || restored.autosave.timer == nil {
		t.Fatal("safe restore not scheduled for save")
	}
	q.reconcileList(nil)
	if !restored.recovery.deleted || restored.autosave.timer != nil || q.active == nil {
		t.Fatal("remote deletion lost or re-created draft")
	}
	q.closeTab(restored)
	q.apply(nil, q.dialog)
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("discard did not clear persisted draft")
	}
}

func TestCreativeRedoAndCleanDelete(t *testing.T) {
	p, tab := fixture(t)
	tab.removeNode("hero")
	tab.undoLast()
	if !tab.canRedo() || !tab.redoChange() || !tab.dirty() || len(tab.canvas.Nodes) != 1 {
		t.Fatal("redo did not restore edit")
	}
	tab.undoLast()
	tab.removeNode("cover")
	if tab.canRedo() || tab.redoChange() {
		t.Fatal("new edit did not invalidate redo")
	}
	tab.undoLast()
	p.reconcileList(nil)
	if p.active != nil || len(p.tabs) != 0 {
		t.Fatal("deleted remote still open")
	}
}

func TestCreativeDraftStorageRefusesSymlinks(t *testing.T) {
	p, tab := fixture(t)
	p.profileDir = t.TempDir()
	other := t.TempDir()
	if err := os.Symlink(other, filepath.Join(p.profileDir, "creative-space-drafts")); err != nil {
		t.Skip(err)
	}
	tab.canvas.Name = "Changed"
	p.flushLocal(tab)
	if !tab.autosave.localError {
		t.Fatal("accepted symlinked draft directory")
	}
	if files, err := os.ReadDir(other); err != nil || len(files) > 0 {
		t.Fatal("storage escaped profile")
	}
}

func TestCreativeRecoveryUndoAfterSend(t *testing.T) {
	p, tab := fixture(t)
	sent := tab.canvas.Clone()
	sent.Name = "Sent before undo"
	tab.autosave.inflight = &sent
	tab.recovery.restored = true
	ack := sent.Clone()
	ack.Revision++
	p.receive(tab, ack)
	if tab.canvas.Name != "Launch" || !tab.dirty() || tab.committed.Name != sent.Name || tab.canvas.Revision != ack.Revision {
		t.Fatal("late acknowledgement lost undo")
	}
}
