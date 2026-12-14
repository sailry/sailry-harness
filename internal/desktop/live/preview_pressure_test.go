package live

import (
	"bytes"
	"context"
	"fmt"
	"testing"

	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/fileview"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Closing the last tab must not depend on a later input or animation frame.
func TestPreviewFrameRetiresHiddenPages(t *testing.T) {
	state := &browserState{documents: map[string]*documentView{}, docViews: map[string]*richDocView{}, docFailed: map[string]string{}, docSeen: map[string]bool{}}
	rt := &Runtime{ctx: t.Context(), browser: state}
	defer rt.closeDocuments()
	data := bytes.Repeat([]byte("%PDF-1.7\n"), 1<<15)
	var releases int
	for i := range 48 {
		id := fmt.Sprint(i)
		digest := cachedRichDocumentDigest(state, id, data)
		state.docSeen[id] = true
		state.docFailed["broken/"+id] = digest
		cachedRichDocumentDigest(state, "broken/"+id, data)
		ctx, cancel := context.WithCancel(t.Context())
		html := &documentView{shown: true, source: documentSource{page: id, content: protocol.ArtifactContent{Html: "<p>Document</p>"}}, stop: cancel}
		state.documents[id] = html
		server, err := rt.ensureDocViewerServer()
		if err != nil {
			t.Fatal(err)
		}
		_, release := server.RegisterImmutable("demo.pdf", data)
		pdf := &richDocView{shown: true, release: func() { releases++; release() }}
		state.docViews[id] = pdf
		rt.documentFrame()
		if ctx.Err() != nil || state.docServer == nil || len(state.docViews) != 1 || len(state.documents) != 1 || len(state.docDigests) != 1 || len(state.docFailed) != 0 {
			t.Fatalf("cycle %d lost a visible page or retained stale keys", i)
		}
		// Simulate a dialog temporarily covering the document without closing it.
		pdf.shown = true
		html.shown = true
		state.docSeen[id] = true
		rt.documentFrame()
		if ctx.Err() != nil || pdf.release == nil {
			t.Fatalf("cycle %d closed a covered page", i)
		}
		rt.documentFrame()
		if ctx.Err() == nil || html.source.content.Html != "" || releases != i+1 || state.docServer != nil || len(state.documents)+len(state.docViews)+len(state.docSeen)+len(state.docDigests)+len(state.docFailed) != 0 {
			t.Fatalf("cycle %d retained preview resources after close", i)
		}
	}
}

func TestPreviewTabPressureReleasesPayloads(t *testing.T) {
	rt, host, drain := newDocumentTabTestHarness(t)
	rt.browserAvailable.Store(true)
	for cycle := range 8 {
		var entries []*documentTabPreview
		for i, name := range []string{"page.html", "report.pdf", "notes.md", "sheet.xlsx"} {
			key := fmt.Sprintf("preview/%d/%d", cycle, i)
			data := bytes.Repeat([]byte("preview "), 1<<15)
			if !host.openDocumentTab(view.DocumentTabSpec{Key: key, Name: name, Data: data}) {
				t.Fatalf("open %s", name)
			}
			data[0] = 'X'
			drain()
			entry := host.docTabs[key]
			if entry == nil || len(entry.raw) != len(data) || entry.raw[0] != 'p' {
				t.Fatalf("cycle %d: invalid payload for %s", cycle, name)
			}
			entries = append(entries, entry)
		}
		for i := len(entries) - 1; i >= 0; i-- {
			key := fmt.Sprintf("preview/%d/%d", cycle, i)
			if !rt.App.CloseModulePanelTab(modulePanelTabKey("document", key)) {
				t.Fatalf("close %s", key)
			}
		}
		drain()
		if len(host.docTabs) != 0 {
			t.Fatalf("cycle %d left %d open tabs", cycle, len(host.docTabs))
		}
		for _, entry := range entries {
			if !entry.closed || entry.cancel != nil || entry.raw != nil || entry.file.Text != "" || entry.file.Image != nil || entry.hasFallback || entry.view.Find() {
				t.Fatal("closed tab retained a reader, preview, editor or fallback")
			}
		}
	}
}

func TestPreviewOversizedInlineInput(t *testing.T) {
	_, host, drain := newDocumentTabTestHarness(t)
	if !host.openDocumentTab(view.DocumentTabSpec{Key: "big", Name: "large.md", Data: make([]byte, fileview.Limit+1)}) {
		t.Fatal("open failed")
	}
	drain()
	if doc := host.docTabs["big"]; doc == nil || doc.raw != nil || doc.file.Text != "" || doc.file.State != conversation.PreviewLarge {
		t.Fatal("oversized inline preview retained data or lost the size warning")
	}
}
