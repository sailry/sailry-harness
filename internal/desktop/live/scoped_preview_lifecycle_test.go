package live

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"testing/synctest"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/conversation"
	"github.com/sailry/sailry-harness/internal/desktop/icons"
	"github.com/sailry/sailry-harness/internal/desktop/panel"
	"github.com/sailry/sailry-harness/internal/desktop/shell"
	"github.com/sailry/sailry-harness/internal/desktop/theme"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/desktop/viewmodel"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func scopedHostFixture(t *testing.T, r *Runtime, initialScope string) (shell.Page, *string) {
	t.Helper()
	scope := initialScope
	page := shell.Page("scoped_preview_fixture")
	r.App = shell.NewLive(r.App.Data, shell.NativePage{
		Page: page, Feature: shell.Feature{ID: string(page), Label: "Fixture", Icon: icons.Terminal},
		BindWindow: func(shell.WindowContext) shell.WindowBinding {
			return shell.WindowBinding{
				Render: func(*ui.Context) {},
				Slots: func() shell.WorkspaceSlots {
					return shell.WorkspaceSlots{PanelScope: func() string { return scope }}
				},
			}
		},
	})
	r.App.BindWindow(t.Context())
	r.App.Navigate(page)
	r.App.SyncNativePages()
	r.App.RevealDetails()
	r.bindArtifactCallbacks()
	return page, &scope
}

func TestScopedPreviewIsolationAndRevisionPreservesSource(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, sourceNode, settle := readRecoveryFixture(t)
		page, scope := scopedHostFixture(t, r, "host/a")
		session := protocol.SessionID{1}
		artifact := protocol.DefaultArtifactSummary()
		artifact.ID, artifact.Session, artifact.Revision, artifact.Kind = protocol.ArtifactID{7}, session, 2, protocol.ArtifactKindDocument
		sourceNode.handle = func(request protocol.Request) (link.Response, bool) {
			if request.Command.Kind != "read_artifact" {
				return link.Response{}, false
			}
			payload, _ := detail[protocol.CommandReadArtifactPayload](request.Command.Data)
			summary := artifact
			summary.Revision = *payload.Revision
			content := protocol.ArtifactContent{Artifact: summary, LatestRevision: 2, Html: fmt.Sprintf("<p>rev-%d</p>", summary.Revision)}
			return link.Response{Output: protocol.Output{Kind: "artifact", Data: content}}, true
		}

		var captured []documentSource
		r.attachments.native.DocumentView = func(_ *ui.Context, ds documentSource) bool {
			captured = append(captured, ds)
			return true
		}

		hostA := r.App.CapturePanelHost("host/a")
		if hostA == (shell.PanelHost{}) {
			t.Fatal("failed to capture scoped panel host A")
		}
		srcA := &conversationResourceSource{
			id: "gen-a", host: hostA, owner: r, session: session.String(),
			valid: func() bool { return r.App.ShowsPanelHost(hostA) },
		}
		file := conversation.File{ID: "doc-1", Path: "brief.html", Kind: conversation.MarkdownFile, Document: true}
		desc := attachmentDescriptor{session: session, name: "brief.html", mime: "text/html", artifact: &artifact}
		r.openCapturedFilePreview(session.String(), file, desc, srcA)
		settle()

		if r.App.Page != page {
			t.Fatalf("scoped open navigated away from %q to %q", page, r.App.Page)
		}
		idA := scopedPreviewID(r.controller.Target().String(), session.String(), file.ID, srcA)
		tabA := panel.Tab{Kind: panel.Artifact, ID: idA}
		if r.App.Panel.Active != tabA || !slices.Contains(r.App.Panel.Tabs, tabA) {
			t.Fatalf("scoped tab not opened in host A: active=%v tabs=%v", r.App.Panel.Active, r.App.Panel.Tabs)
		}
		if _, tracked := srcA.tabs[tabA]; !tracked {
			t.Fatalf("source A did not track opened tab %v", tabA)
		}
		if shown, latest := r.artifactVersions(conversation.File{ID: idA}); shown != 2 || latest != 2 {
			t.Fatalf("initial versions = %d/%d, want 2/2", shown, latest)
		}
		if !r.renderArtifactPreview(nil, conversation.File{ID: idA}) || len(captured) != 1 {
			t.Fatal("failed to render scoped artifact preview for host A")
		}

		// Revision switch preserves srcA and stays on the module page.
		r.showArtifactVersion(conversation.File{ID: idA, Path: file.Path, Kind: file.Kind}, 1)
		settle()
		if r.App.Page != page {
			t.Fatalf("revision reopen navigated away from %q to %q", page, r.App.Page)
		}
		if shown, latest := r.artifactVersions(conversation.File{ID: idA}); shown != 1 || latest != 2 {
			t.Fatalf("reopened versions = %d/%d, want 1/2", shown, latest)
		}
		if got := r.attachments.previewDocuments[idA]; got == nil || got.source != srcA {
			t.Fatalf("revision reopen lost resource source: %+v", got)
		}

		// Opening the same artifact in an unrelated host tab gets a distinct preview ID and document view ID.
		*scope = "host/b"
		r.App.MountPanel()
		hostB := r.App.CapturePanelHost("host/b")
		if hostB == (shell.PanelHost{}) {
			t.Fatal("failed to capture scoped panel host B")
		}
		srcB := &conversationResourceSource{
			id: "gen-b", host: hostB, owner: r, session: session.String(), readOnly: true,
			valid: func() bool { return r.App.ShowsPanelHost(hostB) },
		}
		r.openCapturedFilePreview(session.String(), file, desc, srcB)
		settle()

		idB := scopedPreviewID(r.controller.Target().String(), session.String(), file.ID, srcB)
		if idA == idB {
			t.Fatalf("unrelated hosts collided on preview ID %q", idA)
		}
		if !r.renderArtifactPreview(nil, conversation.File{ID: idB}) || len(captured) != 2 {
			t.Fatal("failed to render scoped artifact preview for host B")
		}
		if captured[0].id() == captured[1].id() {
			t.Fatalf("unrelated hosts shared document view ID %q", captured[0].id())
		}
		if documentWritable(captured[1]) {
			t.Fatal("read-only host B document reported writable")
		}

		// Retiring source B gates render/versions and prunes its preview.
		srcB.retired = true
		if r.renderArtifactPreview(nil, conversation.File{ID: idB}) {
			t.Fatal("retired source still rendered artifact preview")
		}
		if shown, latest := r.artifactVersions(conversation.File{ID: idB}); shown != 0 || latest != 0 {
			t.Fatalf("retired source exposed versions %d/%d", shown, latest)
		}
		r.pruneDocumentPreviews()
		if r.attachments.previewDocuments[idB] != nil || r.attachments.previews[idB].artifact != nil {
			t.Fatal("pruneDocumentPreviews retained preview for retired source")
		}
	})
}

func TestScopedPreviewDropsLateReadAfterSourceRetires(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, sourceNode, settle := readRecoveryFixture(t)
		_, _ = scopedHostFixture(t, r, "host/late")
		session := protocol.SessionID{2}
		artifact := protocol.DefaultArtifactSummary()
		artifact.ID, artifact.Session, artifact.Revision, artifact.Kind = protocol.ArtifactID{8}, session, 1, protocol.ArtifactKindDocument

		release := make(chan struct{})
		sourceNode.handle = func(request protocol.Request) (link.Response, bool) {
			if request.Command.Kind != "read_artifact" {
				return link.Response{}, false
			}
			<-release
			content := protocol.ArtifactContent{Artifact: artifact, LatestRevision: 1, Html: "<p>late</p>"}
			return link.Response{Output: protocol.Output{Kind: "artifact", Data: content}}, true
		}

		host := r.App.CapturePanelHost("host/late")
		if host == (shell.PanelHost{}) {
			t.Fatal("failed to capture scoped panel host")
		}
		src := &conversationResourceSource{
			id: "gen-late", host: host, owner: r, session: session.String(),
			valid: func() bool { return r.App.ShowsPanelHost(host) },
		}
		file := conversation.File{ID: "late-doc", Path: "late.html", Kind: conversation.MarkdownFile, Document: true}
		desc := attachmentDescriptor{session: session, name: "late.html", mime: "text/html", artifact: &artifact}
		r.openCapturedFilePreview(session.String(), file, desc, src)
		id := scopedPreviewID(r.controller.Target().String(), session.String(), file.ID, src)

		// Retire source before the in-flight read returns.
		src.retired = true
		close(release)
		settle()

		if r.attachments.previewDocuments[id] != nil || r.attachments.previews[id].artifact != nil || r.App.HasPanelTab(panel.Tab{Kind: panel.Artifact, ID: id}) {
			t.Fatal("late read populated or retained a preview after its source retired")
		}
	})
}

func TestScopedDocumentFormAuthAndLateGates(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newDocumentSubmissionFixture(t)
		allowed := true
		canWrite := true
		src := &conversationResourceSource{
			id:       "gen-form",
			owner:    f.r,
			session:  f.content.Artifact.Session.String(),
			target:   &viewmodel.Conversation{ID: f.content.Artifact.Session.String(), Node: f.r.controller.Target().String()},
			valid:    func() bool { return allowed },
			canWrite: func() bool { return canWrite },
		}

		// 1. Read-only history rejects drafts and form submission.
		roSrc := &conversationResourceSource{
			id:       "gen-ro",
			owner:    f.r,
			session:  f.content.Artifact.Session.String(),
			readOnly: true,
			valid:    func() bool { return true },
		}
		roDoc := documentSource{content: f.content, owner: f.r, conversation: f.content.Artifact.Session, viewID: "scoped/gen-ro/doc", resource: roSrc}
		if documentWritable(roDoc) {
			t.Fatal("read-only scoped document reported writable")
		}
		key := documentDraftKey{f.content.Artifact.ID, f.content.Artifact.Revision}
		f.frame(func(c *ui.Context) {
			f.r.documentEvent(c, &documentView{source: roDoc}, fmt.Sprintf(`{"kind":"draft","artifact":%q,"revision":%d,"form":"decisions","answers":%s}`, f.content.Artifact.ID, f.content.Artifact.Revision, submissionAnswers))
			f.r.submitDocumentForm(c, &documentView{source: roDoc}, documentFormEvent(f.content, "submit", "decisions", submissionAnswers))
		})
		f.settle()
		if len(f.r.browser.drafts[key]) != 0 || len(f.node.sent("list_artifact_revisions")) != 0 || len(f.node.sent("submit_turn")) != 0 {
			t.Fatalf("read-only source accepted draft or submission: drafts=%v commands=%v", f.r.browser.drafts[key], f.node.commands)
		}

		// 2. canWrite == false blocks before async.
		canWrite = false
		rwDoc := documentSource{content: f.content, owner: f.r, conversation: f.content.Artifact.Session, viewID: "scoped/gen-form/doc", resource: src}
		if documentWritable(rwDoc) {
			t.Fatal("document with canWrite=false reported writable")
		}
		f.frame(func(c *ui.Context) {
			f.r.submitDocumentForm(c, &documentView{source: rwDoc}, documentFormEvent(f.content, "submit", "decisions", submissionAnswers))
		})
		f.settle()
		if len(f.node.sent("list_artifact_revisions")) != 0 || len(f.node.sent("submit_turn")) != 0 {
			t.Fatalf("canWrite=false dispatched revision check or turn: %v", f.node.commands)
		}

		// 3. canWrite flips to false while list_artifact_revisions is in flight -> blocks submit_turn.
		canWrite = true
		gate := make(chan struct{})
		baseRespond := f.node.respond
		f.node.respond = func(request protocol.Request) link.Response {
			if request.Command.Kind == "list_artifact_revisions" {
				<-gate
			}
			return baseRespond(request)
		}
		f.frame(func(c *ui.Context) {
			f.r.submitDocumentForm(c, &documentView{source: rwDoc}, documentFormEvent(f.content, "submit", "decisions", submissionAnswers))
		})
		canWrite = false
		close(gate)
		f.settle()
		if len(f.node.sent("list_artifact_revisions")) != 1 || len(f.node.sent("submit_turn")) != 0 {
			t.Fatalf("late form completion submitted turn after canWrite became false: %v", f.node.commands)
		}
		if _, locked := f.r.browser.sent[key]["decisions"]; locked {
			t.Fatal("rejected late form stayed locked")
		}

		// 4. Scoped target works even when hidden from App.Data.
		canWrite = true
		f.r.App.Data.Unassigned = nil
		f.node.respond = baseRespond
		f.frame(func(c *ui.Context) {
			f.r.submitDocumentForm(c, &documentView{source: rwDoc}, documentFormEvent(f.content, "submit", "decisions", submissionAnswers))
		})
		f.settle()
		if len(f.node.sent("submit_turn")) != 1 || !f.r.browser.sent[key]["decisions"] {
			t.Fatalf("scoped target hidden from App.Data failed to submit: %v", f.node.commands)
		}

		// 5. Dead source drops late documentEvent (including draft).
		allowed = false
		f.frame(func(c *ui.Context) {
			f.r.documentEvent(c, &documentView{source: rwDoc}, fmt.Sprintf(`{"kind":"draft","artifact":%q,"revision":%d,"form":"decisions","answers":%s}`, f.content.Artifact.ID, f.content.Artifact.Revision, submissionAnswers))
		})
		if len(f.r.browser.drafts[key]) != 0 {
			t.Fatal("dead source accepted late draft event")
		}
	})
}

func TestScopedDocumentReplyGatesReboundPeerOwner(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		localSnap := protocol.DefaultSnapshot()
		localSnap.Node = protocol.NodeID{1}
		root, _ := snapshotFixture(t, localSnap)
		root.browser = &browserState{sent: map[documentDraftKey]map[string]bool{}, drafts: map[documentDraftKey]map[string]json.RawMessage{}}

		peerSnap := protocol.DefaultSnapshot()
		peerSnap.Node = protocol.NodeID{2}
		session := protocol.DefaultSession()
		session.ID = protocol.SessionID{9}
		peerSnap.Sessions = []protocol.Session{session}
		peerOld, peerNode := snapshotFixture(t, peerSnap)
		peerOld.parent, peerOld.App = root, root.App
		peerNew, _ := snapshotFixture(t, peerSnap)
		peerNew.parent, peerNew.App = root, root.App

		root.bindings = map[string]*Runtime{peerSnap.Node.String(): peerNew}
		root.App.Data.Unassigned = []*viewmodel.Conversation{{ID: session.ID.String(), Node: peerSnap.Node.String()}}

		called, accepted := false, true
		tester := ui.NewTester(func(c *ui.Context) {
			root.sendDocumentReply(c, documentSource{owner: peerOld, conversation: session.ID}, "hello", func(ok bool) {
				called, accepted = true, ok
			})
		}, 1, 1)
		tester.Frame()

		if !called || accepted || len(peerNode.commands) != 0 {
			t.Fatalf("rebound peer owner was allowed to submit: called=%v accepted=%v commands=%v", called, accepted, peerNode.commands)
		}
	})
}

func TestScopedDispatchReferenceAttachment(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, sourceNode, settle := readRecoveryFixture(t)
		_, _ = scopedHostFixture(t, r, "host/ref")
		session := protocol.SessionID{3}
		snap := r.controller.Snapshot()
		snap.Sessions = append(snap.Sessions, protocol.Session{ID: session})
		attID := protocol.AttachmentID{4}
		att := protocol.Attachment{ID: attID, Spec: protocol.AttachmentSpec{Name: "note.txt", MediaType: "text/plain", Size: 5}}
		r.attachments.files[attachmentKey(session.String(), attID.String())] = attachmentDescriptor{
			session: session, name: "note.txt", mime: "text/plain", attachment: &att,
		}
		sourceNode.handle = func(request protocol.Request) (link.Response, bool) {
			return link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeNotFound, Message: "stop after open"}}, true
		}

		// Ensure r.session(session.String()) succeeds by seeding snapshot via test fixture.
		host := r.App.CapturePanelHost("host/ref")
		if host == (shell.PanelHost{}) {
			t.Fatal("failed to capture scoped panel host")
		}

		// Dead source must be rejected before opening.
		deadSrc := &conversationResourceSource{
			id: "gen-dead", host: host, owner: r, session: session.String(), retired: true,
			valid: func() bool { return true },
		}
		ref := protocol.ConversationReference{Target: protocol.ConversationReferenceTarget{Kind: "attachment", Data: attID}}
		tester := ui.NewTester(func(c *ui.Context) {
			r.dispatchReference(c, session.String(), protocol.TurnID{}, ref, deadSrc)
		}, 1, 1)
		tester.Frame()
		settle()
		if len(deadSrc.tabs) != 0 {
			t.Fatalf("dead source opened attachment reference tab: %v", deadSrc.tabs)
		}

		// Mismatched session must be rejected.
		wrongSession := &conversationResourceSource{
			id: "gen-wrong", host: host, owner: r, session: (protocol.SessionID{99}).String(),
			valid: func() bool { return true },
		}
		tester = ui.NewTester(func(c *ui.Context) {
			r.dispatchReference(c, session.String(), protocol.TurnID{}, ref, wrongSession)
		}, 1, 1)
		tester.Frame()
		settle()
		if len(wrongSession.tabs) != 0 {
			t.Fatalf("mismatched session source opened attachment reference tab: %v", wrongSession.tabs)
		}

		// Live source with matching session opens via scoped preview ID.
		r2, node2 := snapshotFixture(t, snap)
		r2.initAttachments()
		_, _ = scopedHostFixture(t, r2, "host/ref2")
		r2.attachments.files[attachmentKey(session.String(), attID.String())] = attachmentDescriptor{
			session: session, name: "note.txt", mime: "text/plain", attachment: &att,
		}
		node2.respond = func(request protocol.Request) link.Response {
			return link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeNotFound, Message: "stop"}}
		}
		host2 := r2.App.CapturePanelHost("host/ref2")
		if host2 == (shell.PanelHost{}) {
			t.Fatal("failed to capture scoped panel host 2")
		}
		src2 := &conversationResourceSource{
			id: "gen-ref2", host: host2, owner: r2, session: session.String(),
			valid: func() bool { return r2.App.ShowsPanelHost(host2) },
		}
		tester = ui.NewTester(func(c *ui.Context) {
			r2.dispatchReference(c, session.String(), protocol.TurnID{}, ref, src2)
		}, 1, 1)
		tester.Frame()
		expectedTab := panel.Tab{Kind: panel.Artifact, ID: scopedPreviewID(r2.controller.Target().String(), session.String(), attID.String(), src2)}
		if _, ok := src2.tabs[expectedTab]; !ok {
			t.Fatalf("live source did not track scoped attachment reference tab %v; got %v", expectedTab, src2.tabs)
		}

		// Clicking a reference bound via scopedConversationReferences must also propagate src2.
		turnID := protocol.TurnID{7}
		page := protocol.ConversationPage{
			Session:  session,
			Revision: 1,
			Entries: []protocol.ConversationEntry{{
				ID:     "u1",
				Turn:   turnID,
				Author: "user",
				Parts: []protocol.ConversationPart{{
					Kind: "reference",
					Data: protocol.ConversationReference{
						Label:  "note.txt",
						Target: protocol.ConversationReferenceTarget{Kind: "attachment", Data: attID},
					},
				}},
			}},
		}
		delete(src2.tabs, expectedTab)
		refs := r2.scopedConversationReferences(src2, page)[turnID.String()]
		if len(refs) != 1 || refs[0].Open == nil {
			t.Fatalf("scopedConversationReferences did not bind attachment opener: %+v", refs)
		}
		refs[0].Open()
		tester = ui.NewTester(func(c *ui.Context) {
			r2.mu.Lock()
			pending := r2.queue
			r2.queue = nil
			r2.mu.Unlock()
			for _, fn := range pending {
				fn(c)
			}
		}, 1, 1)
		tester.Frame()
		if _, ok := src2.tabs[expectedTab]; !ok {
			t.Fatalf("bound scoped attachment reference did not open in scoped panel %v; got %v", expectedTab, src2.tabs)
		}
	})
}

func TestScopedDocumentFormExpiredDuringConfigWrite(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newDocumentSubmissionFixture(t)
		canWrite := true
		sessionID := f.content.Artifact.Session.String()
		src := &conversationResourceSource{
			id:       "gen-cfg",
			owner:    f.r,
			session:  sessionID,
			target:   &viewmodel.Conversation{ID: sessionID, Node: f.r.controller.Target().String()},
			valid:    func() bool { return true },
			canWrite: func() bool { return canWrite },
		}
		doc := documentSource{content: f.content, owner: f.r, conversation: f.content.Artifact.Session, viewID: "scoped/gen-cfg/doc", resource: src}
		key := documentDraftKey{f.content.Artifact.ID, f.content.Artifact.Revision}

		// Force an async set_session_config prerequisite write.
		f.comp.Mode = composer.Plan
		configStarted := make(chan struct{})
		releaseConfig := make(chan struct{})
		baseRespond := f.node.respond
		f.node.respond = func(request protocol.Request) link.Response {
			if request.Command.Kind == "set_session_config" {
				close(configStarted)
				<-releaseConfig
				session := f.node.snapshot.Sessions[0]
				session.Config.Mode = protocol.WorkModePlan
				return link.Response{Output: protocol.Output{Kind: "session", Data: session}}
			}
			return baseRespond(request)
		}

		f.frame(func(c *ui.Context) {
			f.r.submitDocumentForm(c, &documentView{source: doc}, documentFormEvent(f.content, "submit", "decisions", submissionAnswers))
		})
		// Drain the list_artifact_revisions callback so submit_turn enters withComposerConfig.
		synctest.Wait()
		for {
			f.r.mu.Lock()
			callbacks := f.r.queue
			f.r.queue = nil
			f.r.mu.Unlock()
			if len(callbacks) == 0 {
				break
			}
			f.frame(func(c *ui.Context) {
				for _, cb := range callbacks {
					cb(c)
				}
			})
			synctest.Wait()
		}
		<-configStarted
		// Expire write authorization while set_session_config is in flight.
		canWrite = false
		close(releaseConfig)
		f.settle()

		if len(f.node.sent("set_session_config")) != 1 || len(f.node.sent("submit_turn")) != 0 {
			t.Fatalf("expired scoped form submitted turn after async config write: %v", f.node.commands)
		}
		if _, locked := f.r.browser.sent[key]["decisions"]; locked {
			t.Fatal("expired scoped form remained locked after async config write")
		}
		if f.r.composerOutgoing[sessionID] != nil {
			t.Fatal("expired scoped form left captured outgoing state")
		}
	})
}

func TestScopedDocumentFormClosedPanelTabDuringRevisionCheck(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := newDocumentSubmissionFixture(t)
		f.r.initAttachments()
		_, _ = scopedHostFixture(t, f.r, "host/form-tab")
		sessionID := f.content.Artifact.Session.String()
		host := f.r.App.CapturePanelHost("host/form-tab")
		src := &conversationResourceSource{
			id:       "gen-tab",
			host:     host,
			owner:    f.r,
			session:  sessionID,
			target:   &viewmodel.Conversation{ID: sessionID, Node: f.r.controller.Target().String()},
			valid:    func() bool { return f.r.App.ShowsPanelHost(host) },
			canWrite: func() bool { return true },
		}
		pageID := scopedPreviewID(f.r.controller.Target().String(), sessionID, "doc-tab", src)
		tab := panel.Tab{Kind: panel.Artifact, ID: pageID}
		f.r.App.OpenScopedPanel(host, func(p *panel.State) {
			p.ShowArtifact(conversation.File{ID: pageID, Path: "brief.html", Kind: conversation.MarkdownFile})
		})
		src.track(tab)
		f.r.attachments.previewDocuments = map[string]*documentPreview{pageID: {source: src}}

		doc := documentSource{content: f.content, owner: f.r, conversation: f.content.Artifact.Session, viewID: pageID, resource: src}
		key := documentDraftKey{f.content.Artifact.ID, f.content.Artifact.Revision}

		revStarted := make(chan struct{})
		releaseRev := make(chan struct{})
		baseRespond := f.node.respond
		f.node.respond = func(request protocol.Request) link.Response {
			if request.Command.Kind == "list_artifact_revisions" {
				close(revStarted)
				<-releaseRev
			}
			return baseRespond(request)
		}

		f.frame(func(c *ui.Context) {
			f.r.submitDocumentForm(c, &documentView{source: doc}, documentFormEvent(f.content, "submit", "decisions", submissionAnswers))
		})
		<-revStarted

		// Close the scoped panel tab while source itself stays alive and writable.
		f.r.App.Panel.Close(tab)
		f.r.pruneDocumentPreviews()
		close(releaseRev)
		f.settle()

		if len(f.node.sent("list_artifact_revisions")) != 1 || len(f.node.sent("submit_turn")) != 0 {
			t.Fatalf("closed scoped panel tab still submitted turn: %v", f.node.commands)
		}
		if _, locked := f.r.browser.sent[key]["decisions"]; locked {
			t.Fatal("closed scoped panel tab left form locked")
		}
	})
}

type twoProjectScopedEnv struct {
	r         *Runtime
	node      *terminalTabsTestNode
	page      shell.Page
	scope     *string
	projectA  protocol.ProjectID
	projectB  protocol.ProjectID
	worktreeA protocol.WorktreeID
	worktreeB protocol.WorktreeID
	sessionA  protocol.SessionID
	sessionB  protocol.SessionID
	targetA   *viewmodel.Conversation
	targetB   *viewmodel.Conversation
	mountedA  *windowDockedConversation
	mountedB  *windowDockedConversation
	frame     func(func(*ui.Context))
}

func newTwoProjectScopedEnv(t *testing.T) *twoProjectScopedEnv {
	t.Helper()
	projectA, projectB := protocol.ProjectID{11}, protocol.ProjectID{22}
	worktreeA, worktreeB := protocol.WorktreeID{11}, protocol.WorktreeID{22}
	sessionA, sessionB := protocol.SessionID{11}, protocol.SessionID{22}
	provider := protocol.ProviderID{1}
	model := protocol.DefaultConversationModel()
	model.ID = "fixture"

	makeSession := func(id protocol.SessionID, proj protocol.ProjectID, wt protocol.WorktreeID) protocol.Session {
		s := protocol.DefaultSession()
		s.ID, s.Project, s.Worktree, s.Revision = id, &proj, wt, 1
		s.Config.Provider, s.Config.Model = provider, model.ID
		s.Config.Mode, s.Config.Permission = protocol.WorkModeCode, protocol.PermissionAsk
		s.Roles.Execution = protocol.ConversationExecutionModel
		return s
	}

	snapshot := protocol.DefaultSnapshot()
	snapshot.Node = protocol.NodeID{1}
	snapshot.Projects = []protocol.Project{
		{ID: projectA, Name: "Project A", Path: "/projects/a"},
		{ID: projectB, Name: "Project B", Path: "/projects/b"},
	}
	snapshot.Worktrees = []protocol.Worktree{
		{ID: worktreeA, Project: &projectA, Path: "/projects/a", Main: true},
		{ID: worktreeB, Project: &projectB, Path: "/projects/b", Main: true},
	}
	snapshot.Sessions = []protocol.Session{
		makeSession(sessionA, projectA, worktreeA),
		makeSession(sessionB, projectB, worktreeB),
	}
	snapshot.Providers = []protocol.ConversationProvider{{ID: provider, Enabled: true, Models: []protocol.ConversationModel{model}}}

	r, node := snapshotFixture(t, snapshot)
	r.initAttachments()
	r.browser = &browserState{
		sent:   map[documentDraftKey]map[string]bool{},
		drafts: map[documentDraftKey]map[string]json.RawMessage{},
	}
	r.composerSaving, r.composerObserved, r.teams = map[string]bool{}, map[string]string{}, newTeamState()
	page, scope := scopedHostFixture(t, r, "project/a")

	nodeStr := snapshot.Node.String()
	targetA := &viewmodel.Conversation{ID: sessionA.String(), Node: nodeStr}
	targetB := &viewmodel.Conversation{ID: sessionB.String(), Node: nodeStr}
	r.App.Data.Unassigned = []*viewmodel.Conversation{targetA, targetB}
	for _, sid := range []protocol.SessionID{sessionA, sessionB} {
		comp := r.App.Composer(sid.String())
		comp.Host, comp.Model, comp.Team = nodeStr, modelKey(provider, model.ID), ""
		comp.Mode, comp.Permission = modeChoice(protocol.WorkModeCode), permissionChoice(protocol.PermissionAsk)
	}

	mountedA := &windowDockedConversation{
		runtime: r,
		project: &projectA,
		session: sessionA,
		spec: view.ConversationSpec{
			ResourcePanelScope: func() string { return "project/a" },
			Match: func(s view.Session) bool {
				return s.Project != nil && *s.Project == projectA && s.Worktree == worktreeA
			},
		},
	}
	mountedB := &windowDockedConversation{
		runtime: r,
		project: &projectB,
		session: sessionB,
		spec: view.ConversationSpec{
			ResourcePanelScope: func() string { return "project/b" },
			Match: func(s view.Session) bool {
				return s.Project != nil && *s.Project == projectB && s.Worktree == worktreeB
			},
		},
	}

	if !mountedA.available() || !mountedB.available() {
		t.Fatal("the local project mounts are unavailable")
	}

	var apply func(*ui.Context)
	tester := ui.NewTesterWith(func(c *ui.Context) {
		theme.Apply(c, "", theme.Light)
		if apply != nil {
			action := apply
			apply = nil
			action(c)
		}
	}, 1, 1, ui.TesterOptions{Preferences: ui.Preferences{ReduceTransparency: true}})
	frame := func(action func(*ui.Context)) {
		apply = action
		tester.Frame()
	}

	return &twoProjectScopedEnv{
		r: r, node: node, page: page, scope: scope,
		projectA: projectA, projectB: projectB,
		worktreeA: worktreeA, worktreeB: worktreeB,
		sessionA: sessionA, sessionB: sessionB,
		targetA: targetA, targetB: targetB,
		mountedA: mountedA, mountedB: mountedB,
		frame: frame,
	}
}

func (e *twoProjectScopedEnv) drainQueue() {
	synctest.Wait()
	for {
		e.r.mu.Lock()
		callbacks := e.r.queue
		e.r.queue = nil
		e.r.mu.Unlock()
		if len(callbacks) == 0 {
			return
		}
		e.frame(func(c *ui.Context) {
			for _, cb := range callbacks {
				cb(c)
			}
		})
		synctest.Wait()
	}
}

func (e *twoProjectScopedEnv) settle() {
	for {
		e.r.workers.Wait()
		e.r.mu.Lock()
		callbacks := e.r.queue
		e.r.queue = nil
		e.r.mu.Unlock()
		if len(callbacks) == 0 {
			return
		}
		e.frame(func(c *ui.Context) {
			for _, cb := range callbacks {
				cb(c)
			}
		})
	}
}

func TestScopedPreviewTwoProjectsLateReadDoesNotPolluteNewProject(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newTwoProjectScopedEnv(t)
		defer e.mountedA.close()
		defer e.mountedB.close()

		artifactA := protocol.DefaultArtifactSummary()
		artifactA.ID, artifactA.Session, artifactA.Revision, artifactA.Kind = protocol.ArtifactID{31}, e.sessionA, 1, protocol.ArtifactKindDocument
		artifactB := protocol.DefaultArtifactSummary()
		artifactB.ID, artifactB.Session, artifactB.Revision, artifactB.Kind = protocol.ArtifactID{32}, e.sessionB, 1, protocol.ArtifactKindDocument

		readAStarted := make(chan struct{})
		releaseReadA := make(chan struct{})
		e.node.respond = func(request protocol.Request) link.Response {
			if request.Command.Kind != "read_artifact" {
				return link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "unexpected command"}}
			}
			payload, _ := detail[protocol.CommandReadArtifactPayload](request.Command.Data)
			switch payload.ID {
			case artifactA.ID:
				close(readAStarted)
				<-releaseReadA
				content := protocol.ArtifactContent{Artifact: artifactA, LatestRevision: 1, Html: "<p>project-a-late</p>"}
				return link.Response{Output: protocol.Output{Kind: "artifact", Data: content}}
			case artifactB.ID:
				content := protocol.ArtifactContent{Artifact: artifactB, LatestRevision: 1, Html: "<p>project-b-ready</p>"}
				return link.Response{Output: protocol.Output{Kind: "artifact", Data: content}}
			default:
				return link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeNotFound, Message: "unknown artifact"}}
			}
		}

		var rendered []documentSource
		e.r.attachments.native.DocumentView = func(_ *ui.Context, ds documentSource) bool {
			rendered = append(rendered, ds)
			return true
		}

		// 1. Bind Project A / Worktree A source and start an artifact preview read.
		srcA := e.mountedA.bindResources(e.targetA, false)
		if srcA == nil || !srcA.alive() {
			t.Fatalf("project A resource source not alive: %+v", srcA)
		}
		file := conversation.File{ID: "brief-doc", Path: "brief.html", Kind: conversation.MarkdownFile, Document: true}
		descA := attachmentDescriptor{session: e.sessionA, worktree: e.worktreeA, name: "brief.html", mime: "text/html", artifact: &artifactA}
		e.r.openCapturedFilePreview(e.sessionA.String(), file, descA, srcA)
		<-readAStarted

		idA := scopedPreviewID(e.r.controller.Target().String(), e.sessionA.String(), file.ID, srcA)
		tabA := panel.Tab{Kind: panel.Artifact, ID: idA}
		if e.r.App.Panel.Active != tabA || !slices.Contains(e.r.App.Panel.Tabs, tabA) {
			t.Fatalf("project A preview tab not opened: active=%v tabs=%v", e.r.App.Panel.Active, e.r.App.Panel.Tabs)
		}

		// 2. Switch to Project B / Worktree B while Project A's read is still in flight.
		*e.scope = "project/b"
		e.r.App.MountPanel()
		if srcA.alive() {
			t.Fatal("project A source remained alive after switching to project B")
		}
		srcB := e.mountedB.bindResources(e.targetB, false)
		if srcB == nil || !srcB.alive() {
			t.Fatalf("project B resource source not alive: %+v", srcB)
		}
		descB := attachmentDescriptor{session: e.sessionB, worktree: e.worktreeB, name: "brief.html", mime: "text/html", artifact: &artifactB}
		e.r.openCapturedFilePreview(e.sessionB.String(), file, descB, srcB)
		e.drainQueue()

		idB := scopedPreviewID(e.r.controller.Target().String(), e.sessionB.String(), file.ID, srcB)
		tabB := panel.Tab{Kind: panel.Artifact, ID: idB}
		if e.r.App.Panel.Active != tabB || !slices.Equal(e.r.App.Panel.Tabs, []panel.Tab{tabB}) {
			t.Fatalf("project B preview tab not isolated: active=%v tabs=%v", e.r.App.Panel.Active, e.r.App.Panel.Tabs)
		}
		if got := e.r.attachments.previewContent[idB].Html; got != "<p>project-b-ready</p>" {
			t.Fatalf("project B content = %q, want project-b-ready", got)
		}

		// 3. Release Project A's late read and verify it is dropped without disturbing Project B.
		close(releaseReadA)
		e.settle()

		if e.r.attachments.previewDocuments[idA] != nil || e.r.attachments.previews[idA].artifact != nil {
			t.Fatal("late project A read retained preview state after switch to project B")
		}
		if _, loaded := e.r.attachments.previewContent[idA]; loaded {
			t.Fatal("late project A read populated preview content")
		}
		if e.r.App.HasPanelTab(tabA) || e.r.renderArtifactPreview(nil, conversation.File{ID: idA}) {
			t.Fatal("late project A read kept or rendered its panel tab")
		}
		if e.r.App.Page != e.page || e.r.App.Panel.Active != tabB || !slices.Equal(e.r.App.Panel.Tabs, []panel.Tab{tabB}) {
			t.Fatalf("late project A read polluted project B panel: page=%q active=%v tabs=%v", e.r.App.Page, e.r.App.Panel.Active, e.r.App.Panel.Tabs)
		}
		if !e.r.renderArtifactPreview(nil, conversation.File{ID: idB}) || len(rendered) != 1 || rendered[0].resource != srcB {
			t.Fatalf("project B preview failed to render cleanly after late A read: rendered=%+v", rendered)
		}

		// 4. Switching back to Project A must not resurrect the dropped late-read tab.
		*e.scope = "project/a"
		e.r.App.MountPanel()
		if e.r.App.HasPanelTab(tabA) || len(e.r.App.Panel.Tabs) != 0 {
			t.Fatalf("dropped project A tab reappeared on return: tabs=%v", e.r.App.Panel.Tabs)
		}
	})
}

func TestScopedDocumentFormVersionCheckRejectsAfterSwitchToNewProject(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := newTwoProjectScopedEnv(t)
		defer e.mountedA.close()
		defer e.mountedB.close()

		contentA := documentFormContent()
		contentA.Artifact.Session = e.sessionA
		contentB := documentFormContent()
		contentB.Artifact.Session = e.sessionB

		revAStarted := make(chan struct{})
		releaseRevA := make(chan struct{})
		var submittedSessions []protocol.SessionID
		e.node.respond = func(request protocol.Request) link.Response {
			switch request.Command.Kind {
			case "read_artifact":
				payload, _ := detail[protocol.CommandReadArtifactPayload](request.Command.Data)
				switch payload.ID {
				case contentA.Artifact.ID:
					return link.Response{Output: protocol.Output{Kind: "artifact", Data: contentA}}
				case contentB.Artifact.ID:
					return link.Response{Output: protocol.Output{Kind: "artifact", Data: contentB}}
				}
			case "list_artifact_revisions":
				payload, _ := detail[protocol.CommandListArtifactRevisionsPayload](request.Command.Data)
				if payload.ID == contentA.Artifact.ID {
					close(revAStarted)
					<-releaseRevA
					page := protocol.ArtifactRevisionPage{Items: []protocol.ArtifactRevision{{ID: payload.ID, Revision: contentA.Artifact.Revision}}}
					return link.Response{Output: protocol.Output{Kind: "artifact_revisions", Data: page}}
				}
				page := protocol.ArtifactRevisionPage{Items: []protocol.ArtifactRevision{{ID: payload.ID, Revision: contentB.Artifact.Revision}}}
				return link.Response{Output: protocol.Output{Kind: "artifact_revisions", Data: page}}
			case "submit_turn":
				payload, _ := detail[protocol.CommandSubmitTurnPayload](request.Command.Data)
				submittedSessions = append(submittedSessions, payload.Session)
				queued := protocol.DefaultQueuedTurn()
				queued.Session, queued.ID, queued.Request = payload.Session, protocol.TurnID{2}, request.ID
				return link.Response{Output: protocol.Output{Kind: "queued_turn", Data: queued}}
			}
			return link.Response{Fault: &protocol.Fault{Code: protocol.ErrorCodeUnavailable, Message: "unexpected command"}}
		}

		// 1. Open Project A's document preview and start a form submission (version check in flight).
		srcA := e.mountedA.bindResources(e.targetA, false)
		if srcA == nil || !srcA.alive() {
			t.Fatalf("project A resource source not alive: %+v", srcA)
		}
		file := conversation.File{ID: "plan-doc", Path: "plan.html", Kind: conversation.MarkdownFile, Document: true}
		descA := attachmentDescriptor{session: e.sessionA, worktree: e.worktreeA, name: "plan.html", mime: "text/html", artifact: &contentA.Artifact}
		e.r.openCapturedFilePreview(e.sessionA.String(), file, descA, srcA)
		e.settle()

		idA := scopedPreviewID(e.r.controller.Target().String(), e.sessionA.String(), file.ID, srcA)
		docA := documentSource{content: contentA, owner: e.r, conversation: e.sessionA, viewID: idA, resource: srcA}
		if !documentWritable(docA) || !e.r.scopedDocumentTabValid(docA) {
			t.Fatal("project A document should be writable and valid before switch")
		}
		keyA := documentDraftKey{contentA.Artifact.ID, contentA.Artifact.Revision}
		e.frame(func(c *ui.Context) {
			e.r.submitDocumentForm(c, &documentView{source: docA}, documentFormEvent(contentA, "submit", "decisions", submissionAnswers))
		})
		<-revAStarted

		// 2. Switch to Project B / Worktree B before Project A's version check returns.
		// Project A's source is not manually retired yet; the scope switch alone invalidates it.
		*e.scope = "project/b"
		e.r.App.MountPanel()
		srcB := e.mountedB.bindResources(e.targetB, false)
		if srcB == nil || !srcB.alive() {
			t.Fatalf("project B resource source not alive: %+v", srcB)
		}
		descB := attachmentDescriptor{session: e.sessionB, worktree: e.worktreeB, name: "plan.html", mime: "text/html", artifact: &contentB.Artifact}
		e.r.openCapturedFilePreview(e.sessionB.String(), file, descB, srcB)
		e.drainQueue()

		idB := scopedPreviewID(e.r.controller.Target().String(), e.sessionB.String(), file.ID, srcB)
		tabB := panel.Tab{Kind: panel.Artifact, ID: idB}
		docB := documentSource{content: contentB, owner: e.r, conversation: e.sessionB, viewID: idB, resource: srcB}
		if documentWritable(docA) || e.r.scopedDocumentTabValid(docA) {
			t.Fatal("project A document remained writable/valid after switching to project B")
		}
		if !documentWritable(docB) || !e.r.scopedDocumentTabValid(docB) {
			t.Fatal("project B document should be writable and valid on its own host")
		}

		// 3. Complete Project A's in-flight version check and verify no turn is submitted.
		close(releaseRevA)
		e.settle()

		if len(e.node.sent("list_artifact_revisions")) != 1 || len(e.node.sent("submit_turn")) != 0 {
			t.Fatalf("project A form submitted turn after switching to project B: %v", e.node.commands)
		}
		if _, locked := e.r.browser.sent[keyA]["decisions"]; locked {
			t.Fatal("rejected project A form stayed locked after switch to project B")
		}
		if e.r.App.Panel.Active != tabB || !slices.Equal(e.r.App.Panel.Tabs, []panel.Tab{tabB}) {
			t.Fatalf("project A version check rejection disturbed project B panel: active=%v tabs=%v", e.r.App.Panel.Active, e.r.App.Panel.Tabs)
		}

		// 4. Project B's own form still submits cleanly to Project B's session.
		keyB := documentDraftKey{contentB.Artifact.ID, contentB.Artifact.Revision}
		e.frame(func(c *ui.Context) {
			e.r.submitDocumentForm(c, &documentView{source: docB}, documentFormEvent(contentB, "submit", "decisions", submissionAnswers))
		})
		e.settle()

		if !slices.Equal(submittedSessions, []protocol.SessionID{e.sessionB}) || !e.r.browser.sent[keyB]["decisions"] {
			t.Fatalf("project B form submission = sessions %v sent=%v, want [%v] true", submittedSessions, e.r.browser.sent[keyB], e.sessionB)
		}
	})
}
