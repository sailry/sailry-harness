package desktop

import (
	"strings"
	"testing"

	st "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/sdk/desktop/native"
)

func TestCreativeWorkspaceUI(t *testing.T) {
	uitest.Parallel(t)
	var a native.Assembly
	Register(&a)
	if len(a.WorkspacePages) != 1 || a.WorkspacePages[0].Page != PageID || a.WorkspacePages[0].BindWindow == nil {
		t.Fatal("page not registered")
	}
	catalog := i18n.New(a.Locales...)
	for _, language := range i18n.Languages {
		if _, err := Locales.ReadFile("locales/" + language + ".yml"); err != nil {
			t.Fatal(err)
		}
	}
	p, tab := fixture(t)
	tt := uitest.New(func(c *ui.Context) {
		i18n.Bind(c, catalog)
		theme.Apply(c, "", theme.Light)
		s := p.slots()
		ui.Row().Style(st.Size(st.Fill)).Children(func() {
			ui.Column().Key("main").Style(st.Grow(1), st.MinWidth(0), st.Height(st.Fill)).Children(func() {
				ui.Row().Key("header").Style(st.Width(st.Fill), st.Height(44)).Children(func() { s.Tabs(c); s.Header(c) })
				p.render(c)
			})
			ui.Column().Key("details").Style(st.Width(280), st.Height(st.Fill)).Children(func() {
				ui.Row().Key("list").Style(st.Width(st.Fill), st.Height(44)).Children(func() { s.DetailsHeader(c) })
				s.Details(c)
			})
		})
	}, 1060, 720, 1, "en", ui.TesterOptions{})
	t.Cleanup(tt.Close)
	tt.Frame()
	if !tt.HasText("Canvases") || !tt.HasText("Launch") || !tt.HasText("2") {
		t.Fatal("missing sidebar or tab")
	}
	tt.Frame()
	before := len(tt.Remakes())
	for i := range 8 {
		p.listing = i%2 == 0
		p.publish()
		tt.Frame()
	}
	for _, r := range tt.Remakes()[before:] {
		if r.Remade() && strings.Contains(r.At, "/creative-space/desktop/") {
			t.Fatalf("background refresh replaced workspace nodes: %+v", r)
		}
	}
	if reads := tt.Untracked(); len(reads) > 0 {
		t.Fatalf("untracked workspace controls: %v", reads)
	}
	if p.slots().HeaderKey == "" {
		t.Fatal("workspace header is not retained")
	}
	tab.canvas.Nodes[1].Name = "Edited hero"
	p.publish()
	tt.Frame()
	if !tt.HasText("Edited hero") {
		t.Fatal("editor missed changed card", tt.Texts())
	}
	tab.canvas.Nodes[1].Name = "Hero"
	p.publish()
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	click("Text")
	if p.dialog != nil || tab.inline == nil || tab.inline.node.Parent != "cover" {
		t.Fatal("missing frame-aware inline editor")
	}
	tt.Frame()
	tt.Type("Scene 1")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if tab.inline != nil || len(tab.canvas.Nodes) != 3 || tab.canvas.Nodes[2].Text != "Scene 1" || tab.canvas.Nodes[2].Name != "Scene 1" {
		t.Fatalf("input did not commit: %+v %+v", tab.inline, tab.canvas)
	}
	if len(tab.canvas.Nodes) != 3 || !tab.dirty() || tab.selected != tab.canvas.Nodes[2].ID {
		t.Fatalf("add: %+v", tab.canvas)
	}
	click("Undo")
	if tab.dirty() || len(tab.canvas.Nodes) != 2 {
		t.Fatal("undo did not restore clean tab")
	}
	click("Redo")
	if !tab.dirty() || len(tab.canvas.Nodes) != 3 {
		t.Fatal("redo did not restore added card")
	}
	remote := tab.committed.Clone()
	remote.Revision++
	tab.recovery.remote = &remote
	p.publish()
	tt.Frame()
	click("Save a copy")
	if p.dialog == nil || p.dialog.action != "copy" || p.dialog.name != tab.canvas.Name {
		t.Fatal("missing recovery copy form")
	}
	click("Cancel")
	if p.dialog != nil || !tab.dirty() || tab.recovery.remote == nil {
		t.Fatal("cancel discarded conflicted draft")
	}
}
