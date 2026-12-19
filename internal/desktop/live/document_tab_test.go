package live

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/fileview"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/uitest"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
)

func newDocumentTabTestHarness(t *testing.T, pages ...shell.NativePage) (*Runtime, *windowViewHost, func()) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)

	app := shell.NewLive(&viewmodel.Data{Workspace: &viewmodel.Workspace{}}, pages...)
	app.BindWindow(ctx)
	app.Sidebar.Selected = "chat/1"
	app.MountPanel()

	rt := &Runtime{App: app, ctx: ctx}
	host := &windowViewHost{runtime: rt}
	t.Cleanup(func() {
		host.close()
		rt.workers.Wait()
	})

	_, tick := previewActions(t, func(c *ui.Context) {
		for {
			rt.mu.Lock()
			if len(rt.queue) == 0 {
				rt.mu.Unlock()
				break
			}
			pending := rt.queue
			rt.queue = nil
			rt.mu.Unlock()
			for _, apply := range pending {
				apply(c)
			}
		}
	}, nil)

	drain := func() {
		tick()
		rt.workers.Wait()
		tick()
	}
	return rt, host, drain
}

func TestOpenDocumentTabValidation(t *testing.T) {
	_, host, _ := newDocumentTabTestHarness(t)

	if host.openDocumentTab(view.DocumentTabSpec{Name: "a.pdf", Data: []byte("x")}) {
		t.Fatal("empty Key must return false")
	}
	if host.openDocumentTab(view.DocumentTabSpec{Key: "k1", Data: []byte("x")}) {
		t.Fatal("empty Name must return false")
	}
	if host.openDocumentTab(view.DocumentTabSpec{Key: "k1", Name: "a.pdf"}) {
		t.Fatal("nil Data and nil Read must return false")
	}
}

func TestOpenDocumentTabInlineAndClose(t *testing.T) {
	rt, host, drain := newDocumentTabTestHarness(t)

	if !host.openDocumentTab(view.DocumentTabSpec{
		Key:   "spec-md",
		Title: "Design Spec",
		Name:  "docs/spec.md",
		Data:  []byte("# Hello Sailry\n"),
	}) {
		t.Fatal("openDocumentTab returned false for valid markdown spec")
	}
	drain()

	wantTab := modulePanelTabKey("document", "spec-md")
	if !rt.App.PanelOpen || rt.App.Panel.Active != wantTab {
		t.Fatalf("expected document tab active in right panel: open=%v active=%+v", rt.App.PanelOpen, rt.App.Panel.Active)
	}
	if !rt.App.Panel.ActiveOwnsInset() {
		t.Fatal("document preview should occupy the full panel")
	}
	host.mu.Lock()
	entry := host.docTabs["spec-md"]
	host.mu.Unlock()
	if entry == nil {
		t.Fatal("expected docTabs entry to be tracked")
	}
	entry.mu.Lock()
	state := entry.file.State
	text := entry.file.Text
	entry.mu.Unlock()
	if state != conversation.PreviewReady || text != "# Hello Sailry\n" {
		t.Fatalf("unexpected loaded markdown state=%v text=%q", state, text)
	}

	// Rich document (DOCX) with inline bytes also opens and stays tracked cleanly.
	if !host.openDocumentTab(view.DocumentTabSpec{
		Key:  "report-docx",
		Name: "report.docx",
		Data: []byte("PK\x03\x04fake-docx"),
	}) {
		t.Fatal("openDocumentTab returned false for valid docx spec")
	}
	drain()
	docxTab := modulePanelTabKey("document", "report-docx")
	if rt.App.Panel.Active != docxTab {
		t.Fatalf("expected docx tab active, got %+v", rt.App.Panel.Active)
	}

	// Closing the tab cleans up tracked state.
	if !rt.App.CloseModulePanelTab(wantTab) {
		t.Fatal("CloseModulePanelTab returned false")
	}
	host.mu.Lock()
	_, stillTracked := host.docTabs["spec-md"]
	host.mu.Unlock()
	if stillTracked {
		t.Fatal("closed document tab still tracked in docTabs")
	}
	entry.mu.Lock()
	closed := entry.closed
	entry.mu.Unlock()
	if !closed {
		t.Fatal("closing document tab did not mark preview closed")
	}
}

func TestOpenDocumentTabSizeLimitAndSupersedeCancel(t *testing.T) {
	_, host, drain := newDocumentTabTestHarness(t)

	// Exceeding limit transitions to PreviewLarge.
	if !host.openDocumentTab(view.DocumentTabSpec{
		Key:  "huge-md",
		Name: "huge.md",
		Read: func(_ context.Context, limit uint64, _ func(uint64, uint64)) ([]byte, error) {
			if limit != uint64(fileview.Limit) {
				t.Errorf("text limit = %d, want %d", limit, fileview.Limit)
			}
			return make([]byte, int(limit)+1), nil
		},
	}) {
		t.Fatal("openDocumentTab returned false")
	}
	drain()
	host.mu.Lock()
	huge := host.docTabs["huge-md"]
	host.mu.Unlock()
	if huge == nil {
		t.Fatal("missing huge-md state")
	}
	huge.mu.Lock()
	hugeState := huge.file.State
	huge.mu.Unlock()
	if hugeState != conversation.PreviewLarge {
		t.Fatalf("huge.md state = %v, want PreviewLarge", hugeState)
	}

	// Re-opening the same Key cancels the previous in-flight Read context.
	started := make(chan struct{})
	firstCancelled := make(chan struct{})
	if !host.openDocumentTab(view.DocumentTabSpec{
		Key:  "same-key",
		Name: "first.md",
		Read: func(ctx context.Context, _ uint64, _ func(uint64, uint64)) ([]byte, error) {
			close(started)
			<-ctx.Done()
			close(firstCancelled)
			return nil, ctx.Err()
		},
	}) {
		t.Fatal("first openDocumentTab returned false")
	}
	// Run one frame to launch the first reader without waiting for workers.
	host.runtime.mu.Lock()
	queued := host.runtime.queue
	host.runtime.queue = nil
	host.runtime.mu.Unlock()
	for _, fn := range queued {
		fn(nil)
	}
	<-started

	if !host.openDocumentTab(view.DocumentTabSpec{
		Key:  "same-key",
		Name: "second.md",
		Data: []byte("updated"),
	}) {
		t.Fatal("second openDocumentTab returned false")
	}
	drain()
	select {
	case <-firstCancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("superseding OpenDocumentTab did not cancel previous Read context")
	}
	host.mu.Lock()
	cur := host.docTabs["same-key"]
	host.mu.Unlock()
	cur.mu.Lock()
	gotText := cur.file.Text
	cur.mu.Unlock()
	if gotText != "updated" {
		t.Fatalf("superseded tab text = %q, want %q", gotText, "updated")
	}
}

func TestOpenDocumentTabFallbackWhenPageOwnsDetails(t *testing.T) {
	const route shell.Page = "example.com/studio-docs"
	page := shell.NativePage{
		Page:    route,
		Feature: shell.Feature{ID: string(route), Label: "Docs"},
		BindWindow: func(shell.WindowContext) shell.WindowBinding {
			return shell.WindowBinding{
				Render: func(*ui.Context) {},
				Slots: func() shell.WorkspaceSlots {
					return shell.WorkspaceSlots{
						Details: func(*ui.Context) {},
					}
				},
			}
		},
	}
	rt, host, drain := newDocumentTabTestHarness(t, page)
	rt.App.Navigate(route)
	rt.App.SyncNativePages()
	// One Shell frame binds the native page's WorkspaceSlots so Details is active.
	shellTester := uitest.New(rt.App.View, 1280, 820, 1, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	defer closePreviewTester(shellTester)
	shellTester.Frame()

	if rt.App.CanHostModulePanel() {
		t.Fatal("expected CanHostModulePanel() == false on page with custom Details")
	}
	if !host.openDocumentTab(view.DocumentTabSpec{
		Key:  "fallback-doc",
		Name: "notes.md",
		Data: []byte("fallback content"),
	}) {
		t.Fatal("openDocumentTab returned false on fallback page")
	}
	drain()

	if rt.filePreview == nil || !rt.filePreview.open {
		t.Fatal("expected OpenDocumentTab to fall back to modal filePreview dialog")
	}
	if rt.filePreview.file.State != conversation.PreviewReady || rt.filePreview.file.Text != "fallback content" {
		t.Fatalf("unexpected fallback filePreview: state=%v text=%q", rt.filePreview.file.State, rt.filePreview.file.Text)
	}
	tab := modulePanelTabKey("document", "fallback-doc")
	if rt.App.HasPanelTab(tab) || rt.App.Panel.IsModuleTab(tab) {
		t.Fatalf("fallback must not dump tab into background panel: tabs=%v", rt.App.Panel.Tabs)
	}
}

func TestOpenDocumentTabDefaultOpenExternalAndDownload(t *testing.T) {
	const route shell.Page = "example.com/studio-docs"
	page := shell.NativePage{
		Page:    route,
		Feature: shell.Feature{ID: string(route), Label: "Docs"},
		BindWindow: func(shell.WindowContext) shell.WindowBinding {
			return shell.WindowBinding{Render: func(*ui.Context) {}}
		},
	}
	rt, host, drain := newDocumentTabTestHarness(t, page)
	rt.App.Navigate(route)
	rt.App.SyncNativePages()

	openedCh := make(chan string, 1)
	saveDest := filepath.Join(t.TempDir(), "saved-deck.pptx")
	rt.attachments = &attachmentState{
		ctx: rt.ctx,
		native: NativeFileActions{
			OpenLocal: func(p string) { openedCh <- p },
			SaveFile:  func(_ string, reply func(string)) { reply(saveDest) },
		},
	}

	payload := []byte("PK\x03\x04test-pptx-content")
	if !host.openDocumentTab(view.DocumentTabSpec{
		Key:  "deck-1",
		Name: "发布会演示稿.pptx",
		Data: payload,
	}) {
		t.Fatal("openDocumentTab returned false")
	}
	drain()

	tt := uitest.New(rt.App.View, 1280, 820, 1, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	defer closePreviewTester(tt)
	tt.Frame()

	// Default external open writes bytes to a managed temp file and invokes OpenLocal.
	if err := tt.Click("Open"); err != nil {
		t.Fatalf("click open external: %v (texts=%v)", err, tt.Texts())
	}
	drain()
	select {
	case opened := <-openedCh:
		got, err := os.ReadFile(opened)
		if err != nil || string(got) != string(payload) {
			t.Fatalf("opened file %q content=%q err=%v", opened, got, err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for OpenLocal")
	}

	// Default download invokes SaveFile and writes exact bytes.
	if err := tt.Click("Save as"); err != nil {
		t.Fatalf("click download: %v (texts=%v)", err, tt.Texts())
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		drain()
		if got, err := os.ReadFile(saveDest); err == nil && string(got) == string(payload) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("saved file %q did not receive payload", saveDest)
}

func TestSafePreviewBaseName(t *testing.T) {
	cases := map[string]string{
		"report:2026*final?.pdf": "report_2026_final_.pdf",
		"../../dir/spec.docx":    "spec.docx",
		`C:\tmp\a<b>c|d"e.xlsx`:  "a_b_c_d_e.xlsx",
		"bad\x00name\x1f.txt ":   "bad_name_.txt",
		"trailing.dots... ":      "trailing.dots",
		"":                       "document",
		".":                      "document",
		"..":                     "document",
		"///":                    "document",
		"   ...  ":               "document",
	}
	for input, want := range cases {
		if got := safePreviewBaseName(input); got != want {
			t.Errorf("safePreviewBaseName(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestDocumentTabHTMLPreviewAndSource(t *testing.T) {
	rt, host, drain := newDocumentTabTestHarness(t)
	rt.browser = &browserState{available: true, documents: map[string]*documentView{}}
	if !host.openDocumentTab(view.DocumentTabSpec{Key: "html", Name: "report.HTM", Data: []byte("<!doctype html><h1>Report</h1>")}) {
		t.Fatal("HTML tab unavailable")
	}
	drain()
	tt := uitest.New(rt.App.View, 1280, 820, 1, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true, ReduceMotion: true}})
	defer closePreviewTester(tt)
	tt.Frame()
	tt.Frame()
	if !rt.App.Panel.ActiveOwnsInset() || tt.HasText("Code editor") {
		t.Fatalf("HTML should start in full-width preview: %v", tt.Texts())
	}
	if err := tt.Click(i18n.In("en", "content_source")); err != nil {
		t.Fatalf("source command unavailable: %v (%v)", err, tt.Texts())
	}
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Code editor") {
		t.Fatal("source editor unavailable")
	}
	preview, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "content_preview"))
	if !ok {
		t.Fatal("preview command unavailable")
	}
	clickPreviewControl(tt, preview)
	tt.Frame()
	tt.Frame()
	if tt.HasText("Code editor") {
		t.Fatal("HTML did not return to preview")
	}
	rt.browser.available = false
	rt.notifyPreviewChange()
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Code editor") {
		t.Fatal("source fallback unavailable")
	}
}

func TestDocumentTabOnlyPreviewsReadyHTML(t *testing.T) {
	for _, tc := range []struct {
		name  string
		data  []byte
		state conversation.PreviewState
		kind  conversation.FileKind
	}{
		{"module.js", []byte(`const title = "<h1>Report</h1>"`), conversation.PreviewReady, conversation.CodeFile},
		{"invalid.html", []byte{0xff, 0xfe}, conversation.PreviewReady, conversation.OtherFile},
		{"large.html", make([]byte, fileview.Limit+1), conversation.PreviewLarge, conversation.CodeFile},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, host, drain := newDocumentTabTestHarness(t)
			rt.browser = &browserState{available: true, documents: map[string]*documentView{}}
			if !host.openDocumentTab(view.DocumentTabSpec{Key: "fixture", Name: tc.name, Data: tc.data}) {
				t.Fatal("tab unavailable")
			}
			drain()
			file := host.docTabs["fixture"].file
			if file.State != tc.state || file.Kind != tc.kind {
				t.Fatalf("file state %v kind %v", file.State, file.Kind)
			}
			tt := uitest.New(rt.App.View, 1280, 820, 1, "en", ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true, ReduceMotion: true}})
			defer closePreviewTester(tt)
			tt.Frame()
			tt.Frame()
			if _, ok := tt.AccessByRole(ui.RoleButton, i18n.In("en", "content_source")); ok {
				t.Fatal("unexpected HTML command")
			}
		})
	}
}

func TestNativePreviewPanelCorners(t *testing.T) {
	for _, edges := range []previewEdges{previewFull, previewTop, previewBottom, 0} {
		tt := uitest.New(func(c *ui.Context) { previewWebView(c, "test-page", previewTestPage(), edges) }, 240, 160, 1, "", uitest.Quiet)
		defer closePreviewTester(tt)
		for _, scale := range []float32{1, 2} {
			tt.SetScale(scale)
			tt.Frame()
			if previewWebViewAt(tt, 120, 80) == nil {
				t.Fatal("missing page")
			}
			for _, x := range []float32{1, 239} {
				if (previewWebViewAt(tt, x, 1) == nil) != (edges&previewTop != 0) ||
					(previewWebViewAt(tt, x, 159) == nil) != (edges&previewBottom != 0) {
					t.Fatalf("wrong native corner mask for edges %d at x=%v scale=%v", edges, x, scale)
				}
				if previewWebViewAt(tt, x, 80) == nil {
					t.Fatal("preview has an extra horizontal inset")
				}
			}
		}
	}
}
