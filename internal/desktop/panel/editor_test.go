package panel

import (
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/richtext"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/markdown"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/node/logging"
)

func TestEditorUnmappedSelectionRecordsFailure(t *testing.T) {
	stop, err := logging.Install(filepath.Join(t.TempDir(), "profile"), "desktop")
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	var records []logging.Fields
	logging.SetReport(func(level slog.Level, fields logging.Fields) {
		if level != slog.LevelError {
			t.Errorf("level = %v", level)
		}
		records = append(records, fields)
	})
	defer logging.SetReport(nil)
	const path, draft = "private.md", "confidential draft"
	pr := editorFixture(path, "original")
	pr.FileChanged(path, draft)
	item := pr.Files.item(path)
	state := item.documentState()
	state.rich, state.richSafe = richtext.NewDocument(richtext.ParseMarkdown("other text")), true
	tester := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		ui.Button("Insert link").OnClick(func() { pr.editorSourceAction(c, path, "link", "private-link") })
		kit.ToastHost(c)
	}, 800, 600)
	defer tester.Close()
	defer uitest.CheckSignals(t, tester)
	tester.SetLocale("en")
	tester.Frame()
	if err := tester.Click("Insert link"); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if got, dirty := pr.FileDraft(path); !dirty || got != draft || item.source != 1 || state.pending != nil || !tester.HasText(i18n.In("en", "workspace_action_failed")) {
		t.Fatalf("unmapped selection: draft %q, dirty %v, source %d, texts %q", got, dirty, item.source, tester.Texts())
	}
	if len(records) != 1 || records[0]["operation"] != "edit_markdown_source" || records[0]["stage"] != "map_selection" || logging.Remote(records[0])["reason_code"] != "selection_unmapped" {
		t.Fatalf("failure records = %v", records)
	}
}

func TestNotebookPreviewSharesReadAcrossHosts(t *testing.T) {
	const path = "note.ipynb"
	pr := editorFixture(path, "{}\n")
	var reads int
	pr.Actions.ReadNotebook = func(name string, offset uint64) {
		if name != path || offset != 0 {
			t.Fatalf("unexpected notebook read %s at %d", name, offset)
		}
		reads++
		pr.SetEditorNotebook(path, &viewmodel.EditorNotebook{Path: path, Loading: true})
	}
	tt := ui.NewTester(func() {
		c := ui.Current()
		i18n.Bind(c, nil)
		theme.Apply(c, "", theme.System)
		ui.Row().Style(style.Size(style.Fill)).Children(func() {
			for _, own := range []bool{true, false} {
				ui.Column().Key(own).Style(style.Grow(1), style.MinWidth(0)).Children(func() {
					pr.liveFileEditor(c, path, own)
				})
			}
		})
	}, 1000, 700)
	defer tt.Close()
	tt.Frame()
	pr.SetEditorNotebook(path, &viewmodel.EditorNotebook{Path: path, Cells: []viewmodel.EditorNotebookCell{{Kind: "markdown", Source: "First cell"}}})
	tt.Frame()
	tt.SetLocale("zh-CN")
	tt.Frame()
	if reads != 1 || !tt.HasExactText(i18n.In("zh-CN", "notebook_cell", "number", 1)) {
		t.Fatalf("translated notebook: %d reads, %q", reads, tt.Texts())
	}
	tt.SetDark(true)
	tt.Frame()
	if reads != 1 || !tt.HasText("First cell") {
		t.Fatalf("shared notebook after theme change: %d reads, %q", reads, tt.Texts())
	}
	pr.ResetEditorNotebook(path)
	tt.Frame()
	if page := pr.EditorNotebook(path); reads != 2 || page == nil || !page.Loading {
		t.Fatalf("reset did not start exactly one new read: %d, %+v", reads, page)
	}
	pr.SetEditorNotebook(path, &viewmodel.EditorNotebook{Path: path})
	pr.FileChanged(path, `{"cells":[]}`)
	tt.Frame()
	if reads != 3 || pr.Files.item(path).documentState().notebookDraft != "{\"cells\":[]}\n" {
		t.Fatalf("changed draft was not requested exactly once with its line ending: %d", reads)
	}
	uitest.CheckSignals(t, tt)
}

func TestEditorContracts(t *testing.T) {
	t.Run("live page and closing panel share a file", func(t *testing.T) {
		for _, fixture := range []struct{ path, source string }{
			{"note.txt", "source text"}, {"note.md", "# Native rich"}, {"table.md", "| a | b |\n| - | - |\n| c | d |"}, {"note.ipynb", `{"nbformat":4,"metadata":{},"cells":[]}`},
		} {
			for _, ownedFirst := range []bool{true, false} {
				pr := editorFixture(fixture.path, fixture.source)
				item := pr.Files.item(fixture.path)
				if strings.HasSuffix(fixture.path, ".ipynb") {
					pr.SetEditorNotebook(fixture.path, &viewmodel.EditorNotebook{Path: fixture.path, Cells: []viewmodel.EditorNotebookCell{{Kind: "code", Source: "print(1)"}}})
				}
				var pending, owner *editor.State
				if fixture.path == "note.txt" {
					item.documentState().pending = func(native *editor.State) { pending = native }
				}
				tester := ui.NewTester(func() {
					c := ui.Current()
					theme.Apply(c, "", theme.Light)
					ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
						render := func(own bool) {
							ui.Column().Key(own).Style(style.Grow(1), style.MinWidth(0), style.Height(style.Fill)).Children(func() { pr.liveFileEditor(c, fixture.path, own) })
							if own {
								owner = item.editor
							}
						}
						render(ownedFirst)
						render(!ownedFirst)
					})
				}, 1000, 700)
				tester.SetLocale("en")
				tester.Frame()
				tester.Frame()
				if fixture.path == "note.txt" && (pending == nil || pending != owner || item.editor != owner) {
					t.Fatalf("closing host stole the native source editor or pending action: ownedFirst=%v pending=%p owner=%p bound=%p", ownedFirst, pending, owner, item.editor)
				}
			}
		}
	})
	t.Run("rich selection follows original source spans", func(t *testing.T) {
		for _, fixture := range []struct{ source, before, sourceBefore string }{
			{"# Head\n\nA &amp; B \\*界\\* **bold**", "Head\nA &", "# Head\n\nA &amp;"},
			{"# Head\n\nA &amp; B \\*界\\* **bold**", "Head\nA & B *界", "# Head\n\nA &amp; B \\*界"},
			{"before\n\n```\nλ🙂\n```\n\nafter", "before\nλ", "before\n\n```\nλ"},
			{"- one\n  - two\n- three", "one\ntw", "- one\n  - tw"},
			{"`a &amp; λ` tail", "a &amp; λ", "`a &amp; λ"},
		} {
			document := richtext.NewDocument(richtext.ParseMarkdown(fixture.source))
			at := utf8.RuneCountInString(fixture.before)
			document.SetSelection(at, at)
			mapped, selected, ok := richSourceSelection(fixture.source, document)
			if !ok || mapped != fixture.source || selected.Anchor != len(fixture.sourceBefore) || selected.Head != len(fixture.sourceBefore) {
				t.Fatalf("source caret lost: source=%q mapped=%q selection=%+v ok=%v", fixture.source, mapped, selected, ok)
			}
		}
		source := "## Heading\n\nstart **界🙂** and \\*x\\* end"
		document := richtext.NewDocument(richtext.ParseMarkdown(source))
		start := utf8.RuneCountInString("Heading\nstart ")
		document.SetSelection(start+2, start)
		mapped, selected, ok := richSourceSelection(source, document)
		if !ok || mapped != source || selected.Anchor != strings.Index(source, "🙂")+len("🙂") || selected.Head != strings.Index(source, "界") {
			t.Fatalf("backward Unicode selection lost: %q %+v %v", mapped, selected, ok)
		}

		source = "# Keep\n\nleft &fjlig; right"
		document = richtext.NewDocument(richtext.ParseMarkdown(source))
		at := utf8.RuneCountInString("Keep\nleft f")
		document.SetSelection(at, at)
		mapped, selected, ok = richSourceSelection(source, document)
		if !ok || mapped != "# Keep\n\nleft fj right" || selected.Head != len("# Keep\n\nleft f") || richtext.ParseMarkdown(mapped).String() != document.Text().String() {
			t.Fatalf("entity interior did not expand at its caret: %q %+v %v", mapped, selected, ok)
		}

		pr := editorFixture("note.md", "A &amp; B")
		item := pr.Files.item("note.md")
		state := item.documentState()
		state.rich = richtext.NewDocument(richtext.ParseMarkdown(item.draft))
		state.richSafe = true
		state.rich.SetSelection(3, 3)
		pr.editorSourceAction(nil, "note.md", "insert:rule", "")
		native := &editor.State{Buffer: editor.NewBuffer(item.draft)}
		if state.pending == nil {
			t.Fatal("source insertion did not retain its native caret")
		}
		state.pending(native)
		if got, _ := pr.FileDraft("note.md"); got != "A &amp;\n\n---\n\n B" {
			t.Fatalf("first source insertion used an old source caret: %q", got)
		}
	})
	t.Run("markdown preservation", func(t *testing.T) {
		for _, source := range []string{"# Heading\n\n**bold** and *italic*", "- [ ] task\n- [x] done", "```\ncode\n```"} {
			if !richMarkdownSafe(source) {
				t.Fatalf("supported document rejected: %q", source)
			}
		}
		for _, source := range []string{"| a | b |\n| - | - |\n| c | d |", "```go\npackage main\n```", "<div>content</div>", "# Title\n\n~~~\nhello\n~~~\n\n~~~\nsecond\n~~~", "    hello\n\n~~~\nsecond\n~~~", "word[^note]\n\n[^note]: definition", "3. third", "first\nsecond", "![image](a.png)", "[link](https://example.com \"title\")"} {
			if richMarkdownSafe(source) {
				t.Fatalf("lossy codec admitted: %q", source)
			}
		}
		original := "#   Title\n\nplain **bold**"
		pr := editorFixture("note.md", original)
		item := pr.Files.item("note.md")
		state := item.documentState()
		state.rich = richtext.NewDocument(richtext.ParseMarkdown(original))
		state.richOriginal, state.richCanonical = original, state.rich.Text().Markdown()
		state.richVersion = state.rich.Version()
		state.rich.InsertText("!")
		pr.syncRichDraft("note.md")
		if _, dirty := pr.FileDraft("note.md"); !dirty {
			t.Fatal("native edit lost dirty state")
		}
		state.rich.Undo()
		pr.syncRichDraft("note.md")
		if got, dirty := pr.FileDraft("note.md"); got != original || dirty {
			t.Fatalf("undo failed to restore exact source: %q dirty=%v", got, dirty)
		}
	})
	t.Run("source formatting keeps unrelated bytes", func(t *testing.T) {
		source := "<div>Keep</div>\n\nhello world\n\n```go\npackage main\n```"
		start := strings.Index(source, "world")
		for _, image := range [][3]string{
			{"a.png", "", "![](a.png)"},
			{" shots/first run.png ", " The [first] run ", `![The \[first\] run](<shots/first run.png>)`},
			{"https://example.com/a(1).png", "one\ntwo", "![one two](<https://example.com/a(1).png>)"},
		} {
			if got := markdownImage(image[0], image[1]); got != image[2] {
				t.Errorf("image %q, %q = %q, want %q", image[0], image[1], got, image[2])
			}
		}
		if got, _ := editMarkdownSource("before", editor.Selection{Anchor: 6, Head: 6}, "insert:image", markdownImage("a.png", "Alt")); got != "before\n\n![Alt](a.png)" {
			t.Errorf("image insertion = %q", got)
		}
		// The toolbar asks for an image's address and alt text, and for a
		// link's address, under their own names.
		asked := editorFixture("note.md", "before")
		for action, fields := range map[string][]string{"insert:image": {"content_image_address", "content_image_alt"}, "link": {"content_link_address"}} {
			asked.runEditorAction(nil, "note.md", action)
			if !asked.prompt.open || !slices.Equal(asked.prompt.labels, fields) {
				t.Errorf("%s asks %v, want %v", action, asked.prompt.labels, fields)
			}
			asked.prompt = prompt{}
		}
		got, selection := editMarkdownSource(source, editor.Selection{Anchor: start, Head: start + 5}, "bold", "")
		if got != strings.Replace(source, "world", "**world**", 1) || got[selection.Start():selection.End()] != "world" {
			t.Fatalf("format changed unrelated source: %q %+v", got, selection)
		}
		restored, _ := editMarkdownSource(got, selection, "bold", "")
		if restored != source {
			t.Fatal("toggle did not restore source")
		}
		body := "before\n- first\n- second\nafter"
		got, _ = editMarkdownSource(body, editor.Selection{Anchor: 7, Head: 24}, "block:heading2", "")
		if got != "before\n## first\n## second\nafter" {
			t.Fatalf("block selection leaked outside its lines: %q", got)
		}
		for _, kind := range []string{"table", "image", "rule", "code", "mermaid", "math", "chart", "html"} {
			if markdownInsertion(kind, "https://example.com/image.png") == "" {
				t.Fatalf("empty insertion: %s", kind)
			}
		}
	})
	t.Run("overflow preserves every control", func(t *testing.T) {
		groups := [][]editorControl{{{action: "a"}, {action: "b"}}, {{action: "c"}}}
		for _, test := range []struct {
			room            float32
			visible, hidden string
		}{{-1, "abc", ""}, {116, "abc", ""}, {115, "ab", "c"}, {64, "", "abc"}, {0, "", "abc"}} {
			visible, hidden := fitEditorControls(groups, test.room)
			flatten := func(groups [][]editorControl) string {
				var b strings.Builder
				for _, group := range groups {
					for _, item := range group {
						b.WriteString(item.action)
					}
				}
				return b.String()
			}
			if flatten(visible) != test.visible || flatten(hidden) != test.hidden {
				t.Fatalf("room %v split %q / %q", test.room, flatten(visible), flatten(hidden))
			}
		}
	})
	t.Run("save conflict choices settle the draft", func(t *testing.T) {
		pr := editorFixture("note.txt", "base\n")
		pr.FileChanged("note.txt", "draft")
		pr.SetFileChanged("note.txt", true)
		closed := 0
		pr.requestEditorClose("note.txt", func() { closed++ })
		overwrote, reloaded := 0, 0
		ask := func() {
			pr.FileConflict("note.txt", func(*ui.Context) { overwrote++ }, func(*ui.Context) {
				reloaded++
				pr.DropFileDraft("note.txt")
				pr.SetFileChanged("note.txt", false)
			})
		}
		tester := ui.NewTester(func() {
			c := ui.Current()
			theme.Apply(c, "", theme.Light)
			ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
				pr.liveFileEditor(c, "note.txt", true)
				pr.ActionDialog(c)
			})
		}, 1000, 700)
		tester.SetLocale("en")
		ask()
		tester.Frame()
		tester.Frame()
		if pr.closing != nil || closed != 0 {
			t.Fatal("a refused save left its close request open or closed the draft")
		}
		if !tester.HasText(en("files_changed_on_disk")) || !tester.HasText(en("files_conflict_description")) {
			t.Fatalf("no conflict choices: %q", tester.Texts())
		}
		for _, step := range []struct {
			choice              string
			overwrote, reloaded int
			dirty               bool
		}{{"files_keep_editing", 0, 0, true}, {"files_overwrite", 1, 0, true}, {"files_reload", 1, 1, false}} {
			ask()
			tester.Frame()
			if err := tester.Click(en(step.choice)); err != nil {
				t.Fatal(err)
			}
			tester.Frame()
			tester.Frame()
			if _, dirty := pr.FileDraft("note.txt"); overwrote != step.overwrote || reloaded != step.reloaded || dirty != step.dirty || pr.conflict != nil {
				t.Fatalf("%s: overwrote %d, reloaded %d, dirty %v, open %v", step.choice, overwrote, reloaded, dirty, pr.conflict != nil)
			}
		}
		if draft, _ := pr.FileDraft("note.txt"); draft != "base\n" || pr.Files.item("note.txt").documentState().changed {
			t.Fatalf("reload left the draft %q or the mark", draft)
		}
		// A file whose content is not known offers no overwrite.
		pr.FileChanged("note.txt", "again")
		pr.FileConflict("note.txt", nil, func(*ui.Context) {})
		tester.Frame()
		_ = tester.Click(en("files_overwrite"))
		tester.Frame()
		tester.Frame()
		if pr.conflict == nil {
			t.Fatal("a disabled overwrite settled the conflict")
		}
	})
	t.Run("close and unavailable preserve drafts", func(t *testing.T) {
		pr := editorFixture("note.md", "base\n")
		pr.FileChanged("note.md", "draft")
		pr.SetFileUnavailable("note.md", true)
		if draft, dirty := pr.FileDraft("note.md"); draft != "draft\n" || !dirty || pr.Files.item("note.md").writable {
			t.Fatal("failed refresh destroyed the draft or allowed writes")
		}
		closed := 0
		if !pr.requestEditorClose("note.md", func() { closed++; pr.Files.Close("note.md") }) || closed != 0 {
			t.Fatal("dirty tab closed without settlement")
		}
		request := pr.closing
		if !pr.requestEditorClose("note.md", func() { t.Fatal("replaced close continuation") }) || pr.closing != request {
			t.Fatal("close prompt was replaced")
		}
		pr.finishEditorClose(request)
		pr.finishEditorClose(request)
		if closed != 1 {
			t.Fatalf("close callback count %d", closed)
		}
		pr.SetEditorNotebook("note.md", &viewmodel.EditorNotebook{})
		if pr.EditorNotebook("note.md") != nil || pr.Files.items["note.md"] != nil {
			t.Fatal("late notebook response recreated a closed tab")
		}
	})
}

func TestFileEditorMermaidDocumentAndSource(t *testing.T) {
	const path = "workflow.md"
	const source = "# Workflow\n\n" +
		`<p align="center"><a href="https://example.test/docs"><img src="badge.svg" alt="Badge"></a></p>` +
		"\n\n```mermaid\nflowchart TB\n  A --> B\n```"
	pr := editorFixture(path, source)
	badge := ui.MustParseSVG([]byte(`<svg viewBox="0 0 80 24"><path d="M0 0h80v24H0z"/></svg>`))
	options := markdown.Options{LoadImage: func(string) (ui.ImageSource, error) { return badge, nil }}
	pr.Actions.DocumentMarkdown = func(string) *markdown.Options { return &options }
	tester := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() { pr.filePreview(c, path, true) })
	}, 1000, 700)
	tester.SetLocale("en")
	checkDiagram := func() {
		t.Helper()
		tester.Frame()
		if picture, ok := tester.AccessByRole(ui.RoleImage, "flowchart"); !ok || picture.Bounds.W <= 0 || picture.Bounds.H <= 0 || tester.HasText("mermaid") {
			t.Fatal("document mode did not replace the Mermaid code block with its diagram")
		}
		if link, ok := tester.AccessByRole(ui.RoleLink, "Badge"); !ok || link.Bounds.W <= 0 || link.Bounds.H <= 0 {
			t.Fatal("document mode did not preserve the linked HTML image")
		}
	}
	checkDiagram()
	if err := tester.Click(en("content_source")); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	item := pr.Files.item(path)
	if _, ok := tester.AccessByRole(ui.RoleImage, "flowchart"); ok || item.editor == nil || item.editor.Buffer.String() != source {
		t.Fatal("source mode did not show the exact Markdown in the native editor")
	}
	if err := tester.Click(en("content_document")); err != nil {
		t.Fatal(err)
	}
	checkDiagram()
	if got, dirty := pr.FileDraft(path); got != source || dirty {
		t.Fatalf("switching modes changed the file draft: %q, dirty=%v", got, dirty)
	}
}

func editorFixture(path, source string) *Project {
	pr := NewLiveProject("worktree", &viewmodel.Workspace{Files: &viewmodel.FileNode{Children: []*viewmodel.FileNode{{Name: path, Path: path}}}}, &Actions{})
	pr.SetFile(path, source)
	pr.SetFileWritable(path, true)
	return pr
}

func TestStackedEditorTitle(t *testing.T) {
	const path = "cmd/main.go"
	pr := editorFixture(path, "package main")
	s := NewSample(pr.Data)
	s.Sync(pr)
	s.Show(Tab{Kind: Files, ID: path})
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Dark)
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			RenderFilePanelResource(c, s, s.Active, func(_ *Project, c *ui.Context, _ bool, _ func(string)) {
				ui.Box().Style(style.Height(150))
			})
		})
	}, 420, 700)
	defer tt.Close()
	defer uitest.CheckSignals(t, tt)
	tt.SetLocale("en")
	for _, width := range []int{420, 900, 380} {
		tt.Resize(float32(width), 700)
		for range 4 {
			tt.Frame()
		}
		save, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "files_save"))
		if !ok {
			t.Fatal("missing editor toolbar")
		}
		if width >= stackBelow {
			if !tt.HasText(path) || save.Bounds.Y > barHeight {
				t.Errorf("wide editor lost its footer path or toolbar: %v", save.Bounds)
			}
			continue
		}
		title, ok := tt.Find("main.go")
		if !ok || title.Y < 150+27 || title.X+title.W > save.Bounds.X || title.Y > save.Bounds.Y+save.Bounds.H || title.Y+title.H < save.Bounds.Y {
			t.Errorf("stacked editor at %v: title %v and save control %v", width, title, save.Bounds)
		}
	}
}

func TestStackedFileDrawerMotion(t *testing.T) {
	empty := ui.NewSignal(true)
	side := float32(sideWidth)
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Dark)
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			mountPair(c, "files", &side, filesLeast, empty.Get, func(_, _ bool) {
				ui.Text("Document")
			}, func(bool) {
				ui.Box().Style(style.Grow(1)).Role(ui.RoleList).Label("Tree")
			})
		})
	}, 400, 700)
	height := func(delta time.Duration) float32 {
		tt.Advance(delta)
		tt.Frame()
		tree, ok := tt.AccessByRole(ui.RoleList, "Tree")
		if !ok {
			t.Fatal("tree disappeared")
		}
		return tree.Bounds.H
	}
	full := height(time.Second)
	empty.Set(false)
	height(0)
	opening := height(60 * time.Millisecond)
	open := height(time.Second)
	empty.Set(true)
	height(0)
	closing := height(60 * time.Millisecond)
	if end := height(time.Second); !(open < opening && opening < full && open < closing && closing < full && end == full) {
		t.Fatalf("tree heights: %v > %v > %v < %v < %v", full, opening, open, closing, end)
	}
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	empty.Set(false)
	if got := height(0); got != open {
		t.Fatalf("reduced motion height %v, want %v", got, open)
	}
}

func TestSharedFileCardClose(t *testing.T) {
	const name = "notes.md"
	pr := editorFixture(name, "Original")
	s := NewSample(pr.Data)
	s.Sync(pr)
	tab := Tab{Kind: Files, ID: name}
	s.Show(tab)
	s.SharedItem = func(*Project, Tab) bool { return true }
	s.close(tab, true)
	s.Sync(pr)
	if s.Active != (Tab{Kind: Files}) || len(s.Tabs) != 1 || pr.Files.File() != name {
		t.Fatalf("closed shared file: active=%v tabs=%v project=%q", s.Active, s.Tabs, pr.Files.File())
	}
	s.Show(tab)
	s.Sync(pr)
	if s.Active != tab || len(s.Tabs) != 1 {
		t.Fatalf("reopened shared file: active=%v tabs=%v", s.Active, s.Tabs)
	}
}

func TestMarkdownEditorResizesWithoutEditing(t *testing.T) {
	const path, draft = "notes.md", "# Notes\n\n1. **First**\n   - Nested list with `code`"
	pr := editorFixture(path, draft)
	visible := ui.NewSignal(true)
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Dark)
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			ui.Show(visible.Get, func() { pr.liveFileEditor(c, path, true) })
		})
	}, 1280, 580)
	tt.SetLocale("en")
	for _, width := range []int{1280, 430, 330, 1280} {
		tt.Resize(float32(width), 580)
		for range 4 {
			tt.Frame()
		}
		field, ok := tt.AccessByRole(ui.RoleTextField, "Rich text")
		if b := field.Bounds; !ok || b.W != min(880, float32(width)-32) || b.X*2+b.W != float32(width) {
			t.Fatalf("editor bounds at %d: %v", width, b)
		}
		if source, ok := tt.Find(i18n.In("en", "content_source")); !ok || source.X+source.W > float32(width) {
			t.Fatalf("source switch clipped at %d: %v", width, source)
		}
		if got, dirty := pr.FileDraft(path); dirty || got != draft {
			t.Fatalf("resizing changed draft: %q (dirty %v)", got, dirty)
		}
	}
	visible.Set(false)
	tt.Frame()
	visible.Set(true)
	tt.Frame()
	if sites := tt.Untracked(); len(sites) != 0 {
		t.Fatalf("untracked reads remounting Markdown: %v", sites)
	}
	if got, dirty := pr.FileDraft(path); dirty || got != draft {
		t.Fatalf("remounting changed draft: %q (dirty %v)", got, dirty)
	}
}

func TestStackedMarkdownClose(t *testing.T) {
	const name = "notes/a-long-markdown-document-name.md"
	pr := editorFixture(name, "Original")
	s := NewSample(pr.Data)
	s.Sync(pr)
	tab := Tab{Kind: Files, ID: name}
	s.Show(tab)
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Dark)
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			RenderFilePanelResource(c, s, s.Active, func(_ *Project, c *ui.Context, _ bool, _ func(string)) { ui.Box().Style(style.Height(120)) })
		})
	}, 432, 700)
	for _, lang := range []string{"en", "zh-CN"} {
		tt.SetLocale(lang)
		for _, width := range []int{430, 330, 520} {
			tt.Resize(float32(width), 700)
			for range 4 {
				tt.Frame()
			}
			closeButton, ok := tt.AccessByRole(ui.RoleButton, i18n.In(lang, "close"))
			if !ok || closeButton.Bounds.X+closeButton.Bounds.W > float32(width) {
				t.Fatalf("missing close button at %d", width)
			}
			source, ok := tt.Find(i18n.In(lang, "content_source"))
			if !ok || source.X+source.W > closeButton.Bounds.X {
				t.Fatalf("%s %d: source %v overlaps close %v", lang, width, source, closeButton.Bounds)
			}
		}
	}
	pr.FileChanged(name, "Unsaved")
	if err := tt.Click(i18n.In("zh-CN", "close")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if pr.closing == nil || s.Active != tab {
		t.Fatal("closing the card bypassed draft confirmation")
	}
	s.cancelEditorClose()
	if draft, dirty := pr.FileDraft(name); !dirty || draft != "Unsaved" {
		t.Fatalf("cancel lost draft: %q", draft)
	}
}

func TestToolbarPressSurvivesEquivalentLockAndLayout(t *testing.T) {
	const path = "notes.md"
	pr := editorFixture(path, "# Notes")
	version := ui.NewSignal(0)
	locked := false
	pr.DocumentsLocked = func() bool { version.Get(); return locked }
	tt := ui.NewTester(func() {
		c := ui.Current()
		theme.Apply(c, "", theme.Light)
		ui.Column().Style(style.Size(style.Fill)).Children(func() { pr.editorToolbar(c, path, true, false, false) })
	}, 1400, 150)
	defer tt.Close()
	tt.SetLocale("en")
	for range 4 {
		tt.Frame()
	}
	source, ok := tt.Find(i18n.In("en", "content_source"))
	if !ok {
		t.Fatal(tt.Texts())
	}
	point := source.Center()
	tt.Press(point, 0)
	tt.Frame()
	start := len(tt.Remakes())
	version.Set(1)
	tt.Frame()
	tt.Resize(1399, 150)
	tt.Frame()
	tt.Frame()
	for _, rec := range tt.Remakes()[start:] {
		if rec.Remade() && strings.Contains(rec.At, "editor_toolbar.go:") {
			t.Errorf("unchanged controls replaced: %+v", rec)
		}
	}
	tt.Release(point)
	tt.Frame()
	if pr.Files.item(path).source != 1 {
		t.Fatal("switch lost the press")
	}
	// The source editor finishes mounting after the mode switch. Its
	// actual heading should replace the initial paragraph label in place.
	start = len(tt.Remakes())
	pr.Files.item(path).editor = &editor.State{Buffer: editor.NewBuffer("# Notes")}
	pr.Refresh()
	tt.Frame()
	if !tt.HasText(i18n.In("en", "files_block_heading", "level", "1")) {
		t.Fatalf("heading missing: %q", tt.Texts())
	}
	for _, rec := range tt.Remakes()[start:] {
		if rec.Remade() && strings.Contains(rec.At, "editor_toolbar.go:") {
			t.Errorf("label update replaced toolbar: %+v", rec)
		}
	}
	locked = true
	version.Set(2)
	tt.Frame()
	bold, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "files_bold"))
	if !ok || !bold.Disabled {
		t.Fatalf("lock failed to disable editing: %+v", bold)
	}
}
