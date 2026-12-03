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
