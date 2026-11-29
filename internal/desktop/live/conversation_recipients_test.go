package live

import (
	"testing"

	"github.com/sailry/sailry-harness/internal/desktop/composer"
	"github.com/sailry/sailry-harness/internal/desktop/viewapi"
	"github.com/sailry/sailry-harness/internal/protocol"
)

func TestNamedProjectMentionRoundTripDoesNotReplaceRecipient(t *testing.T) {
	p := protocol.Project{ID: protocol.NewProjectID(), Name: "Example", Path: "/not-a-worktree-grant"}
	page := projectMentionPage([]protocol.Project{p})
	team := protocol.TeamProfile{ID: protocol.NewTeamID(), Revision: 1, Name: p.Name}
	refs := append(groupTeamReferences([]protocol.TeamProfile{team}, nil, nil), page.Children[0])
	input := conversationInput(composer.Message{References: refs})
	if len(input.References) != 2 || input.References[0].Target.Kind != "team" {
		t.Fatalf("lost recipient: %#v", input.References)
	}
	project := input.References[1]
	if project.Label != p.Name || project.Target.Kind != "project_ref" || project.Target.Data != p.ID {
		t.Fatalf("unexpected project: %#v", project)
	}
	restored, ok := composerReference(project)
	if !ok || restored.Kind != composer.ProjectReference || restored.ID != p.ID.String() || restored.Label != p.Name {
		t.Fatalf("lost saved project: %#v", restored)
	}
	if staleReference(&composer.Context{References: []composer.Reference{page}}, restored) || !staleReference(&composer.Context{}, restored) {
		t.Fatal("removed project is indistinguishable from a live one")
	}
}

func TestGroupRecipientScopeAndTeamRoundTrip(t *testing.T) {
	group := &protocol.ConversationAssociation{Namespace: "sailry-code", Kind: protocol.GroupChatAssociationKind, ID: "sailry"}
	draft := &viewapi.ConversationDraft{Association: group}
	if !mentionScope(protocol.Session{}, false, "", draft).group {
		t.Fatal("new group draft has no team recipients")
	}
	project := protocol.NewProjectID()
	draft.Project = project
	if mentionScope(protocol.Session{}, false, "", draft).group {
		t.Fatal("project draft offered group recipients")
	}
	draft.Project = protocol.ProjectID{}
	if mentionScope(protocol.Session{}, true, "", draft).group {
		t.Fatal("a mounted draft upgraded an existing ordinary session")
	}
	s := protocol.Session{Association: group}
	if !mentionScope(s, true, "", nil).group {
		t.Fatal("saved group did not retain team recipients")
	}
	s.Project = &project
	if mentionScope(s, true, "", nil).group {
		t.Fatal("project session offered group recipients")
	}
	team := protocol.TeamProfile{ID: protocol.NewTeamID(), Revision: 12, Name: "Research"}
	offers := groupTeamReferences([]protocol.TeamProfile{team}, nil, nil)
	input := conversationInput(composer.Message{Text: "Discuss", References: offers})
	if len(input.References) != 1 {
		t.Fatal("selected team disappeared on send")
	}
	ref := input.References[0]
	if ref.Target.Kind != "team" || ref.Target.Data != (protocol.TeamReference{ID: team.ID, Revision: 12}) {
		t.Fatalf("wrong target: %#v", ref.Target)
	}
	recovered, ok := composerReference(ref)
	if !ok || recovered.Kind != composer.TeamReference || recovered.ID != offers[0].ID || recovered.Insert != offers[0].Insert {
		t.Fatalf("changed when restored: %#v", recovered)
	}
}
