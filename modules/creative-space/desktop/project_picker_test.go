package desktop

import (
	"context"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/protocol"
	"github.com/sailry/sailry-harness/sdk/desktop/view"
)

func pickerFixture(t *testing.T, read func(context.Context, protocol.CommandListDirectoryPayload) protocol.Directory) (*projectState, *canvasTab, func()) {
	t.Helper()
	p, tab, _ := importFixture(t)
	posts := make(chan func(*ui.Context), 8)
	p.services.Post = func(fn func(*ui.Context)) bool { posts <- fn; return true }
	p.services.PrepareOn = func(node protocol.NodeID, cmd protocol.Command) (protocol.Request, error) {
		if node != p.node || cmd.Kind != "list_directory" {
			t.Errorf("unexpected picker command: %s on %s", cmd.Kind, node)
		}
		return protocol.Request{Target: node, Command: cmd}, nil
	}
	p.services.ExecuteOn = func(ctx context.Context, node protocol.NodeID, r protocol.Request) (protocol.Output, error) {
		in := r.Command.Data.(protocol.CommandListDirectoryPayload)
		if node != p.node || in.Worktree != (protocol.WorktreeID{3}) {
			t.Errorf("did not target the project's main worktree: %+v", in)
		}
		page := read(ctx, in)
		return protocol.Output{Kind: "directory", Data: &page}, nil
	}
	return p, tab, func() {
		t.Helper()
		select {
		case fn := <-posts:
			fn(nil)
		case <-time.After(3 * time.Second):
			t.Fatal("no picker completion")
		}
	}
}

func TestProjectPickerBrowseSelectAndUpload(t *testing.T) {
	uitest.Parallel(t)
	p, tab, finish := pickerFixture(t, func(_ context.Context, in protocol.CommandListDirectoryPayload) protocol.Directory {
		switch in.Path {
		case "":
			return protocol.Directory{Entries: []protocol.FileEntry{
				{Name: "art", Kind: protocol.EntryKindDirectory}, {Name: "link", Kind: protocol.EntryKindSymlink},
				{Name: "../outside", Kind: protocol.EntryKindFile}, {Name: "nested/file", Kind: protocol.EntryKindFile},
				{Name: "device", Kind: protocol.EntryKindOther}, {Name: `C:\other`, Kind: protocol.EntryKindDirectory},
			}}
		case "art":
			page := protocol.Directory{Path: in.Path, Revision: "v1"}
			if in.After == nil {
				page.Entries = []protocol.FileEntry{{Name: "blue.png", Kind: protocol.EntryKindFile}}
				page.Truncated, page.Next = true, &protocol.DirectoryCursor{Revision: page.Revision, Name: "blue.png"}
			} else if in.After.Name == "blue.png" && in.After.Revision == page.Revision {
				page.Entries = []protocol.FileEntry{{Name: "音.mp3", Kind: protocol.EntryKindFile}}
			}
			return page
		}
		t.Errorf("unexpected path %q", in.Path)
		return protocol.Directory{}
	})
	catalog := i18n.New(Locales)
	dir := os.Getenv("SAILRY_UI_SHOTS")
	scale := uitest.Scale
	if dir != "" {
		scale = 1
	}
	v := uitest.New(func(c *ui.Context) {
		i18n.Bind(c, catalog)
		theme.Apply(c, "", theme.Light)
		ui.Row().Style(st.Size(st.Fill)).Children(func() {
			ui.Box().Style(st.Grow(1))
			ui.Column().Key("right").Style(st.Width(440), st.Height(st.Fill)).Children(func() { p.renderPanel(c) })
		})
	}, 1100, 720, scale, "en", uitest.Quiet)
	t.Cleanup(v.Close)
	settle := func() { v.Frame(); v.Advance(time.Second); v.Frame() }
	press := func(name string) {
		t.Helper()
		b, ok := v.AccessByRole(ui.RoleButton, name)
		if !ok || b.Disabled {
			t.Fatalf("missing or disabled %s: %q", name, v.Texts())
		}
		v.ClickAt(ui.Point{X: b.Bounds.X + b.Bounds.W/2, Y: b.Bounds.Y + b.Bounds.H/2})
		settle()
	}
	double := func(name string) {
		t.Helper()
		r, ok := v.Find(name)
		if !ok {
			t.Fatalf("missing %s: %q", name, v.Texts())
		}
		for i := range 2 {
			v.PressButton(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}, 0, i+1)
			v.ReleaseButton(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2}, 0)
		}
		settle()
	}
	settle()
	// No native picker or transfer service is needed for the primary action.
	press("Import files")
	finish()
	settle()
	v.Key(ui.Cmd, ui.KeyL)
	v.Key(ui.Cmd|ui.Shift, ui.KeyG)
	settle()
	for _, el := range v.AccessAll() {
		switch el.Name {
		case "Enter path", "New folder", "Home", "Upload", "link", "device", "../outside", "nested/file", `C:\other`:
			t.Fatalf("unexpected project picker control: %s", el.Name)
		}
	}
	if reads := v.Untracked(); len(reads) > 0 {
		t.Fatalf("untracked picker or canvas controls: %v", reads)
	}
	if p.picker == nil || tab.dirty() {
		t.Fatal("opening the picker changed the draft")
	}
	double("art")
	finish()
	settle()
	v.Key(ui.Cmd, ui.KeyA)
	settle()
	if dir != "" {
		f, err := os.Create(filepath.Join(dir, "picker.png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, v.Image()); err != nil {
			t.Fatal(err)
		}
	}
	press("Add")
	if p.picker != nil || len(tab.canvas.Nodes) != 4 || len(tab.undo) != 1 {
		t.Fatalf("selection was not a single edit: %+v", tab.canvas.Nodes)
	}
	a, b := tab.canvas.Nodes[2], tab.canvas.Nodes[3]
	if a.Path != "art/blue.png" || b.Path != "art/音.mp3" || a.Kind != "image" || b.Kind != "audio" || a.Parent != "cover" || b.Parent != "cover" {
		t.Fatalf("unexpected project references: %+v %+v", a, b)
	}
	tab.undoLast()
	press("Import files")
	finish()
	settle()
	double("art")
	finish()
	settle()
	double("blue.png")
	if p.picker != nil || len(tab.canvas.Nodes) != 3 || tab.canvas.Nodes[2].Path != "art/blue.png" {
		t.Fatal("double-click did not place the selected file directly")
	}
	tab.undoLast()
	press("Import files")
	finish()
	settle()
	v.Key(0, ui.KeyEscape)
	settle()
	if p.picker != nil || tab.dirty() {
		t.Fatal("Escape left the picker open or changed the canvas")
	}
	source := filepath.Join(t.TempDir(), "external.png")
	p.services.PickFiles = func(context.Context) ([]string, error) { return []string{source}, nil }
	var upload view.FileImport
	p.services.ImportFile = func(_ context.Context, _ protocol.NodeID, in view.FileImport) error { upload = in; return nil }
	press("Import files")
	finish()
	settle()
	press("Upload")
	finish()
	if p.picker != nil || tab.importing || upload.Source != source || !strings.HasPrefix(upload.Path, importDirectory+"/") || len(tab.canvas.Nodes) != 3 || tab.canvas.Nodes[2].Path != upload.Path {
		t.Fatalf("secondary upload did not use the existing import: %+v", upload)
	}
}

func TestProjectPickerRejectsInconsistentPages(t *testing.T) {
	for _, bad := range []protocol.Directory{
		{Path: "other", Revision: "v1"},
		{Path: "art", Revision: "v2"},
		{Path: "art", Revision: "v1", Truncated: true},
		{Path: "art", Revision: "v1", Entries: []protocol.FileEntry{{Name: "a.png", Kind: protocol.EntryKindDirectory}}},
	} {
		p, _, _ := pickerFixture(t, func(_ context.Context, in protocol.CommandListDirectoryPayload) protocol.Directory {
			if in.After == nil {
				return protocol.Directory{Path: "art", Revision: "v1", Truncated: true, Next: &protocol.DirectoryCursor{Revision: "v1", Name: "a.png"},
					Entries: []protocol.FileEntry{{Name: "a.png", Kind: protocol.EntryKindFile}}}
			}
			return bad
		})
		q := projectPicker{ctx: p.ctx, key: p.scope, tree: importTree(p.ctx, p.services, p.scope)}
		if listing, problem := q.list(p.services, "/art"); problem == "" || len(listing.Entries) > 0 {
			t.Fatalf("mixed inconsistent directory pages: %+v", bad)
		}
	}
}

func TestProjectPickerCancelAndScope(t *testing.T) {
	started, stopped := make(chan struct{}), make(chan struct{})
	p, tab, _ := pickerFixture(t, func(ctx context.Context, _ protocol.CommandListDirectoryPayload) protocol.Directory {
		close(started)
		<-ctx.Done()
		close(stopped)
		return protocol.Directory{}
	})
	p.openProjectPicker(nil, tab)
	q := p.picker
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("no read started")
	}
	for _, dir := range []string{"../outside", "//host", "/..", "/../outside", "/art//sub", "/C:/other", `/art\sub`} {
		if _, problem := q.list(p.services, dir); problem == "" {
			t.Fatalf("accepted unsafe directory %q", dir)
		}
	}
	if q.add(p, []string{"/valid.png", "/../outside"}) || tab.dirty() {
		t.Fatal("partially applied an invalid selection")
	}
	p.active = &canvasTab{}
	if q.add(p, []string{"/valid.png"}) || tab.dirty() {
		t.Fatal("imported after switching canvases")
	}
	p.active = tab
	snapshot, _ := p.services.Snapshot(p.node)
	snapshot.Worktrees[1].ID = protocol.WorktreeID{9}
	p.renderProjectPicker(nil)
	if p.picker != nil || q.add(p, []string{"/valid.png"}) || tab.dirty() {
		t.Fatal("accepted a stale worktree selection")
	}
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Fatal("scope change did not cancel the read")
	}
}
