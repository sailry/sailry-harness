package live

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/sailry/sailry-harness/internal/client"
	"github.com/sailry/sailry-harness/internal/desktop/composer"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/link"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func productAttachmentFixture(t *testing.T, snapshot protocol.Snapshot, publishing func()) (*Runtime, *windowViewHost, *draftAttachmentTransport, func()) {
	t.Helper()
	snapshot.Node = protocol.NodeID{1}
	source := &draftAttachmentTransport{conversationTestTransport: &conversationTestTransport{snapshot: snapshot}}
	var attachment protocol.Attachment
	// These tests wait for each upload before admitting the next one.
	source.handle = func(request protocol.Request) (link.Response, bool) {
		var output protocol.Output
		switch request.Command.Kind {
		case "upload_attachment":
			attachment.ID[0]++
			attachment.Spec, _ = detail[protocol.AttachmentSpec](request.Command.Data)
			output = protocol.Output{Kind: "attachment_upload", Data: protocol.AttachmentUpload{Spec: attachment.Spec, Stream: protocol.StreamID{1}}}
		case "finish_attachment_upload":
			if publishing != nil {
				publishing()
			}
			output = protocol.Output{Kind: "attachment", Data: attachment}
		case "discard_attachment":
			input, _ := detail[protocol.CommandDiscardAttachmentPayload](request.Command.Data)
			output = protocol.Output{Kind: "attachment_discarded", Data: protocol.OutputAttachmentDiscardedPayload{Attachment: input.Attachment}}
		default:
			return link.Response{}, false
		}
		return link.Response{Output: output}, true
	}
	controller := client.New(source)
	if err := controller.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = controller.Close() })
	r, err := New(t.Context(), controller, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	window := ui.NewTester(r.drain, 640, 480)
	settle := func() {
		for range 2 {
			r.workers.Wait()
			window.Frame()
		}
	}
	return r, &windowViewHost{runtime: r}, source, settle
}

func TestMountedProductAttachmentsReplace(t *testing.T) {
	project := protocol.ProjectID{3}
	snapshot := protocol.DefaultSnapshot()
	snapshot.Projects = []protocol.Project{{ID: project, Path: t.TempDir()}}
	r, host, source, settle := productAttachmentFixture(t, snapshot, nil)
	key := view.ConversationAssociation{Namespace: "fixture", Kind: "template", ID: "draft"}
	mount := host.mountConversation(view.ConversationSpec{Project: project.String(), Association: &key})
	if mount.ReplaceProductAttachments == nil || len(r.pluginViews.drafts) != 0 {
		t.Fatal("fixture must start with an unrendered mount")
	}
	defer mount.Close()
	file := view.ProductAttachment{Key: "notes", Name: "notes.txt", MediaType: "text/plain", Data: []byte("template")}
	if err := mount.ReplaceProductAttachments([]view.ProductAttachment{file}); err != nil {
		t.Fatal(err)
	}
	var id string
	for id = range r.pluginViews.drafts {
	}
	comp := r.App.DraftComposer(id)
	if comp == nil || len(comp.Attachments) != 1 || comp.Project != project.String() {
		t.Fatal("initial selection did not target the mounted project's draft")
	}
	first := comp.Attachments[0]
	file.Data[0] = '_'
	settle()
	if string(first.Data) != "template" || source.uploaded.String() != "template" || first.Status != composer.Ready {
		t.Fatal("the upload did not use an owned copy of the selected bytes")
	}
	file.Data = []byte("template")

	// A file added with the normal composer may have the same visible name.
	manualPath := filepath.Join(t.TempDir(), file.Name)
	if err := os.WriteFile(manualPath, []byte("manual"), 0o600); err != nil {
		t.Fatal(err)
	}
	comp.AttachPaths(nil, []string{manualPath}, &conversationActions{r: r, cv: r.pluginViews.drafts[id], comp: comp})
	manual := comp.Attachments[1]
	settle()
	second := view.ProductAttachment{Key: "example", Name: "example.txt", Data: []byte("example")}
	files := []view.ProductAttachment{second, file}
	for range 2 {
		if err := mount.ReplaceProductAttachments(files); err != nil {
			t.Fatal(err)
		}
		settle()
		if len(comp.Attachments) != 3 || comp.Attachments[0] != manual || comp.Attachments[1].ProductKey != second.Key || comp.Attachments[2] != first {
			t.Fatal("replacement did not preserve manual cards, reuse unchanged files and follow the selection order")
		}
	}
	if refs, ok := mount.ReadyAttachments(); !ok || len(refs) != 3 || refs[1].Name != second.Name || refs[0].Worktree != (protocol.WorktreeID{}) ||
		source.uploaded.String() != "templatemanualexample" {
		t.Fatalf("mounted files did not follow the ordinary draft upload flow: %+v, ready=%t", refs, ok)
	}
	file.Data = []byte("revised")
	if err := mount.ReplaceProductAttachments([]view.ProductAttachment{file}); err != nil {
		t.Fatal(err)
	}
	settle()
	if len(comp.Attachments) != 2 || comp.Attachments[0] != manual || comp.Attachments[1] == first || first.Data != nil ||
		string(comp.Attachments[1].Data) != "revised" || source.uploaded.String() != "templatemanualexamplerevised" {
		t.Fatal("a changed file with the same key did not replace the previous batch")
	}
	if err := mount.ReplaceProductAttachments(nil); err != nil {
		t.Fatal(err)
	}
	settle()
	if !slices.Equal(comp.Attachments, []*composer.Attachment{manual}) || len(r.attachments.items) != 1 {
		t.Fatal("clearing did not retire only the product cards")
	}
}

func TestMountedProductAttachmentsRejectWholeBatch(t *testing.T) {
	project := protocol.ProjectID{3}
	snapshot := protocol.DefaultSnapshot()
	snapshot.Projects = []protocol.Project{{ID: project, Path: t.TempDir()}}
	r, host, source, settle := productAttachmentFixture(t, snapshot, nil)
	key := view.ConversationAssociation{Namespace: "fixture", Kind: "template", ID: "draft"}
	mount := host.mountConversation(view.ConversationSpec{Project: project.String(), Association: &key})
	defer mount.Close()
	file := view.ProductAttachment{Key: "old", Name: "old.txt", Data: []byte("keep")}
	if err := mount.ReplaceProductAttachments([]view.ProductAttachment{file}); err != nil {
		t.Fatal(err)
	}
	settle()
	var id string
	for id = range r.pluginViews.drafts {
	}
	comp := r.App.DraftComposer(id)
	old := comp.Attachments[0]
	next := view.ProductAttachment{Key: "new", Name: "new.txt", Data: []byte("new")}
	check := func(files []view.ProductAttachment) {
		t.Helper()
		before := slices.Clone(comp.Attachments)
		if err := mount.ReplaceProductAttachments(files); err == nil || !slices.Equal(comp.Attachments, before) || old.Status != composer.Ready || string(old.Data) != "keep" {
			t.Fatalf("invalid batch changed the draft: %v", err)
		}
	}
	for _, invalid := range []string{"", " ", "../path", `dir\file`, "..", "control\n.txt", string([]byte{0xff}), strings.Repeat("a", 1025)} {
		check([]view.ProductAttachment{next, {Key: "bad", Name: invalid, Data: []byte("bad")}})
	}
	check([]view.ProductAttachment{next, {Key: "bad", Name: "empty.txt"}})
	check([]view.ProductAttachment{next, {Key: "bad", Name: "media.txt", MediaType: "not a type", Data: []byte("bad")}})
	check([]view.ProductAttachment{next, next})
	oversized := make([]byte, attachmentMaximum+1)
	check([]view.ProductAttachment{{Key: "huge", Name: "huge.bin", Data: oversized}})
	check([]view.ProductAttachment{next, {Key: "aggregate", Name: "aggregate.bin", Data: oversized[:attachmentMaximum]}})
	for i := 1; i < composer.MaxAttachments; i++ {
		comp.Attachments = append(comp.Attachments, &composer.Attachment{Name: "manual"})
	}
	check([]view.ProductAttachment{next, file})
	comp.SetAttachmentCallbacks(&composer.AttachmentCallbacks{Locked: func() bool { return true }})
	check(nil)
	comp.SetAttachmentCallbacks(nil)
	r.conversationCreating[id] = true
	check(nil)
	delete(r.conversationCreating, id)
	comp.Project = protocol.ProjectID{9}.String()
	check([]view.ProductAttachment{next})
	comp.Project = project.String()
	settle()
	if source.uploaded.String() != "keep" || len(r.attachments.items) != 1 {
		t.Fatal("a rejected selection started or discarded an upload")
	}
	if err := mount.ReplaceProductAttachments([]view.ProductAttachment{next}); err != nil || len(comp.Attachments) != composer.MaxAttachments {
		t.Fatalf("replacement should be allowed to reuse its old slot: %v", err)
	}
	settle()
}

func TestMountedProductAttachmentsCloseDuringPublish(t *testing.T) {
	project, other := protocol.ProjectID{3}, protocol.ProjectID{4}
	key := view.ConversationAssociation{Namespace: "fixture", Kind: "template", ID: "draft"}
	snapshot := protocol.DefaultSnapshot()
	snapshot.Projects = []protocol.Project{{ID: project, Path: t.TempDir()}, {ID: other, Path: t.TempDir()}}
	session := protocol.DefaultSession()
	session.ID, session.Project, session.Association = protocol.SessionID{1}, &other, &key
	snapshot.Sessions = []protocol.Session{session}
	started, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	r, host, source, settle := productAttachmentFixture(t, snapshot, func() {
		close(started)
		<-release
	})
	defer unblock()
	mount := host.mountConversation(view.ConversationSpec{Project: project.String(), Association: &key})
	file := view.ProductAttachment{Key: "file", Name: "file.txt", Data: []byte("publish")}
	if err := mount.ReplaceProductAttachments([]view.ProductAttachment{file}); err != nil {
		t.Fatal(err)
	}
	awaitWindowValue(t, started)
	var id string
	for id = range r.pluginViews.drafts {
	}
	comp := r.App.DraftComposer(id)
	card := comp.Attachments[0]
	mount.Close()
	if err := mount.ReplaceProductAttachments([]view.ProductAttachment{file}); err == nil || len(r.pluginViews.drafts) != 0 || len(comp.Attachments) != 0 {
		t.Fatal("closed mount was able to recreate its draft")
	}
	unblock()
	settle()
	if len(r.attachments.items) != 0 || len(r.attachments.files) != 0 || card.Data != nil {
		t.Fatal("late publication restored a retired card or descriptor")
	}
	discovered := host.mountConversation(view.ConversationSpec{Project: other.String(), Association: &key})
	defer discovered.Close()
	if err := discovered.ReplaceProductAttachments([]view.ProductAttachment{file}); err == nil || len(r.pluginViews.drafts) != 0 ||
		len(r.App.Composer(session.ID.String()).Attachments) != 0 {
		t.Fatal("a product file was admitted to a resolved session")
	}
	source.mu.Lock()
	defer source.mu.Unlock()
	discarded := 0
	for _, request := range source.requests {
		if request.Command.Kind == "discard_attachment" {
			discarded++
		}
	}
	if discarded != 1 {
		t.Fatalf("late publication was discarded %d times", discarded)
	}
}
