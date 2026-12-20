package desktop

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"path/filepath"
	"strings"
	"testing"
	"time"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/modules/creative-space/model"
	"github.com/sailry/sailry-harness/sdk/desktop/native"
	"github.com/sailry/sailry-harness/sdk/desktop/view"
)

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
		ui.Column().Style(st.Size(st.Fill)).Children(func() {
			ui.Box().Key("source").Style(st.Height(40), st.Width(st.Fill)).Drag(native.FileDrag{Source: source, Path: "audio/sound.mp3"})
			p.importArea(c, p, tab, func() {
				tab.editor.render(c, &tab.canvas, tab.selected, func(id string) { tab.selected = id }, func() {}, func(string) {})
			})
		})
	}, 800, 640, "en")
	t.Cleanup(v.Close)
	v.Frame()
	v.Frame()
	v.PressButton(ui.Point{X: 50, Y: 20}, 0, 1)
	v.MoveTo(ui.Point{X: 80, Y: 80})
	v.Frame()
	v.MoveTo(ui.Point{X: 400, Y: 340})
	v.Frame()
	v.ReleaseButton(ui.Point{X: 400, Y: 340}, 0)
	v.Frame()
	if len(tab.canvas.Nodes) != 3 || tab.canvas.Nodes[2].Kind != "audio" || tab.canvas.Nodes[2].Parent != "cover" || len(uploaded) != 0 {
		t.Fatalf("bad project drop: %+v", tab.canvas.Nodes)
	}
	var imageData bytes.Buffer
	if err := png.Encode(&imageData, image.NewRGBA(image.Rect(0, 0, 2, 3))); err != nil {
		t.Fatal(err)
	}
	v.ClickAt(ui.Point{X: 20, Y: 550})
	v.Frame()
	v.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, imageData.Bytes()))))
	v.KeyPress(ui.Cmd, ui.KeyV)
	v.Frame()
	finish()
	v.KeyRepeat(ui.Cmd, ui.KeyV)
	v.KeyRelease(ui.Cmd, ui.KeyV)
	v.Frame()
	if tab.importing {
		t.Fatal("a held paste shortcut started another import")
	}
	if len(uploaded) != 1 || uploaded[0].Source != "" || !bytes.Equal(uploaded[0].Data, imageData.Bytes()) || !strings.HasSuffix(uploaded[0].Path, ".png") || len(tab.canvas.Nodes) != 4 {
		t.Fatal("paste changed or lost the image")
	}
	// Neither the stale mouse position nor the viewport center lies inside
	// this frame. Only the actual FileDrop event can supply this target.
	tab.canvas.Nodes = append(tab.canvas.Nodes, model.Node{ID: "outside", Name: "Outside", Kind: "frame", X: 520, Y: -140, W: 520, H: 200})
	tab.selected = "cover"
	v.Frame()
	first, second := filepath.Join(t.TempDir(), "clip.mov"), filepath.Join(t.TempDir(), "notes.txt")
	if v.DropFiles(ui.Point{X: 40, Y: 10}, first) || !v.DropFiles(ui.Point{X: 740, Y: 120}, first, second) {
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
