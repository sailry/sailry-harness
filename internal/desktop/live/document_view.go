package live

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/i18n"
	"github.com/sailry/sailry-harness/internal/desktop/kit"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/protocol"
)

// Native views have their own mask. Match the workspace rim only where the
// preview touches it, keeping joins with toolbars and status strips square.
type previewEdges uint8

const (
	previewTop previewEdges = 1 << iota
	previewBottom
	previewFull = previewTop | previewBottom
)

// documentSource is a session document as a view shows it: the revision
// read, the runtime that read it and the conversation whose history shows
// it. Only that conversation's own document can take form answers.
type documentSource struct {
	edges        previewEdges
	content      protocol.ArtifactContent
	owner        *Runtime
	conversation protocol.SessionID
	// page names a worktree HTML file's preview, which shows as written in
	// the same sandbox and takes no answers; "" for a session document.
	page string
	// viewID isolates a scoped host's document WebView from unrelated host tabs.
	viewID string
	// resource binds a scoped preview to its host's liveness and permissions.
	resource *conversationResourceSource
}

// id is the key the source's WebView is kept under.
func (s documentSource) id() string {
	if s.viewID != "" {
		return s.viewID
	}
	if s.page != "" {
		return s.page
	}
	return s.content.Artifact.ID.String()
}

// same reports whether two sources show the same page.
func (s documentSource) same(other documentSource) bool {
	return s.viewID == other.viewID && s.page == other.page && s.owner == other.owner && s.conversation == other.conversation &&
		s.resource == other.resource && s.content.Artifact == other.content.Artifact &&
		s.content.LatestRevision == other.content.LatestRevision && s.content.Html == other.content.Html && (s.content.View == nil) == (other.content.View == nil)
}

func documentSourceAlive(source documentSource) bool {
	if source.resource == nil {
		return true
	}
	if !source.resource.alive() || source.resource.owner == nil || source.resource.session == "" {
		return false
	}
	if source.page == "" {
		return source.owner == source.resource.owner && source.conversation.String() == source.resource.session
	}
	return true
}

// scopedDocumentTabValid reports whether a scoped document's panel tab and
// preview generation are still live.
func (r *Runtime) scopedDocumentTabValid(source documentSource) bool {
	if source.resource == nil {
		return true
	}
	if !documentSourceAlive(source) {
		return false
	}
	if source.resource.host == (shell.PanelHost{}) {
		return true
	}
	pageID := source.id()
	tab := panel.Tab{Kind: panel.Artifact, ID: pageID}
	if _, tracked := source.resource.tabs[tab]; !tracked {
		return false
	}
	root := r.localRuntime()
	if root.App == nil || !root.App.HasPanelTab(tab) {
		return false
	}
	if owner := source.owner; owner != nil && owner.attachments != nil {
		if preview := owner.attachments.previewDocuments[pageID]; preview == nil || preview.source != source.resource {
			return false
		}
	}
	return true
}

// documentView is one session document's sandboxed page.
type documentView struct {
	view   *mygo.WebView
	source documentSource
	shown  bool // the last frame placed it
	plain  bool // the loaded page has no renderer, including after a composition failure
	// writable and theme are what the page was last told; dark is the
	// scheme it loaded in, which a page without a renderer reloads to change.
	writable     bool
	theme        string
	dark         bool
	lastPalette  *theme.Palette
	lastFontSize float32
	// background is the color the view fills with until its page paints.
	background string
	// stop ends the relay of the page loaded last.
	stop context.CancelFunc
}

func (d *documentView) stale(source documentSource, dark bool) bool {
	return !d.source.same(source) || d.plain && d.dark != dark
}

// close ends the page and its relay.
func (d *documentView) close() {
	if d.stop != nil {
		d.stop()
		d.stop = nil
	}
	if d.view != nil && !d.view.IsDestroyed() {
		d.view.Destroy()
	}
	d.source = documentSource{}
}

// documentOptions is the page a session document renders in: untrusted, so it
// calls nothing of the app, with storage of its own that ends with it.
func documentOptions() mygo.PageOptions {
	return mygo.PageOptions{Untrusted: true, Session: mygo.NewEphemeralSession(), DevTools: mygo.DevToolsDisabled}
}

// documentNavigation reports whether a document's page may go to an address:
// only the blank pages the wrapper and its frame are.
func documentNavigation(address string) bool {
	return address == "about:blank" || address == "about:srcdoc"
}

// documentDraftKey names the unsent answers of one document revision.
type documentDraftKey struct {
	artifact protocol.ArtifactID
	revision uint32
}

// documentWritable reports whether a document's forms can submit: its own
// conversation shows its latest revision while the Node is connected.
func documentWritable(source documentSource) bool {
	content := source.content
	if source.resource != nil && (source.resource.readOnly || !documentSourceAlive(source) ||
		source.resource.canWrite != nil && !source.resource.canWrite()) {
		return false
	}
	return source.owner != nil && source.conversation == content.Artifact.Session && content.Artifact.Revision == content.LatestRevision &&
		source.owner.controller.Connected()
}

// documentMount is what a source's renderer mounts with in this frame.
func (r *Runtime) documentMount(c *ui.Context, source documentSource, palette *theme.Palette, font float32) documentMount {
	mount := documentMount{
		Theme: documentTheme(palette, font),
		Labels: map[string]string{"contents": i18n.T(c, "artifact_contents"), "submit": i18n.T(c, "send"), "close": i18n.T(c, "artifact_close"),
			"required": i18n.T(c, "artifact_form_required"), "invalid_form": i18n.T(c, "artifact_form_invalid")},
		Writable: documentWritable(source),
		Dark:     palette.Dark,
	}
	key := documentDraftKey{source.content.Artifact.ID, source.content.Artifact.Revision}
	for _, draft := range r.browser.drafts[key] {
		mount.Drafts = append(mount.Drafts, draft)
	}
	return mount
}

// A placement survives general model updates. HTML and rich documents can
// have the same file ID but own different native resources.
type previewPlacement struct {
	id   string
	rich bool
}

func (state *browserState) releasePlacement(key previewPlacement) {
	id := key.id
	if !key.rich {
		if d := state.documents[id]; d != nil {
			delete(state.documents, id)
			d.close()
		}
		return
	}
	if d := state.docViews[id]; d != nil {
		delete(state.docViews, id)
		d.close()
	}
	delete(state.docDigests, id)
	if state.fallbacks[id] == 0 {
		delete(state.docFailed, id)
	}
	delete(state.docSeen, id)
	state.closeIdleDocServer()
}

func (state *browserState) closeIdleDocServer() {
	if len(state.docViews) == 0 && state.docServer != nil {
		_ = state.docServer.Close()
		state.docServer = nil
	}
}

// Sweep after this build marks visible pages. Waiting for the next build
// leaves the last hidden page running indefinitely in an idle window.
func (r *Runtime) documentFrame() {
	if state := r.browser; state != nil {
		for id, document := range state.documents {
			if (!document.shown && state.placements[previewPlacement{id: id}] == 0) || !documentSourceAlive(document.source) {
				document.close()
				delete(state.documents, id)
				continue
			}
			document.shown = false
		}
		for id, doc := range state.docViews {
			if (!doc.shown && state.placements[previewPlacement{id: id, rich: true}] == 0) || (doc.resource != nil && !doc.resource.alive()) {
				doc.close()
				delete(state.docViews, id)
				delete(state.docDigests, id)
				delete(state.docFailed, id)
				continue
			}
			doc.shown = false
		}
		// Failed and unavailable views have no live entry to release their keys.
		for id := range state.docFailed {
			if state.fallbacks[id] == 0 && !state.docSeen[id] && state.placements[previewPlacement{id: id, rich: true}] == 0 {
				delete(state.docFailed, id)
			}
		}
		for id := range state.docDigests {
			if !state.docSeen[id] && state.placements[previewPlacement{id: id, rich: true}] == 0 {
				delete(state.docDigests, id)
			}
		}
		clear(state.docSeen)
		state.closeIdleDocServer()
	}
}

// documentView renders a session document, or a worktree page, in its sandbox. It reports false
// where no WebView can show it, and the caller keeps its fallback.
func (r *Runtime) documentView(c *ui.Context, source documentSource) bool {
	if !documentSourceAlive(source) {
		return false
	}
	root := r.localRuntime()
	state := root.browser
	if state == nil || !state.available {
		return false
	}
	id := source.id()
	return root.mountPreviewPage(c, state, previewPlacement{id: id}, func(surface previewSurface, active func() bool, refresh func()) {
		root.drawDocumentPage(c, state, source, id, surface, active, refresh)
	})
}

func (root *Runtime) drawDocumentPage(c *ui.Context, state *browserState, source documentSource, id string, surface previewSurface, active func() bool, refresh func()) {
	document := surface.html
	dark := surface.palette.Dark
	if document == nil || document.stale(source, dark) {
		mount := root.documentMount(c, source, surface.palette, surface.font)
		// The WebView is made, or loads the new revision, before the next
		// frame builds.
		root.enqueue(func(*ui.Context) {
			defer refresh()
			if !active() || root.ctx.Err() != nil || root.browser != state || !state.available || state.window == nil || state.window.IsDestroyed() || !documentSourceAlive(source) {
				return
			}
			document := state.documents[id]
			if document != nil && !document.view.IsDestroyed() {
				if document.stale(source, dark) {
					root.loadDocument(document, source, mount)
				}
				return
			}
			// The theme's background fills the view until the page paints,
			// so a dark app shows no white flash as a document opens.
			view, err := state.window.NewWebView(mygo.WebViewOptions{Page: documentOptions(), BackgroundColor: mount.Theme["background"]})
			if err != nil {
				state.available = false
				root.browserAvailable.Store(false)
				root.Report(err)
				return
			}
			page := view.Page()
			page.SetWindowOpenHandler(func(mygo.WindowOpenRequest) *mygo.WindowOptions { return nil })
			page.OnWillNavigate(func(event *mygo.NavigateEvent) {
				if !documentNavigation(event.URL) {
					event.PreventDefault()
				}
			})
			document = &documentView{view: view}
			page.OnDidFinishLoad(func() {
				root.enqueue(func(*ui.Context) {
					if root.browser == state && state.documents[id] == document {
						root.relayDocument(document)
					}
				})
			})
			root.loadDocument(document, source, mount)
			state.documents[id] = document
		})
		if document == nil {
			previewLoading(c, "document", true)
			return
		}
	}
	document.shown = true
	root.bindDocumentState(c, document)
	previewWebView(c, "document", document.view, source.edges)

}

// loadDocument shows a source's page. A renderer that cannot compose its
// page leaves the plain fragment.
func (r *Runtime) loadDocument(document *documentView, source documentSource, mount documentMount) {
	if document.stop != nil {
		document.stop()
		document.stop = nil
	}
	page, err := document.compose(source, mount)
	if err != nil {
		r.Report(err)
	}
	document.view.Page().LoadHTML(page, "about:blank")
}

func (document *documentView) compose(source documentSource, mount documentMount) (string, error) {
	content := source.content
	document.plain = content.View == nil
	before, after := documentWrapper(document.plain, mount)
	page, err := documentHTML(content, mount, before, after)
	if err != nil {
		content.View = nil
		document.plain = true
		frame, _ := documentFrame(content, mount)
		page = documentPage(frame, true, mount)
	}
	theme, _ := json.Marshal(mount.Theme)
	document.source, document.writable, document.theme = source, mount.Writable, string(theme)
	document.dark = mount.Dark
	document.lastPalette, document.lastFontSize = nil, 0
	return page, err
}

// relayDocument takes the events the loaded page posts until it loads
// again or closes. One evaluation waits at a time, so the page cannot
// raise more work than Desktop asks for.
func (r *Runtime) relayDocument(document *documentView) {
	if document.plain || document.view.IsDestroyed() {
		return
	}
	if document.stop != nil {
		document.stop()
	}
	ctx, cancel := context.WithCancel(r.ctx)
	document.stop = cancel
	page := document.view.Page()
	if !r.observe(func() {
		for ctx.Err() == nil {
			value, err := page.EvalContext(ctx, "window.sailryHost.next()")
			if err != nil {
				return
			}
			items, _ := value.([]any)
			for _, item := range items {
				if raw, ok := item.(string); ok {
					r.enqueue(func(c *ui.Context) {
						if ctx.Err() == nil {
							r.documentEvent(c, document, raw)
						}
					})
				}
			}
		}
	}) {
		cancel()
	}
}

// syncDocument tells a page what changed since it loaded: whether its forms
// can submit, and the theme.
func (r *Runtime) syncDocument(c *ui.Context, document *documentView) {
	p := theme.Of(c)
	fontSize := c.Theme().FontSize
	themeDirty := p != document.lastPalette || fontSize != document.lastFontSize
	var vars map[string]string
	if themeDirty {
		vars = documentTheme(p, fontSize)
		if background := vars["background"]; background != document.background {
			document.background = background
			_ = document.view.SetBackgroundColor(background)
		}
	}
	if document.plain {
		if themeDirty {
			document.lastPalette, document.lastFontSize = p, fontSize
		}
		return
	}
	if writable := documentWritable(document.source); writable != document.writable {
		document.writable = writable
		r.postDocument(document, map[string]any{"kind": "writable", "writable": writable})
	}
	if themeDirty {
		palette, _ := json.Marshal(vars)
		if string(palette) != document.theme {
			document.theme = string(palette)
			r.postDocument(document, map[string]any{"kind": "theme", "theme": json.RawMessage(palette)})
		}
		document.lastPalette, document.lastFontSize = p, fontSize
	}
}

// postDocument sends a message into the page's frame through its relay.
func (r *Runtime) postDocument(document *documentView, message any) {
	if document.view.IsDestroyed() {
		return
	}
	encoded, err := json.Marshal(message)
	if err != nil {
		return
	}
	argument, _ := json.Marshal(string(encoded))
	page := document.view.Page()
	r.async(func() { _, _ = page.Eval("window.sailryHost?.send(" + string(argument) + ")") })
}

// documentEvent handles one event of the page as loaded for its source.
// The page is untrusted: Desktop decodes and checks everything it uses.
func (r *Runtime) documentEvent(c *ui.Context, document *documentView, raw string) {
	source := document.source
	if !documentSourceAlive(source) {
		return
	}
	event, ok := decodeDocumentEvent(raw, source.content.Artifact)
	if !ok {
		return
	}
	key := documentDraftKey{source.content.Artifact.ID, source.content.Artifact.Revision}
	switch event.Kind {
	case "draft":
		if source.resource != nil && source.resource.readOnly {
			return
		}
		draft, err := documentFormDraft(event)
		if err != nil {
			return
		}
		drafts := r.browser.drafts[key]
		if drafts == nil {
			if len(r.browser.drafts) >= 64 {
				clear(r.browser.drafts)
			}
			drafts = map[string]json.RawMessage{}
			r.browser.drafts[key] = drafts
		}
		if _, exists := drafts[event.Form]; exists || len(drafts) < documentFormFields {
			drafts[event.Form] = draft
		}
	case "required":
		kit.Toast(c, kit.Failed, i18n.T(c, "artifact_form_required"))
	case "invalid_form":
		kit.Toast(c, kit.Failed, i18n.T(c, "artifact_form_invalid"))
	case "submit":
		r.submitDocumentForm(c, document, event)
	}
}

// submitDocumentForm sends a form's answers to the document's conversation
// as an ordinary user message, never as an approval. A stale revision or
// an invalid or incomplete form sends nothing.
func (r *Runtime) submitDocumentForm(c *ui.Context, document *documentView, event documentEvent) {
	source := document.source
	content := source.content
	owner, session, pageID := source.owner, source.conversation, source.id()
	key := documentDraftKey{content.Artifact.ID, content.Artifact.Revision}
	form := event.Form
	acknowledge := func(accepted bool) {
		current := r.browser.documents[pageID]
		if current == nil || current.source.owner != owner || current.source.conversation != session ||
			current.source.resource != source.resource || !r.scopedDocumentTabValid(current.source) {
			return
		}
		artifact := current.source.content.Artifact
		if artifact.ID == key.artifact && artifact.Revision == key.revision {
			r.postDocument(current, map[string]any{"kind": "submitted", "form": form, "accepted": accepted})
		}
	}
	if content.Artifact.Revision != content.LatestRevision {
		kit.Toast(c, kit.Failed, i18n.T(c, "artifact_form_stale"))
		acknowledge(false)
		return
	}
	if !documentWritable(source) || !r.scopedDocumentTabValid(source) {
		kit.Toast(c, kit.Failed, i18n.T(c, "unavailable"))
		acknowledge(false)
		return
	}
	reply, err := documentFormReply(i18n.Match(c.Locale()), content, event)
	if err != nil {
		key := "artifact_form_invalid"
		if errors.Is(err, errDocumentFormRequired) {
			key = "artifact_form_required"
		}
		kit.Toast(c, kit.Failed, i18n.T(c, key))
		acknowledge(false)
		return
	}
	// Presence reserves the form across reloads; only true means admitted.
	// Keep both states even when other document revisions are opened.
	if accepted, exists := r.browser.sent[key][form]; exists {
		if accepted {
			acknowledge(true)
		}
		return
	}
	if r.browser.sent[key] == nil {
		r.browser.sent[key] = map[string]bool{}
	}
	r.browser.sent[key][form] = false
	settle := func(accepted bool) {
		if accepted {
			r.browser.sent[key][form] = true
			delete(r.browser.drafts[key], form)
		} else {
			delete(r.browser.sent[key], form)
			if len(r.browser.sent[key]) == 0 {
				delete(r.browser.sent, key)
			}
		}
		acknowledge(accepted)
	}
	// The revision read may have been replaced since; the Node's latest
	// visible revision decides.
	artifact := content.Artifact
	ctx := owner.ctx
	if ctx == nil {
		ctx = r.ctx
	}
	if !owner.async(func() {
		output, err := owner.controller.Do(ctx, protocol.Command{Kind: "list_artifact_revisions", Data: protocol.CommandListArtifactRevisionsPayload{
			ID: artifact.ID, Limit: 1, Session: &session,
		}})
		page, valid := detail[protocol.ArtifactRevisionPage](output.Data)
		r.enqueue(func(c *ui.Context) {
			switch {
			case !documentWritable(source) || !r.scopedDocumentTabValid(source):
				kit.Toast(c, kit.Failed, i18n.T(c, "unavailable"))
				settle(false)
			case err != nil || output.Kind != "artifact_revisions" || !valid || len(page.Items) == 0:
				if err == nil {
					err = errors.New("unexpected artifact revisions response")
				}
				r.reportKeys(c, err, "chat_action_failed", "session_changed", "chat_action_unknown")
				settle(false)
			case !documentLatest(artifact, page):
				kit.Toast(c, kit.Failed, i18n.T(c, "artifact_form_stale"))
				settle(false)
			default:
				r.sendDocumentReply(c, source, reply, settle)
			}
		})
	}) {
		settle(false)
	}
}

// documentLatest reports whether a revision is the latest the Node shows
// its conversation.
func documentLatest(artifact protocol.ArtifactSummary, page protocol.ArtifactRevisionPage) bool {
	return len(page.Items) > 0 && page.Items[0].Revision == artifact.Revision
}

// documentReplyDraft stands for no composer draft, so a sent reply leaves
// the user's draft alone and a failed one is kept for recovery.
const documentReplyDraft = "\x00document-reply"

// sendDocumentReply sends text to a conversation as its composer sends a
// message with the composer's current model and mode, queued behind an
// active run. done hears whether the Node admitted it.
func (r *Runtime) sendDocumentReply(c *ui.Context, source documentSource, text string, done func(bool)) {
	root := r.localRuntime()
	session := source.conversation
	capturedOwner := source.owner
	if source.resource != nil {
		if !documentWritable(source) || !r.scopedDocumentTabValid(source) || capturedOwner == nil || capturedOwner.controller == nil {
			kit.Toast(c, kit.Failed, i18n.T(c, "unavailable"))
			done(false)
			return
		}
		node := capturedOwner.controller.Target().String()
		cv := source.resource.target
		if current := root.App.Data.FindOn(node, session.String()); current != nil {
			cv = current
		}
		if cv == nil || cv.ID != session.String() || cv.Node != node || root.runtimeFor(node) != capturedOwner {
			kit.Toast(c, kit.Failed, i18n.T(c, "unavailable"))
			done(false)
			return
		}
		comp := root.App.ComposerOn(cv.Node, cv.ID)
		actions := &conversationActions{
			r:               capturedOwner,
			c:               c,
			cv:              cv,
			comp:            comp,
			settled:         done,
			admitSubmission: func() bool { return documentWritable(source) && r.scopedDocumentTabValid(source) },
		}
		message := comp.Reply(capturedOwner.models(), text)
		_, running := actions.activeRun()
		actions.submit(message, false, running, documentReplyDraft)
		return
	}
	var cv *viewmodel.Conversation
	if capturedOwner != nil && capturedOwner.controller != nil {
		node := capturedOwner.controller.Target().String()
		if root.runtimeFor(node) != capturedOwner {
			kit.Toast(c, kit.Failed, i18n.T(c, "unavailable"))
			done(false)
			return
		}
		cv = root.App.Data.FindOn(node, session.String())
	} else {
		cv = root.App.Data.Find(session.String())
	}
	if cv == nil {
		kit.Toast(c, kit.Failed, i18n.T(c, "unavailable"))
		done(false)
		return
	}
	comp := root.App.ComposerOn(cv.Node, cv.ID)
	owner := root.conversationRuntime(cv, comp)
	if owner == nil || capturedOwner != nil && owner != capturedOwner {
		kit.Toast(c, kit.Failed, i18n.T(c, "unavailable"))
		done(false)
		return
	}
	actions := &conversationActions{r: owner, c: c, cv: cv, comp: comp, settled: done}
	message := comp.Reply(owner.models(), text)
	_, running := actions.activeRun()
	actions.submit(message, false, running, documentReplyDraft)
}

// sessionDocumentView renders a panel document tab from the HTML read for it.
func (r *Runtime) sessionDocumentView(c *ui.Context, id string) bool {
	if r.browser == nil {
		return false
	}
	source, read := r.browser.sources[id]
	source.edges = previewTop
	return read && r.documentView(c, source)
}

// storeDocument keeps the HTML read for a panel document tab of a
// conversation.
func (r *Runtime) storeDocument(id string, session protocol.SessionID, content protocol.ArtifactContent) {
	if root := r.localRuntime(); root.browser != nil {
		root.browser.sources[id] = documentSource{content: content, owner: r, conversation: session}
	}
}
