package live

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/desktop/composer"
	view "github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestMountedDraftTransferKeepsScope(t *testing.T) {
	snap := protocol.DefaultSnapshot()
	snap.Node = protocol.NodeID{1}
	project := protocol.ProjectID{2}
	role := protocol.RoleID{3}
	snap.Projects = []protocol.Project{{ID: project}}
	snap.Roles = []protocol.RoleProfile{{ID: role}}
	r, services, _ := newWindowServicesFixture(t, &terminalTabsTestNode{pluginViewTestNode: pluginViewTestNode{snapshot: snap}}, nil)
	mount := func(name, scope string, role protocol.RoleID) view.Conversation {
		m := services.MountConversation(view.ConversationSpec{Project: scope, Association: &protocol.ConversationAssociation{Namespace: "test", Kind: "owner", ID: name}, Draft: &view.ConversationDraft{Role: role}})
		if m.RenderComposer == nil {
			t.Fatal("mount unavailable")
		}
		t.Cleanup(m.Close)
		return m
	}
	src := mount("first", project.String(), protocol.RoleID{})
	dst := mount("second", project.String(), role)
	private := mount("private", "", role)
	if !src.FillPrompt("draft") || src.MoveDraftTo(private) || !src.HasDraft() {
		t.Fatal("draft lost across scopes")
	}
	if !src.MoveDraftTo(dst) || src.HasDraft() || !dst.HasDraft() {
		t.Fatal("draft transfer failed")
	}
	d := dst.Transfer.(*windowDockedConversation)
	if c := r.App.Composer(d.draftID); c.Draft != "draft" || c.Project != project.String() || c.Team != defaultTeamID {
		t.Fatal("wrong scope after transfer")
	}
	if !src.FillPrompt("new") || dst.MoveDraftTo(src) {
		t.Fatal("overwrote destination")
	}

	comp := r.App.Composer(d.draftID)
	comp.Attachments = []*composer.Attachment{{Name: "personal"}, {ProductKey: "asset", Name: "one"}}
	if keys, ok := dst.ProductAttachmentKeys(); !ok || len(keys) != 1 || keys[0] != "asset" {
		t.Fatalf("product cards = %v, %v", keys, ok)
	}
	comp.Attachments = nil
	if keys, ok := dst.ProductAttachmentKeys(); !ok || len(keys) != 0 {
		t.Fatalf("removed cards = %v, %v", keys, ok)
	}
}
