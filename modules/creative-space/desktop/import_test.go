package desktop

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
	"github.com/sailry/sailry-harness/sdk/desktop/native"
	"github.com/sailry/sailry-harness/sdk/desktop/view"
)

func importFixture(t *testing.T) (*projectState, *canvasTab, *native.Project) {
	t.Helper()
	p, tab := fixture(t)
	tab.owner = nil // Test edits independently of autosave.
	project, err := protocol.ParseProjectID(p.project)
	if err != nil {
		t.Fatal(err)
	}
	tree := protocol.WorktreeID{3}
	snap := &protocol.Snapshot{Node: p.node, Worktrees: []protocol.Worktree{
		{ID: protocol.WorktreeID{2}, Project: &project},
		{ID: tree, Project: &project, Main: true},
	}}
	p.services.Snapshot = func(id protocol.NodeID) (*protocol.Snapshot, bool) { return snap, id == snap.Node }
	return p, tab, &native.Project{ID: tree.String(), FileDirectory: native.FileDirectoryHost{Node: p.node}}
}

func TestImportTreeReferenceScope(t *testing.T) {
	p, tab, source := importFixture(t)
	wrongNode := &native.Project{ID: source.ID, FileDirectory: native.FileDirectoryHost{Node: protocol.NodeID{6}}}
	checkout := &native.Project{ID: (protocol.WorktreeID{2}).String(), FileDirectory: source.FileDirectory}
	at := importAt(tab, 80, 70)
	for _, d := range []native.FileDrag{
		{Path: "art.png"}, {Source: wrongNode, Path: "art.png"}, {Source: checkout, Path: "art.png"},
		{Source: source, Path: "art", Directory: true}, {Source: source, Path: "../art.png"}, {Source: source, Path: "/external"},
	} {
		if p.importReference(tab, at, d) || tab.dirty() {
			t.Fatal("accepted an invalid tree reference")
		}
	}
	if !p.importReference(tab, at, native.FileDrag{Source: source, Path: "art/云.GLB"}) {
		t.Fatal("rejected the project's main tree")
	}
	n := tab.canvas.Nodes[2]
	if n.Kind != "model" || n.Path != "art/云.GLB" || n.Parent != "cover" || n.Name != "云.GLB" || n.ID != tab.selected {
		t.Fatalf("unexpected node: %+v", n)
	}
	tab.undoLast()
	if tab.dirty() {
		t.Fatal("undo left a changed frame")
	}
	tab.removeNode("cover")
	if !tab.addImports(at, []importedFile{{"late.png", "late.png"}}) || tab.canvas.Nodes[1].Parent != "" {
		t.Fatal("a removed target frame lost the file or was restored")
	}
}

func TestImportPickerAndPartialFailure(t *testing.T) {
	p, tab, _ := importFixture(t)
	one, two := filepath.Join(t.TempDir(), "shot.png"), filepath.Join(t.TempDir(), "shot.png")
	p.services.PickFiles = func(context.Context) ([]string, error) {
		return []string{one, filepath.Join(filepath.Dir(one), "bad.bin"), two, "../unapproved"}, nil
	}
	var calls int
	p.services.ImportFile = func(_ context.Context, node protocol.NodeID, in view.FileImport) error {
		calls++
		if node != p.node || in.Worktree != (protocol.WorktreeID{3}) || !strings.HasPrefix(in.Path, importDirectory+"/") || !model.ValidPath(in.Path) || in.Data != nil {
			t.Fatalf("wrong target: %+v", in)
		}
		if in.Source != one && in.Source != two {
			return errors.New("rejected")
		}
		return nil
	}
	files, complete := importFiles(p.ctx, p.services, p.scope, importInput{})
	if complete || calls != 3 || len(files) != 2 || files[0].path == files[1].path {
		t.Fatalf("unexpected partial result: %+v", files)
	}
	if !tab.addImports(importCenter(tab), files) || len(tab.undo) != 1 {
		t.Fatal("missing batch checkpoint")
	}
	a, b := tab.canvas.Nodes[2], tab.canvas.Nodes[3]
	if a.Name != "shot.png" || b.Name != a.Name || a.Kind != "image" || a.Parent != "cover" || a.X == b.X && a.Y == b.Y {
		t.Fatalf("bad placement: %+v %+v", a, b)
	}
	tab.undoLast()
	if tab.dirty() {
		t.Fatal("batch undo did not restore draft")
	}
	p.services.PickFiles = func(context.Context) ([]string, error) { return nil, nil }
	if files, complete := importFiles(p.ctx, p.services, p.scope, importInput{}); !complete || len(files) != 0 || calls != 3 {
		t.Fatal("cancel was not a no-op")
	}
	p.services.Snapshot = func(protocol.NodeID) (*protocol.Snapshot, bool) {
		return &protocol.Snapshot{Node: protocol.NodeID{7}}, true
	}
	if _, complete := importFiles(p.ctx, p.services, p.scope, importInput{paths: []string{one}}); complete || calls != 3 {
		t.Fatal("accepted different Node")
	}
}

func TestImportBatchAnchorsAndWraps(t *testing.T) {
	_, tab, _ := importFixture(t)
	tab.canvas.Nodes[0].W = 900
	tab.committed = tab.canvas.Clone()
	at := importAt(tab, 420, 165)
	files := []importedFile{{"a", "a.png"}, {"b", "b.png"}, {"c", "c.jpg"}, {"d", "d.webp"}}
	if !tab.addImports(at, files) {
		t.Fatal("batch rejected")
	}
	cards := tab.canvas.Nodes[2:]
	if len(tab.editor.selected) != len(cards) || tab.editor.selected["cover"] {
		t.Fatal("imported batch was not selected together")
	}
	if cards[0].X+cards[0].W/2 != at.x || cards[0].Y+cards[0].H/2 != at.y || cards[1].Y != cards[0].Y || cards[2].X != cards[0].X || cards[2].Y <= cards[1].Y {
		t.Fatal("batch did not wrap at the frame edge", cards)
	}
	if !tab.addImports(at, files[:2]) {
		t.Fatal("repeated drop rejected")
	}
	for i, a := range tab.canvas.Nodes[1:] {
		if a.Parent != "cover" {
			t.Fatal("wrong frame", a)
		}
		for _, b := range tab.canvas.Nodes[i+2:] {
			if a.X < b.X+b.W && a.X+a.W > b.X && a.Y < b.Y+b.H && a.Y+a.H > b.Y {
				t.Fatal("overlap", a, b)
			}
		}
	}
	tab.undoLast()
	tab.undoLast()
	if tab.dirty() {
		t.Fatal("batch was not one undo step")
	}
}

func TestImportAreaTreeDropPasteAndExternalFiles(t *testing.T) {
	p, tab, source := importFixture(t)
	var uploaded []view.FileImport
	p.services.ImportFile = func(_ context.Context, _ protocol.NodeID, in view.FileImport) error {
		uploaded = append(uploaded, in)
		return nil
	}
	posts := make(chan func(*ui.Context), 2)
	p.services.Post = func(fn func(*ui.Context)) bool { posts <- fn; return true }
	finish := func() {
		t.Helper()
		if !tab.importing {
			t.Fatal("import did not start")
		}
		select {
		case fn := <-posts:
			fn(nil)
		case <-time.After(3 * time.Second):
			t.Fatal("no import completion")
		}
		if tab.importing {
			t.Fatal("busy after completion")
		}
	}
	v := uitest.Fast(func(c *ui.Context) {
		ui.Column(c).Fill().Children(func() {
			ui.Box(c.Key("source")).Height(40).FillWidth().Drag(native.FileDrag{Source: source, Path: "audio/sound.mp3"})
			p.importArea(c, p, tab, func() {
				tab.editor.render(c.Key(tab), &tab.canvas, tab.selected, func(id string) { tab.selected = id }, func() {}, func(string) {})
			})
		})
	}, 800, 640, "en")
	v.Frame()
	v.Frame()
	v.Press(50, 20)
	v.Move(80, 80)
	v.Frame()
	v.Move(400, 340)
	v.Frame()
	v.Release(400, 340)
	v.Frame()
	if len(tab.canvas.Nodes) != 3 || tab.canvas.Nodes[2].Kind != "audio" || tab.canvas.Nodes[2].Parent != "cover" || len(uploaded) != 0 {
		t.Fatalf("bad project drop: %+v", tab.canvas.Nodes)
	}
	var imageData bytes.Buffer
	if err := png.Encode(&imageData, image.NewRGBA(image.Rect(0, 0, 2, 3))); err != nil {
		t.Fatal(err)
	}
	v.ClickAt(20, 550)
	v.Frame()
	v.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, imageData.Bytes()))))
	v.Key(ui.Cmd, ui.KeyV)
	v.Frame()
	finish()
	if len(uploaded) != 1 || uploaded[0].Source != "" || !bytes.Equal(uploaded[0].Data, imageData.Bytes()) || !strings.HasSuffix(uploaded[0].Path, ".png") || len(tab.canvas.Nodes) != 4 {
		t.Fatal("paste changed or lost the image")
	}
	// Neither the stale mouse position nor the viewport center lies inside
	// this frame. Only the actual FileDrop event can supply this target.
	tab.canvas.Nodes = append(tab.canvas.Nodes, model.Node{ID: "outside", Name: "Outside", Kind: "frame", X: 520, Y: -140, W: 520, H: 200})
	tab.selected = "cover"
	v.Frame()
	first, second := filepath.Join(t.TempDir(), "clip.mov"), filepath.Join(t.TempDir(), "notes.txt")
	if v.DropFiles(40, 10, first) || !v.DropFiles(740, 120, first, second) {
		t.Fatal("drop target not confined to canvas")
	}
	v.Frame()
	p.closeTab(tab)
	if p.dialog != nil || p.active != tab {
		t.Fatal("close while importing")
	}
	p.active = &canvasTab{}
	tab.canvas.Name = "Concurrent edit"
	finish()
	if len(uploaded) != 3 || len(tab.canvas.Nodes) != 7 || tab.canvas.Nodes[5].Kind != "video" || tab.canvas.Name != "Concurrent edit" || len(p.active.canvas.Nodes) != 0 {
		t.Fatal("completion replaced concurrent edits or switched tabs")
	}
	if tab.canvas.Nodes[5].Parent != "outside" || tab.canvas.Nodes[6].Parent != "outside" {
		t.Fatal("OS drop used stale pointer instead of the drop point", tab.canvas.Nodes[5:])
	}
}
